package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"strings"
)

const businessDecisionJSON = `json_build_object('decision',id,'project',project_id,'operation',operation,'input',input,'expires',expires,
 'state',CASE WHEN used_at IS NOT NULL THEN 'applied' WHEN expires<=clock_timestamp() THEN 'expired' WHEN approved THEN 'approved' WHEN approved=false THEN 'cancelled' ELSE 'pending' END,
 'owner_path','/owner/#decision='||id::text)`

// Lookup never creates, consumes or refreshes a decision. A missing row and
// a binding mismatch are indistinguishable to the caller. Even after an
// operation changes its target, the original caller can check for 'applied'.
func checkBusinessDecision(ctx context.Context, tx pgx.Tx, c db.Command, device uuid.UUID, t businessTask, id uuid.UUID) ([]byte, error) {
	digest := sha256.Sum256(t.Input)
	var result []byte
	err := tx.QueryRow(ctx, `SELECT `+businessDecisionJSON+` FROM business_decisions
 WHERE workspace_id=$1 AND project_id=$2 AND device=$3 AND actor=$4 AND session_id=$5
 AND request_key=$6 AND id=$7 AND operation=$8 AND input_digest=$9`,
		c.WorkspaceID, c.ProjectID, device, c.ActorID, c.SessionID, c.Key, id, t.Operation, digest[:]).Scan(&result)
	if err == pgx.ErrNoRows {
		return nil, businessHTTPError(403)
	}
	return result, err
}

// A decision binds one immutable action to the original project, identity,
// session and request key. Possessing the reference never confers approval.
func requestBusinessDecision(ctx context.Context, tx pgx.Tx, c db.Command, d uuid.UUID, t businessTask) ([]byte, error) {
	if len(t.Input) == 0 || len(t.Input) > 64<<10 {
		return nil, db.ErrInvalidCommand
	}
	target, err := decisionTarget(ctx, tx, c, t)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(t.Input)
	var result []byte
	err = tx.QueryRow(ctx, `INSERT INTO business_decisions AS b(workspace_id,project_id,id,device,actor,session_id,request_key,operation,input,target,input_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
 ON CONFLICT(workspace_id,project_id,actor,session_id,request_key) DO UPDATE SET request_key=b.request_key
 WHERE b.operation=excluded.operation AND b.input_digest=excluded.input_digest AND b.target=excluded.target
 RETURNING `+businessDecisionJSON, c.WorkspaceID, c.ProjectID, uuid.New(), d, c.ActorID, c.SessionID, c.Key, t.Operation, t.Input, target, digest[:]).Scan(&result)
	return result, err
}

func approveBusinessOperation(ctx context.Context, tx pgx.Tx, c db.Command, t businessTask) error {
	digest := sha256.Sum256(t.Input)
	var saved []byte
	err := tx.QueryRow(ctx, `UPDATE business_decisions SET used_at=clock_timestamp()
 WHERE workspace_id=$1 AND project_id=$2 AND actor=$3 AND session_id=$4 AND request_key=$5
 AND id=$6 AND operation=$7 AND input_digest=$8 AND approved AND expires>clock_timestamp() AND used_at IS NULL RETURNING target`,
		c.WorkspaceID, c.ProjectID, c.ActorID, c.SessionID, c.Key, t.Decision, t.Operation, digest[:]).Scan(&saved)
	if err == pgx.ErrNoRows {
		return businessHTTPError(403)
	}
	if err != nil {
		return err
	}
	target, err := decisionTarget(ctx, tx, c, t)
	if err != nil {
		return err
	}
	var same bool
	if err := tx.QueryRow(ctx, "SELECT $1::jsonb=$2::jsonb", saved, target).Scan(&same); err != nil {
		return err
	}
	if !same {
		return pgx.ErrNoRows
	}
	return nil
}

// Only the authenticated owner router can reach this endpoint. The browser
// first reads the immutable request, then posts its decision with CSRF.
func (s *ownerServer) businessDecision(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	var in struct {
		ID      uuid.UUID
		Approve *bool
	}
	if !readLimited(w, r, &in, 4096) || in.ID == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ws, ctx, pool := s.store.Workspace, r.Context(), s.store.Pool
	var raw []byte
	if in.Approve == nil {
		err := pool.QueryRow(ctx, `SELECT json_build_object(
   'project',p.name,'project_id',p.id,'agent',b.actor,'device',b.device,'name',d.label,'profile',i.profile_label,
   'operation',b.operation,'target',b.target,'input',b.input,'request_id',b.request_key,
   'expires',b.expires,'server_time',clock_timestamp(),'approved',b.approved,
   'expired',b.expires<=clock_timestamp(),'applied',b.used_at IS NOT NULL,
   'active',d.revoked_at IS NULL AND EXISTS (SELECT FROM business_access a
     WHERE (a.workspace_id,a.device,a.actor)=(b.workspace_id,b.device,b.actor) AND a.revoked_at IS NULL))
   FROM business_decisions b JOIN projects p ON (b.workspace_id,b.project_id)=(p.workspace_id,p.id)
   JOIN execution_devices d ON (d.workspace_id,d.id)=(b.workspace_id,b.device)
   LEFT JOIN agent_instances i ON (i.workspace_id,i.device_id,i.actor_id)=(b.workspace_id,b.device,b.actor)
   WHERE b.workspace_id=$1 AND b.id=$2`, ws, in.ID).Scan(&raw)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		w.Write(raw)
		return
	}
	tag, err := pool.Exec(ctx, `UPDATE business_decisions b SET approved=$3,decided_by=$4,decided_at=clock_timestamp()
 WHERE b.workspace_id=$1 AND b.id=$2 AND b.approved IS NULL AND expires>clock_timestamp()
 AND EXISTS (SELECT FROM business_access a JOIN execution_devices d ON d.workspace_id=a.workspace_id AND d.id=a.device
 WHERE (a.workspace_id,a.device,a.actor)=(b.workspace_id,b.device,b.actor) AND a.revoked_at IS NULL AND d.revoked_at IS NULL)`, ws, in.ID, *in.Approve, owner)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if tag.RowsAffected() != 1 {
		w.WriteHeader(409)
		return
	}
	w.WriteHeader(204)
}

