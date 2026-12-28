package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/activity"
)

type activityBinding struct {
	Project uuid.UUID       `json:"project_id"`
	Session uuid.UUID       `json:"session_id"`
	Tickets json.RawMessage `json:"tickets"`
}
type activityItem struct {
	activity.Snapshot
	Device     uuid.UUID         `json:"device_id"`
	Agent      string            `json:"agent"`
	Child      string            `json:"child_id,omitempty"`
	ReceivedAt time.Time         `json:"received_at"`
	LastEvent  activity.Event    `json:"last_event"`
	Bindings   []activityBinding `json:"bindings"`
}
type activityPage struct {
	AsOf       time.Time            `json:"as_of"`
	ValidUntil *time.Time           `json:"valid_until,omitempty"`
	Registered int                  `json:"registered"`
	Total      int                  `json:"total"`
	Counts     map[string]int       `json:"counts"`
	Items      []activityItem       `json:"items"`
	Devices    map[uuid.UUID]string `json:"devices,omitempty"`
	Agents     []string             `json:"agents,omitempty"`
}

// Restrict sources before merging identities and counting. A prior grant's
// events never become visible through a replacement grant. Historical results
// stay on the original execution. Do not copy progress, block or evidence text.
const activitySQL = `WITH visible AS (
 SELECT a.*, s.device_id,s.native_id,i.provider
 FROM session_activity a
 JOIN agent_grants g ON (g.workspace_id,g.project_id,g.id)=(a.workspace_id,a.project_id,a.grant_id)
 JOIN live_device_sessions s ON (s.workspace_id,s.project_id,s.id)=(a.workspace_id,a.project_id,a.session_id)
 JOIN projects p ON (p.workspace_id,p.id)=(a.workspace_id,a.project_id)
 JOIN agent_instances i ON (i.workspace_id,i.device_id,i.id)=(a.workspace_id,s.device_id,s.profile_id)
 WHERE a.workspace_id=$1 AND NOT p.archived AND g.revoked_at IS NULL AND g.expires_at>statement_timestamp()
 AND ($2::uuid IS NULL OR a.project_id=$2) AND ($3::uuid IS NULL OR s.device_id=$3)
 AND ($4::text='' OR i.provider=$4) AND ($5::uuid IS NULL OR a.session_id=$5)
), ranked AS (
 SELECT *,max(generation) OVER (PARTITION BY project_id,session_id,child_id) newest,
 min(sequence) FILTER (WHERE observation->>'kind' IN ('session_end','child_end','disconnect'))
 OVER (PARTITION BY project_id,session_id,child_id,generation) terminal
 FROM visible
), signals AS (
 SELECT DISTINCT ON (project_id,session_id,child_id,category) *,
 CASE observation->>'kind' WHEN 'heartbeat' THEN 'contact' WHEN 'tool_start' THEN 'tool'
 WHEN 'tool_end' THEN 'tool' ELSE 'activity' END category
 FROM ranked WHERE generation=newest AND (terminal IS NULL OR sequence<=terminal)
 ORDER BY project_id,session_id,child_id,category,sequence DESC
), streams AS (
 SELECT project_id,session_id,device_id,provider,native_id,child_id,
 jsonb_agg(observation ORDER BY sequence) events,(array_agg(received_at ORDER BY sequence DESC))[1] received_at
 FROM signals GROUP BY project_id,session_id,device_id,provider,native_id,child_id
)
SELECT s.project_id,s.session_id,s.device_id,s.provider,s.native_id,s.child_id,s.events,s.received_at,d.label,
 CASE WHEN s.child_id<>'' THEN '[]'::jsonb ELSE coalesce((
 SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'ticket_id',t.id,'execution_id',e.id,'current',t.session_id IS NOT DISTINCT FROM s.session_id AND
 (e.id IS NULL OR (e.state='active' AND t.assignment_epoch=e.assignment_epoch)),
 'execution_state',e.state,'ticket_state',t.state,
 'last_report',(SELECT jsonb_build_object('request_id',pr.request_id,'at',pr.recorded_at) FROM remote_progress pr
  WHERE (pr.workspace_id,pr.project_id,pr.execution_id)=($1,s.project_id,e.id) ORDER BY pr.recorded_at DESC LIMIT 1),
 'last_verified_at',(SELECT max(v.observed_at) FROM evidence_ledger v
  WHERE (v.workspace_id,v.project_id,v.ticket_id)=($1,s.project_id,t.id)
  AND v.source_kind='provider_verified' AND v.outcome='pass' AND v.payload#>>'{Observation,Subject,ExecutionID}'=e.id::text),
 'block',CASE WHEN t.state='blocked' AND t.session_id=s.session_id AND e.state='active' AND t.assignment_epoch=e.assignment_epoch
  THEN (SELECT jsonb_build_object('version',r.version,'at',r.recorded_at) FROM run_events r
    WHERE (r.workspace_id,r.project_id,r.ticket_id,r.execution_id)=($1,s.project_id,t.id,e.id)
    AND r.kind='block' ORDER BY r.version DESC LIMIT 1) END
 )) ORDER BY t.id,e.started_at DESC)
 FROM ticket_work t LEFT JOIN executions e ON (e.workspace_id,e.project_id,e.ticket_id,e.session_id)=(t.workspace_id,t.project_id,t.id,s.session_id)
 WHERE (t.workspace_id,t.project_id)=($1,s.project_id) AND (t.session_id=s.session_id OR e.id IS NOT NULL)
 ),'[]'::jsonb) END
FROM streams s JOIN execution_devices d ON (d.workspace_id,d.id)=($1,s.device_id) ORDER BY s.project_id,s.session_id,s.child_id`

