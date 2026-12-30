package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	cp "github.com/zxy920319/WuMode-Hub/internal/core/contextpack"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

type previewRequest struct {
	Project, Ticket uuid.UUID
	Session         *uuid.UUID
	Purpose         string
	BudgetUnits     int
}

func (in *previewRequest) read(w http.ResponseWriter, r *http.Request) bool {
	if !single(r, "Content-Type", "application/json") {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	fields := map[string]any{"Project": &in.Project, "Ticket": &in.Ticket, "Session": &in.Session, "Purpose": &in.Purpose, "BudgetUnits": &in.BudgetUnits}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	for dec.More() {
		tok, err := dec.Token()
		name, ok := tok.(string)
		if err != nil || !ok || fields[name] == nil || dec.Decode(fields[name]) != nil {
			return false
		}
		delete(fields, name)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return false
	}
	if _, ok := fields["BudgetUnits"]; ok {
		in.BudgetUnits = 32000
	}
	switch in.Purpose {
	case "":
		in.Purpose = "handoff"
	case "handoff", "review", "resume", "recovery":
	default:
		return false
	}
	return in.Project != uuid.Nil && in.Ticket != uuid.Nil && (in.Session == nil || *in.Session != uuid.Nil) && in.BudgetUnits >= 512 && in.BudgetUnits <= 128000
}

type ownerPreview struct {
	Preview      cp.Result `json:"preview"`
	Pointer      cp.Result `json:"pointer"`
	Generated    string    `json:"generated_at"`
	Availability string    `json:"session_availability"`
	Unknown      []string  `json:"unknown"`
}

// Only the state of the selected session is returned. Ticket-level previews
// do not silently select a session, even when only one is linked.
func previewTarget(ctx context.Context, q db.DBTX, w uuid.UUID, in previewRequest) (string, string, error) {
	var key, status string
	err := q.QueryRow(ctx, linkedSessionsCTE+`, sessions AS (
  SELECT DISTINCT c.id,c.ended_at IS NOT NULL ended, live.id IS NOT NULL reachable
  FROM linked l JOIN collaboration_sessions c ON (c.workspace_id,c.project_id,c.id)=($1,$2,l.session_id)
  LEFT JOIN live_device_sessions live ON (live.workspace_id,live.project_id,live.id)=(c.workspace_id,c.project_id,c.id)
  WHERE $4::uuid IS NULL OR c.id=$4)
 SELECT n.ticket_key, CASE
 WHEN NOT EXISTS(SELECT FROM sessions) THEN 'none'
 WHEN $4::uuid IS NULL AND (SELECT count(*) FROM sessions)>1 THEN 'multiple'
 WHEN EXISTS(SELECT FROM sessions WHERE ended) THEN 'ended'
 WHEN EXISTS(SELECT FROM sessions WHERE reachable) THEN 'linked'
 ELSE 'unavailable' END
 FROM ticket_work t JOIN projects p ON (p.workspace_id,p.id)=(t.workspace_id,t.project_id)
 JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(t.workspace_id,t.project_id,t.id)
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND NOT p.archived`, w, in.Project, in.Ticket, in.Session).Scan(&key, &status)
	if err == nil && status == "none" && in.Session != nil {
		err = pgx.ErrNoRows
	}
	return key, status, err
}

func (s *ownerServer) readPreview(ctx context.Context, in previewRequest) (ownerPreview, error) {
	var out ownerPreview
	w := s.store.Workspace
	err := pgx.BeginTxFunc(ctx, s.store.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		key, status, e := previewTarget(ctx, tx, w, in)
		if e != nil {
			return e
		}
		formal, f, e := db.New(tx).PreviewFacts(ctx, db.RemoteContextParams{WorkspaceID: w, ProjectID: in.Project, ID: in.Ticket})
		if e != nil {
			return e
		}
		out.Generated = f.AsOf
		out.Availability = status
		out.Unknown = []string{}
		for _, kind := range []string{"merge", "delivery", "deployment", "acceptance", "checks", "runtime"} {
			if f.Availability[kind] != "recorded" {
				out.Unknown = append(out.Unknown, kind)
			}
		}
		input, e := previewInput(in, key, formal, f)
		if e != nil {
			return e
		}
		// Owner preview is references only and never retrieves Memory.
		raw, e := db.New(tx).RuleBasis(ctx, w, in.Project, s.charterSourceID(), formal, false)
		if e != nil {
			return e
		}
		var basis knowledge.Foundations
		if e = json.Unmarshal(raw, &basis); e != nil {
			return e
		}
		for _, ref := range basis.Sources {
			if !ref.Fixed && len(ref.Spaces) == 0 {
				continue
			}
			id := fmt.Sprintf("adopted/%s/%s/%d", ref.Project, ref.Document, ref.Revision)
			input.Blocks = append(input.Blocks, cp.Block{ID: id, Kind: "reference", Authority: "policy", Required: true, Text: fmt.Sprintf("已采用的宪章 · 第 %d 版", ref.Revision), Refs: []cp.SourceRef{{Source: "hub", ObjectID: ref.Document, Version: fmt.Sprint(ref.Revision), Locator: id}}})
		}
		if len(basis.Conflicts) > 0 {
			input.Conflicts = append(input.Conflicts, cp.Gap{Kind: "requirements", Reason: "review_required"})
		}
		options := cp.Options{Purpose: in.Purpose, Mode: "preview", Format: "json", Budget: in.BudgetUnits}
		if out.Preview, e = cp.Compile(input, options); e != nil {
			return e
		}
		options.Mode = "pointer"
		out.Pointer, e = cp.Compile(cp.Input{TicketKey: key, Basis: cp.Basis{ProjectID: in.Project.String()}}, options)
		return e
	})
	return out, err
}

