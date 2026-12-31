package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Requirement decisions use append-only project records. No ticket, execution
// or delivery state is inferred from a link.
type requirementTicket struct {
	ID                                       uuid.UUID
	Key, Title, State, Description, Priority string
	Tags                                     []string
	Version                                  int64
	Parent                                   uuid.UUID
	Specs, Depends                           []uuid.UUID
	Assigned, Executed, Archived, Delivered  bool
}
type requirementDecision struct {
	SpecVersions                                      map[uuid.UUID]int64 `json:",omitempty"`
	ID, Original, Successor, Link                     uuid.UUID
	OriginalVersion, SuccessorVersion                 int64
	Action, Relation, Coverage, Scope, Reason, Source string
	Actor                                             uuid.UUID
	At                                                time.Time
}
type requirementGraph struct {
	published map[uuid.UUID]int64
	tickets   map[uuid.UUID]requirementTicket
	events    []requirementDecision
	active    map[uuid.UUID]requirementDecision
	retired   map[uuid.UUID]requirementDecision
}
type decisionInput struct {
	Successor                 uuid.UUID
	SuccessorVersion          int64 `json:"successor_version"`
	Relation, Coverage, Scope string
	Link                      uuid.UUID
	Confirm                   bool
}

func (q *Queries) requirementGraph(ctx context.Context, w, p uuid.UUID) (requirementGraph, error) {
	g := requirementGraph{tickets: map[uuid.UUID]requirementTicket{}, active: map[uuid.UUID]requirementDecision{}, retired: map[uuid.UUID]requirementDecision{}}
	// Use a single database snapshot for both ticket versions and decisions.
	var tickets []requirementTicket
	err := q.db.QueryRow(ctx, BoardView+`
 , cards AS (
 SELECT w.id, n.ticket_key AS key,w.row_version AS version,w.state,w.session_id IS NOT NULL AS assigned,
 l.parent_ticket_id AS parent,coalesce(e.ticket::jsonb,r.record::jsonb,'{}') AS t,c.title AS captured,
 EXISTS(SELECT FROM executions x WHERE x.workspace_id=$1 AND x.project_id=$2 AND x.ticket_id=w.id) AS executed,
 EXISTS(SELECT FROM pull_ticket_links pl WHERE pl.workspace_id=$1 AND pl.project_id=$2 AND pl.ticket_id=w.id)
 OR EXISTS(SELECT FROM group_decisions gd WHERE gd.workspace_id=$1 AND gd.project_id=$2 AND gd.ticket_id=w.id) AS delivered
 FROM ticket_work w JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN edits e ON e.ticket_id=w.id LEFT JOIN board_links l ON l.ticket_id=w.id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(w.workspace_id,w.project_id,w.id)
 LEFT JOIN workspace_evidence r ON r.workspace_id=$1 AND r.collection='tickets' AND r.source_id=w.id::text AND r.record->>'project_id'=$2::uuid::text
 WHERE w.workspace_id=$1 AND w.project_id=$2)
 SELECT (SELECT json_agg(json_build_object('id',id,'key',key,'version',version,'state',state,
 'parent',parent,'assigned',assigned,'executed',executed,'delivered',delivered,
 'title',coalesce(t->>'title',captured),'description',t->'definition'->>'description',
 'priority',t->>'priority','tags',t->'tags','specs',t->'definition'->'spec_ids','depends',t->'definition'->'depends_on_ids',
 'archived',coalesce(t->>'archived','false')='true' OR coalesce(t->>'board_archive','false')='true')) FROM cards),
 (SELECT coalesce(json_agg(body::jsonb || jsonb_build_object('Actor',actor_id,'At',created_at) ORDER BY created_at,id),'[]')
 FROM project_records WHERE workspace_id=$1 AND project_id=$2 AND kind='requirement_decision'),
 (SELECT coalesce(json_object_agg(id,published),'{}') FROM documents WHERE workspace_id=$1 AND project_id=$2 AND kind='spec' AND NOT archived AND published IS NOT NULL)`, w, p).Scan(&tickets, &g.events, &g.published)
	if err != nil {
		return g, err
	}
	for _, t := range tickets {
		g.tickets[t.ID] = t
	}
	for _, e := range g.events {
		switch e.Action {
		case "requirement_link":
			g.active[e.ID] = e
		case "requirement_withdraw":
			delete(g.active, e.Link)
		case "requirement_retire":
			g.retired[e.Original] = e
		case "requirement_restore":
			delete(g.retired, e.Original)
		}
	}
	return g, nil
}