func readActivity(ctx context.Context, conn db.DBTX, workspace uuid.UUID, f activityFilter) (activityPage, error) {
	now := time.Now().UTC()
	page := activityPage{AsOf: now, Counts: map[string]int{}, Items: []activityItem{}}
	nullable := func(id uuid.UUID) any {
		if id == uuid.Nil {
			return nil
		}
		return id
	}
	rows, err := conn.Query(ctx, activitySQL, workspace, nullable(f.Project), nullable(f.Device), f.Agent, nullable(f.Session))
	if err != nil {
		return page, err
	}
	defer rows.Close()
	// Native IDs are transient comparison keys and never appear in the response.
	type identity struct {
		device                  uuid.UUID
		provider, native, child string
	}
	groups := map[identity]*activityItem{}
	for rows.Next() {
		var item activityItem
		var b activityBinding
		var native, label string
		var events []activity.Event
		if err := rows.Scan(&b.Project, &b.Session, &item.Device, &item.Agent, &native, &item.Child, &events, &item.ReceivedAt, &label, &b.Tickets); err != nil {
			return page, err
		}
		// The SQL has already restricted project, device, agent and grants.
		// Collect filter options before state filtering and pagination.
		if f.owner {
			if page.Devices == nil {
				page.Devices = make(map[uuid.UUID]string)
			}
			page.Devices[item.Device] = label
			if !slices.Contains(page.Agents, item.Agent) {
				page.Agents = append(page.Agents, item.Agent)
			}
		}
		item.Snapshot = activity.Replay(events, now)
		item.LastEvent = events[len(events)-1]
		key := identity{item.Device, item.Agent, native, item.Child}
		old := groups[key]
		if old == nil {
			item.Bindings = []activityBinding{b}
			groups[key] = &item
			continue
		}
		old.Bindings = append(old.Bindings, b)
		// Sequence is local to the authenticated stream. Compare observation time
		// across project bindings, never the arrival time of an offline replay.
		if item.LastContact.After(old.LastContact) {
			item.Bindings = old.Bindings
			groups[key] = &item
		}
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	slices.Sort(page.Agents)
	page.Registered = len(groups)
	for _, item := range groups {
		if f.State != "" && item.Activity != f.State {
			continue
		}
		if !item.Expired && item.Activity != "ended" && item.ExpiresAt.After(now) &&
			(page.ValidUntil == nil || item.ExpiresAt.Before(*page.ValidUntil)) {
			page.ValidUntil = &item.ExpiresAt
		}
		page.Items = append(page.Items, *item)
		page.Counts[item.Activity]++
	}
	slices.SortFunc(page.Items, func(a, b activityItem) int {
		if byTime := b.LastContact.Compare(a.LastContact); byTime != 0 {
			return byTime
		}
		if bySession := strings.Compare(a.Bindings[0].Session.String(), b.Bindings[0].Session.String()); bySession != 0 {
			return bySession
		}
		return strings.Compare(a.Child, b.Child)
	})
	page.Total = len(page.Items)
	page.Items = page.Items[min(f.Offset, page.Total):]
	page.Items = page.Items[:min(f.Limit, len(page.Items))]
	return page, nil
}