// Derive the target from current records. Approval freezes both the proposed
// change and the resource version shown to the person making the decision.
func decisionTarget(ctx context.Context, tx pgx.Tx, c db.Command, t businessTask) ([]byte, error) {
	ws, p := c.WorkspaceID, c.ProjectID
	var target any
	switch t.Operation {
	case "workspace.record", "workspace.bind":
		var x panelCommand
		if !strictBusiness(t.Input, &x) || x.Action != "" || x.Project != uuid.Nil || x.ID == uuid.Nil {
			return nil, db.ErrInvalidCommand
		}
		if t.Operation == "workspace.record" {
			var title, source string
			if err := tx.QueryRow(ctx, `SELECT title,source FROM project_records WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND version=$4 AND kind IN ('candidate','deferred') AND recipient IS NULL`, ws, p, x.ID, x.Version).Scan(&title, &source); err != nil {
				return nil, err
			}
			if x.Title != title || x.Note != source || strings.TrimSpace(x.Body) == "" {
				return nil, db.ErrInvalidCommand
			}
			target = map[string]any{"title": title, "id": x.ID, "version": x.Version, "change": x.Kind, "source": source}
		} else {
			var version int64
			if x.Name == "" {
				return nil, db.ErrInvalidCommand
			}
			if err := tx.QueryRow(ctx, `SELECT version FROM effective_repositories WHERE workspace_id=$1 AND project_id=$2`, ws, p).Scan(&version); err != nil {
				return nil, err
			}
			target = map[string]any{"repository": x.Name, "version": version}
		}
	case "assistant.review", "assistant.develop":
		var a assistantInput
		if !strictBusiness(t.Input, &a) || a.TicketID == uuid.Nil || a.DeviceID == uuid.Nil || a.SnapshotID == uuid.Nil || a.LeaseID == uuid.Nil || a.ProjectID != uuid.Nil || a.RequestID != uuid.Nil || a.Action != "" || a.ConfirmDevelopment {
			return nil, db.ErrInvalidCommand
		}
		live, err := db.New(tx).LiveContext(ctx, db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: a.TicketID})
		if err != nil {
			return nil, err
		}
		if live.SnapshotID != a.SnapshotID {
			return nil, pgx.ErrNoRows
		}
		var model string
		if err := tx.QueryRow(ctx, "SELECT model FROM assistant_devices WHERE workspace_id=$1 AND project_id=$2 AND device_id=$3 AND revoked_at IS NULL", ws, p, a.DeviceID).Scan(&model); err != nil {
			return nil, err
		}
		var v struct{ Ticket struct{ Title string } }
		if err := json.Unmarshal([]byte(live.CanonicalJson), &v); err != nil {
			return nil, err
		}
		target = map[string]any{"title": v.Ticket.Title, "ticket": a.TicketID, "version": live.RowVersion, "snapshot": live.SnapshotID, "device": a.DeviceID, "model": model, "agent": a.Agent, "delivery": a.Delivery}
	case "calendar.personal.notify":
		var row calendarRow
		if !strictBusiness(t.Input, &row) || row.ID == uuid.Nil {
			return nil, db.ErrInvalidCommand
		}
		v := calendarView{tx: tx, workspace: ws, project: p}
		if err := tx.QueryRow(ctx, "SELECT id FROM actors WHERE workspace_id=$1 AND role='owner' AND NOT disabled", ws).Scan(&v.owner); err != nil {
			return nil, err
		}
		item, err := db.New(tx).GetCalendarItem(ctx, db.GetCalendarItemParams{WorkspaceID: ws, OwnerID: v.owner, ID: row.ID})
		if err != nil {
			return nil, err
		}
		if item.RowVersion != row.Version || item.Archived || item.ProjectID.Valid && item.ProjectID.Bytes != p {
			return nil, pgx.ErrNoRows
		}
		v.stage = func(r db.Reminder, _ db.ReminderPolicy) error {
			target = map[string]any{"id": row.ID, "version": row.Version, "title": item.Title, "channel": r.Channel, "scheduled_at": r.Due.UTC(), "zone": item.TimeZone}
			return nil
		}
		if err := v.remind(ctx, item, row, true); err != nil {
			return nil, db.ErrInvalidCommand
		}
	default:
		return nil, db.ErrInvalidCommand
	}
	return json.Marshal(target)
}