func (s *ownerServer) contextPreview(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	w.Header().Set("Cache-Control", "no-store")
	var in previewRequest
	if !in.read(w, r) {
		w.WriteHeader(400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var out ownerPreview
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		out, err = s.readPreview(ctx, in)
		if err != nil {
			break
		}
		// A new read view also catches reports that leave the formal snapshot intact.
		fresh, e := s.readPreview(ctx, in)
		if e != nil {
			err = e
			break
		}
		if out.Preview.ContentID == fresh.Preview.ContentID && out.Availability == fresh.Availability && out.Pointer.ContentID == fresh.Pointer.ContentID {
			out = fresh
			err = nil
			break
		}
		err = db.ErrFactsChanged
	}
	cookie, e := r.Cookie(ownerCookie)
	if e != nil {
		w.WriteHeader(401)
		return
	}
	caller, e := s.store.Resolve(ctx, cookie.Value)
	if ctx.Err() != nil {
		w.WriteHeader(503)
		return
	}
	if e != nil || caller.ActorID != owner.String() {
		w.WriteHeader(403)
		return
	}
	var p *cp.Problem
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		w.WriteHeader(404)
	case errors.Is(err, db.ErrFactsChanged) || errors.As(err, &p) && p.Code == "source_changed":
		w.WriteHeader(409)
		_ = json.NewEncoder(w).Encode(cp.Fail("source_changed"))
	case errors.As(err, &p):
		w.WriteHeader(422)
		_ = json.NewEncoder(w).Encode(p)
	case err != nil:
		w.WriteHeader(503)
	default:
		body, err := json.Marshal(out)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		if len(body) > cp.EnvelopeLimit {
			w.WriteHeader(422)
			_ = json.NewEncoder(w).Encode(cp.Fail("envelope_limit"))
			return
		}
		_, _ = w.Write(body)
	}
}

type previewPublication struct {
	ID       uuid.UUID
	Revision int64
}

func previewInput(in previewRequest, key string, formal json.RawMessage, f cp.Facts) (cp.Input, error) {
	var v struct {
		Ticket struct {
			ID         uuid.UUID
			Project    uuid.UUID `json:"project_id"`
			Title      string
			Version    int64 `json:"task_version"`
			Definition struct {
				Goal  string
				Specs []uuid.UUID `json:"spec_ids"`
			}
		}
		Instruction *previewPublication
		Specs       []previewPublication
		Ancestors   []struct {
			ID      uuid.UUID `json:"ticket_id"`
			Version int64     `json:"task_version"`
		}
	}
	x := cp.Input{TicketKey: key, Basis: cp.Basis{ProjectID: in.Project.String(), TicketID: in.Ticket.String(), State: f.State, RowVersion: f.RowVersion, SnapshotID: f.SnapshotID, PublicationVersions: map[string]int64{}}}
	if json.Unmarshal(formal, &v) != nil || (v.Ticket.ID != uuid.Nil && v.Ticket.ID != in.Ticket) ||
		(v.Ticket.Project != uuid.Nil && v.Ticket.Project != in.Project) {
		return x, cp.Fail("source_changed")
	}
	gap := func(k, why string) { x.Missing = append(x.Missing, cp.Gap{Kind: k, Reason: why}) }
	gap("workspace", "not_loaded")
	gap("memory", "not_loaded")
	gap("requirements", "references_only")
	if strings.HasPrefix(f.SnapshotID, "preview:") {
		gap("snapshot", "not_materialized")
	}
	add := func(id, kind, authority, body string, object uuid.UUID, version any) {
		if db.SensitiveFact(body) {
			gap(kind, "redacted")
			return
		}
		x.Blocks = append(x.Blocks, cp.Block{ID: id, Kind: kind, Required: true, Authority: authority, Text: body, Refs: []cp.SourceRef{{Source: "hub", ObjectID: object.String(), Version: fmt.Sprint(version), Locator: id}}})
	}
	if v.Ticket.Version > 0 {
		add("ticket", "ticket", "requirement", key+" · "+v.Ticket.Title, in.Ticket, v.Ticket.Version)
		if strings.TrimSpace(v.Ticket.Definition.Goal) != "" {
			add("goal", "goal", "requirement", v.Ticket.Definition.Goal, in.Ticket, v.Ticket.Version)
		} else {
			gap("goal", "not_recorded")
		}
	} else {
		add("ticket", "ticket", "requirement", key+" · "+v.Ticket.Title, in.Ticket, f.SnapshotID)
		gap("definition", "not_recorded")
	}
	add("status", "status", "verified", "工单状态 "+f.State, in.Ticket, f.RowVersion)
	doc := func(kind string, d previewPublication) {
		if d.ID == uuid.Nil || d.Revision < 1 {
			gap(kind, "missing_reference")
			return
		}
		id := kind + "/" + d.ID.String()
		x.Basis.PublicationVersions[id] = d.Revision
		add(id, kind, "policy", fmt.Sprintf("第 %d 版", d.Revision), d.ID, d.Revision)
	}
	if v.Instruction != nil {
		doc("instruction", *v.Instruction)
	} else {
		gap("instruction", "not_recorded")
	}
	for _, d := range v.Specs {
		doc("spec", d)
	}
	for _, id := range v.Ticket.Definition.Specs {
		if x.Basis.PublicationVersions["spec/"+id.String()] == 0 {
			gap("spec", "missing_reference")
		}
	}
	for _, a := range v.Ancestors {
		if a.Version <= 0 || a.ID == uuid.Nil {
			gap("ancestor", "missing_reference")
			continue
		}
		add("ancestor/"+a.ID.String(), "ancestor", "requirement", fmt.Sprintf("第 %d 版", a.Version), a.ID, a.Version)
	}
	err := cp.ApplyFacts(&x, f)
	return x, err
}