// Audit follows links in both directions. Cycle checks follow successors only.
func (g requirementGraph) connected(from uuid.UUID, bothDirections bool) map[uuid.UUID]bool {
	edges := make(map[uuid.UUID][]uuid.UUID, len(g.active))
	for _, e := range g.active {
		edges[e.Original] = append(edges[e.Original], e.Successor)
		if bothDirections {
			edges[e.Successor] = append(edges[e.Successor], e.Original)
		}
	}
	seen := map[uuid.UUID]bool{from: true}
	queue := []uuid.UUID{from}
	for i := 0; i < len(queue); i++ {
		for _, id := range edges[queue[i]] {
			if !seen[id] {
				seen[id] = true
				queue = append(queue, id)
			}
		}
	}
	return seen
}

func (g requirementGraph) blockers(t requirementTicket) []string {
	reasons := []string{}
	if t.Assigned || t.Executed {
		reasons = append(reasons, "execution_or_assignment")
	}
	if t.Delivered {
		reasons = append(reasons, "delivery_or_acceptance")
	}
	if t.Archived {
		reasons = append(reasons, "archived")
	}
	for _, other := range g.tickets {
		if (other.Parent == t.ID || slices.Contains(other.Depends, t.ID)) && other.State != "cancelled" {
			reasons = append(reasons, "dependent:"+other.Key)
		}
	}
	seen := map[uuid.UUID]bool{}
	for id := t.Parent; id != uuid.Nil; {
		parent, ok := g.tickets[id]
		if !ok || seen[id] || parent.Delivered || parent.State == "done" || parent.State == "cancelled" || parent.Archived {
			reasons = append(reasons, "ancestor_review")
			break
		}
		seen[id] = true
		id = parent.Parent
	}
	sort.Strings(reasons)
	return reasons
}

func (g requirementGraph) current(e requirementDecision) bool {
	for id, v := range e.SpecVersions {
		if v == 0 || g.published[id] != v {
			return false
		}
	}
	a, ok := g.tickets[e.Original]
	b, found := g.tickets[e.Successor]
	valid := func(t requirementTicket, v int64) bool {
		if t.Archived {
			return false
		}
		if t.State != "cancelled" {
			return t.Version == v
		}
		r, ok := g.retired[t.ID]
		_, live := g.active[r.Link]
		return ok && live && r.OriginalVersion == v && t.Version == v+1
	}
	return ok && found && valid(a, e.OriginalVersion) && valid(b, e.SuccessorVersion)
}

func (t requirementTicket) candidate(other requirementTicket) string {
	if other.Parent == t.ID || t.Parent == other.ID || slices.Contains(other.Depends, t.ID) || slices.Contains(t.Depends, other.ID) {
		return "stable_id"
	}
	for _, spec := range t.Specs {
		if slices.Contains(other.Specs, spec) {
			return "shared_spec"
		}
	}
	if strings.EqualFold(strings.TrimSpace(other.Title), strings.TrimSpace(t.Title)) {
		return "similar_title"
	}
	return ""
}

func (q *Queries) RequirementView(ctx context.Context, w, p, id uuid.UUID, timeline bool) (json.RawMessage, int64, error) {
	g, err := q.requirementGraph(ctx, w, p)
	if err != nil {
		return nil, 0, err
	}
	t, ok := g.tickets[id]
	if !ok {
		return nil, 0, pgx.ErrNoRows
	}
	related := g.connected(id, true)
	events := []requirementDecision{}
	review := []uuid.UUID{}
	next := make(map[uuid.UUID]uuid.UUID)
	for _, e := range g.events {
		if !related[e.Original] && !related[e.Successor] {
			continue
		}
		events = append(events, e)
		if _, ok := g.active[e.ID]; ok {
			if e.Coverage == "full" && g.current(e) {
				next[e.Original] = e.Successor
			} else {
				review = append(review, e.ID)
			}
		}
	}
	// There is at most one current full replacement per ticket. A cycle
	// must not select an arbitrary winner, even on imported data.
	effective := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for current := id; !seen[current]; current = next[current] {
		seen[current] = true
		if next[current] == uuid.Nil {
			if last, ok := g.tickets[current]; ok && !last.Archived && last.State != "cancelled" {
				effective = append(effective, current)
			}
			break
		}
	}
	ledger, err := q.Fulfillment(ctx, w, p)
	if err != nil {
		return nil, 0, err
	}
	if timeline {
		// Show only facts referenced by the history. Withdrawn links can
		// reference tickets outside the active component.
		type title struct{ Key, Title string }
		type event struct {
			Original, Successor                       uuid.UUID
			Reason, Relation, Action, Coverage, Scope string
			At                                        time.Time
		}
		history := make([]event, len(events))
		titles := map[uuid.UUID]title{id: {t.Key, t.Title}}
		for i, e := range events {
			history[i] = event{e.Original, e.Successor, e.Reason, e.Relation, e.Action, e.Coverage, e.Scope, e.At}
			for _, k := range []uuid.UUID{e.Original, e.Successor} {
				if card, ok := g.tickets[k]; ok && (related[k] || t.candidate(card) != "") {
					titles[k] = title{card.Key, card.Title}
				}
			}
		}
		raw, err := json.Marshal(struct {
			History           []event
			Tickets           map[uuid.UUID]title
			Effective, Review []uuid.UUID
		}{history, titles, effective, review})
		return raw, t.Version, err
	}
	candidates := map[uuid.UUID]string{}
	facts := map[uuid.UUID]any{}
	for k, card := range g.tickets {
		if !related[k] {
			reason := t.candidate(card)
			if reason == "" {
				continue
			}
			candidates[k] = reason
		}
		facts[k] = map[string]any{"key": card.Key, "title": card.Title, "state": card.State, "version": card.Version, "spec_ids": card.Specs}
	}
	blockers := g.blockers(t)
	if _, exists := ledger.Plans[t.ID.String()]; exists {
		blockers = append(blockers, "delivery_plan")
	}
	raw, err := json.Marshal(map[string]any{"schema_version": 1, "ticket_id": t.ID, "effective": effective, "history": events, "review": review, "candidates": candidates, "tickets": facts, "blockers": blockers})
	return raw, t.Version, err
}

func (q *Queries) changeRequirement(ctx context.Context, c Command, in remote.Request) (Reply, []Message, error) {
	bad := func(err error) (Reply, []Message, error) { return Reply{}, nil, err }
	var a decisionInput
	dec := json.NewDecoder(bytes.NewReader(in.Task))
	dec.DisallowUnknownFields()
	if dec.Decode(&a) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(in.Summary) == "" || len(in.Summary) > 2048 || strings.TrimSpace(in.Source) == "" || len(in.Source) > 512 {
		return bad(ErrInvalidCommand)
	}
	g, err := q.requirementGraph(ctx, c.WorkspaceID, c.ProjectID)
	if err != nil {
		return bad(err)
	}
	original, ok := g.tickets[in.Object]
	if !ok || original.Version != in.Version {
		return bad(pgx.ErrNoRows)
	}
	event := requirementDecision{ID: uuid.New(), Action: in.Kind, Original: original.ID, OriginalVersion: in.Version, Source: in.Source, Reason: in.Summary, Link: a.Link}
	var reply Reply
	version := in.Version
	switch in.Kind {
	case "requirement_link":
		if a.Relation != "supersedes" && a.Relation != "duplicates" || a.Coverage != "full" && a.Coverage != "partial" ||
			strings.TrimSpace(a.Scope) == "" || strings.ContainsRune(a.Scope, 0) || len(a.Scope) > 1024 || a.Link != uuid.Nil || a.Confirm {
			return bad(ErrInvalidCommand)
		}
		target, found := g.tickets[a.Successor]
		if !found || target.Version != a.SuccessorVersion || target.Archived || target.State == "cancelled" || original.Archived || original.State == "cancelled" || g.connected(target.ID, false)[original.ID] {
			return bad(pgx.ErrNoRows)
		}
		for _, e := range g.active {
			if e.Original == original.ID && (e.Successor == target.ID || e.Coverage == "full" && a.Coverage == "full") {
				return bad(pgx.ErrNoRows)
			}
		}
		event.SpecVersions = map[uuid.UUID]int64{}
		for _, card := range []requirementTicket{original, target} {
			for _, id := range card.Specs {
				event.SpecVersions[id] = g.published[id]
			}
		}
		event.Successor, event.SuccessorVersion = target.ID, target.Version
		event.Relation, event.Scope, event.Coverage = a.Relation, a.Scope, a.Coverage
	case "requirement_withdraw", "requirement_retire", "requirement_restore":
		if a.Link == uuid.Nil || a.Successor != uuid.Nil || a.SuccessorVersion != 0 || a.Scope != "" || a.Coverage != "" || a.Relation != "" {
			return bad(ErrInvalidCommand)
		}
		link, active := g.active[a.Link]
		if in.Kind != "requirement_restore" && (!active || link.Original != original.ID) {
			return bad(pgx.ErrNoRows)
		}
		if in.Kind == "requirement_withdraw" {
			if a.Confirm {
				return bad(ErrInvalidCommand)
			}
			break
		}
		if !a.Confirm {
			return bad(ErrInvalidCommand)
		}
		for _, e := range g.active {
			if e.Original == original.ID && e.ID != a.Link {
				return bad(pgx.ErrNoRows)
			}
		}
		if len(g.blockers(original)) > 0 {
			return bad(pgx.ErrNoRows)
		}
		ledger, err := q.Fulfillment(ctx, c.WorkspaceID, c.ProjectID)
		if err != nil {
			return bad(err)
		}
		if _, exists := ledger.Plans[original.ID.String()]; exists {
			return bad(pgx.ErrNoRows)
		}
		state := "cancelled"
		if in.Kind == "requirement_restore" {
			prior, exists := g.retired[original.ID]
			if active || !exists || prior.Link != a.Link || original.State != "cancelled" || prior.OriginalVersion+1 != in.Version {
				return bad(pgx.ErrNoRows)
			}
			state = "todo"
		} else if link.Coverage != "full" || !g.current(link) || original.State != "todo" && original.State != "backlog" || g.tickets[link.Successor].State == "cancelled" {
			return bad(pgx.ErrNoRows)
		}
		edit := BoardEdit{ID: original.ID, Project: c.ProjectID, Request: c.Key, Version: in.Version, Title: original.Title, Description: original.Description, Priority: original.Priority, Tags: append([]string{}, original.Tags...), State: state}
		if !edit.Valid() {
			return bad(ErrInvalidCommand)
		}
		reply, _, err = q.applyBoardEdit(ctx, c.WorkspaceID, edit, false, false)
		if err != nil {
			return bad(err)
		}
		version++
	default:
		return bad(ErrInvalidCommand)
	}
	body, err := json.Marshal(event)
	if err != nil {
		return bad(err)
	}
	err = q.db.QueryRow(ctx, `INSERT INTO project_records(workspace_id,project_id,id,version,kind,actor_id,session_id,title,body,source)
 VALUES($1,$2,$3,1,'requirement_decision',$4,$5,$6,$7,$8) RETURNING actor_id,created_at`, c.WorkspaceID, c.ProjectID, event.ID, c.ActorID, *c.SessionID, in.Kind, string(body), in.Source).Scan(&event.Actor, &event.At)
	if err != nil {
		return bad(err)
	}
	raw, _ := json.Marshal(event)
	reply.Status = 200
	reply.Body, _ = json.Marshal(remote.Response{Session: *c.SessionID, Version: version, State: in.Kind, Context: raw})
	return reply, nil, nil
}
