package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	d "github.com/zxy920319/WuMode-Hub/internal/desktop"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Owner authorization is checked by ServeHTTP, Agent identity by the
// existing grant service. Neither is accepted as a Desktop credential.
func (s *ownerServer) desktopAPI(w http.ResponseWriter, r *http.Request, owner uuid.UUID) {
	w.Header().Set(compat.VersionHeader, remote.Version)
	if r.Method != "POST" || !single(r, "Content-Type", "application/json") {
		w.WriteHeader(400)
		return
	}
	op := strings.TrimPrefix(r.URL.Path, d.Prefix)
	if owner != uuid.Nil {
		op = strings.TrimPrefix(r.URL.Path, "/owner/desktop/")
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, d.Limit))
	t, body, bad := d.Parse(op, data)
	if err != nil || bad != nil || uuid.UUID(t.Workspace) != s.store.Workspace {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	g := db.Grants{Owners: s.store, Keys: s.keys}
	ws, p, e := s.store.Workspace, uuid.UUID(t.Project), uuid.UUID(t.Execution)
	var agent, sid uuid.UUID
	var verifier d.Hash
	var token string
	operation := authority.Operation{WorkspaceID: ws.String(), ProjectID: p.String(), Scope: authority.ExecutionStart}
	if owner == uuid.Nil {
		raw := r.Header.Get("Authorization")
		if len(r.Header.Values("Cookie")) != 0 || !compat.SingleHeader(r, compat.VersionHeader, remote.Version) || !single(r, "Authorization", raw) || !strings.HasPrefix(raw, "Bearer ") {
			w.WriteHeader(401)
			return
		}
		token = strings.TrimPrefix(raw, "Bearer ")
		switch op {
		case "dispatch", "status", "cancel":
			native := r.Header.Get(compat.NativeHeader)
			if native == "" || len(native) > 256 || !compat.SingleHeader(r, compat.NativeHeader, native) {
				w.WriteHeader(403)
				return
			}
			if op == "status" {
				operation.Scope = authority.Read
			}
			id, decision, err := g.AuthorizeNative(ctx, token, operation, native)
			if err != nil || decision != authority.Allowed || id.ActorID != uuid.UUID(t.Operator).String() || id.BoundProjectID != p.String() {
				w.WriteHeader(403)
				return
			}
			agent = id.Grant
			sid = uuid.MustParse(id.SessionID)
		case "offer", "poll", "receipt", "withdraw", "decline", "model-once", "apply-once", "disconnect", "probe":
			if len(token) != 68 || !strings.HasPrefix(token, "wd1_") || len(r.Header.Values(compat.NativeHeader)) != 0 {
				w.WriteHeader(403)
				return
			}
			verifier = sha256.Sum256([]byte(token))
		default:
			w.WriteHeader(403)
			return
		}
	} else if op != "pair" && op != "revoke" {
		w.WriteHeader(403)
		return
	}

	var out any
	err = pgx.BeginFunc(ctx, s.store.Pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		var ok bool
		if owner != uuid.Nil {
			if err := tx.QueryRow(ctx, `SELECT true FROM owner_sessions WHERE workspace_id=$1 AND id=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR SHARE`, ws, owner).Scan(&ok); err != nil {
				return err
			}
		}
		if agent != uuid.Nil {
			if err := g.RecheckRemoteWrite(ctx, q, token, operation, agent, p, sid); err != nil {
				return err
			}
		}
		audit := func(epoch, seq int64) error {
			_, err := tx.Exec(ctx, `INSERT INTO desktop_audit(workspace_id,project_id,execution_id,action,epoch,sequence) VALUES($1,$2,$3,$4,$5,$6)`, ws, p, e, op, epoch, seq)
			return err
		}
		if op == "revoke" {
			// Allow withdrawal even if the original task has already ended.
			if err := tx.QueryRow(ctx, `UPDATE desktop_delegations SET revoked_at=clock_timestamp()
 WHERE workspace_id=$1 AND project_id=$2 AND execution_id=$3 AND revoked_at IS NULL AND binding::jsonb->'target'=$4::jsonb RETURNING true`, ws, p, e, asJSON(t)).Scan(&ok); err != nil {
				return err
			}
			out = true
			return audit(0, 0)
		}
		var execSession, issuerDevice uuid.UUID
		err := tx.QueryRow(ctx, `SELECT s.id,s.device_id FROM executions e
 JOIN ticket_work t ON (t.workspace_id,t.project_id,t.id,t.session_id,t.assignment_epoch)=(e.workspace_id,e.project_id,e.ticket_id,e.session_id,e.assignment_epoch)
 JOIN projects p ON (p.workspace_id,p.id)=(t.workspace_id,t.project_id)
 JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id)=(e.workspace_id,e.project_id,e.session_id)
 JOIN execution_devices d ON (d.workspace_id,d.id)=(s.workspace_id,s.device_id)
 JOIN execution_devices dest ON dest.workspace_id=s.workspace_id AND dest.id=$6
 JOIN actors a ON (a.workspace_id,a.id)=(s.workspace_id,s.actor_id)
 WHERE e.workspace_id=$1 AND e.project_id=$2 AND e.id=$3 AND e.ticket_id=$4 AND t.row_version=$5
 AND dest.revoked_at IS NULL AND s.actor_id=$7 AND e.state='active' AND t.state='in_progress'
 AND s.ended_at IS NULL AND d.revoked_at IS NULL AND NOT a.disabled AND NOT p.archived FOR SHARE`,
			ws, p, e, uuid.UUID(t.Ticket), t.Revision, uuid.UUID(t.Device), uuid.UUID(t.Operator)).Scan(&execSession, &issuerDevice)
		if err != nil {
			return err
		}
		if agent != uuid.Nil && execSession != sid {
			return d.Denied
		}
		target := db.RemoteContextParams{WorkspaceID: ws, ProjectID: p, ID: uuid.UUID(t.Ticket)}
		current, err := q.LiveContext(ctx, target)
		if err != nil {
			return err
		}
		assigned, run, changed, err := q.CurrentRun(ctx, target, t.Revision, execSession, current.SnapshotID)
		if err != nil || changed || current.SnapshotID != uuid.UUID(t.Snapshot) || !assigned || run == nil || *run != e {
			return d.Denied
		}
		var paired bool
		if op == "pair" {
			pair := body.(*d.Pair)
			if !pair.Plan.Valid() || pair.Verifier == (d.Hash{}) {
				return d.Denied
			}
			tag, err := tx.Exec(ctx, `INSERT INTO desktop_delegations(workspace_id,project_id,execution_id,owner_session,verifier,binding)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, ws, p, e, owner, pair.Verifier[:], asJSON(pair.Plan))
			if err != nil {
				return err
			}
			paired = tag.RowsAffected() == 1
		}
		var state d.Delivery
		var plan d.Plan
		var stored []byte
		var deadline *int64
		var now int64
		err = tx.QueryRow(ctx, `SELECT verifier,binding,delivery,floor(extract(epoch from expires_at))::bigint
 FROM desktop_delegations WHERE workspace_id=$1 AND project_id=$2 AND execution_id=$3 AND revoked_at IS NULL FOR UPDATE`, ws, p, e).Scan(&stored, &plan, &state, &deadline)
		if err != nil {
			return err
		}
		if plan.Target != t {
			return d.Denied
		}
		// An approved destination can differ from the Agent device. Never
		// infer its workspace from a shared project name or local path.
		if err := tx.QueryRow(ctx, `SELECT true FROM workspace_bindings WHERE workspace_id=$1
 AND project_id=$2 AND device_id=$3 AND sha256(uuid_send(id))=$4 FOR SHARE`,
			ws, p, uuid.UUID(t.Device), plan.Worktree[:]).Scan(&ok); err != nil {
			return err
		}
		if op == "pair" {
			pair := body.(*d.Pair)
			if pair.Plan != plan || subtle.ConstantTimeCompare(stored, pair.Verifier[:]) != 1 {
				return d.Denied
			}
		} else if agent == uuid.Nil && subtle.ConstantTimeCompare(stored, verifier[:]) != 1 {
			return d.Denied
		}
		// The issuer's grant and device must remain valid throughout delivery.
		grant := state.AgentGrant
		if grant == uuid.Nil && op == "dispatch" {
			grant = agent
		}
		if grant != uuid.Nil {
			if agent != uuid.Nil && agent != grant {
				return d.Denied
			}
			err = tx.QueryRow(ctx, `SELECT true FROM agent_grants g JOIN collaboration_sessions s
 ON (s.workspace_id,s.project_id,s.id)=(g.workspace_id,g.project_id,g.session_id)
 WHERE g.workspace_id=$1 AND g.project_id=$2 AND g.id=$3 AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp()
 AND 'execution:start'=ANY(g.scopes) AND s.device_id=$4 AND s.actor_id=$5 AND (g.codex_device OR s.id=$6) FOR SHARE`, ws, p, grant, issuerDevice, uuid.UUID(t.Operator), execSession).Scan(&ok)
			if err != nil {
				return err
			}
		}
		if err = tx.QueryRow(ctx, "SELECT floor(extract(epoch from clock_timestamp()))::bigint").Scan(&now); err != nil {
			return err
		}
		// The owner approved this exact execution. Only the transport lease
		// rolls forward. An explicit deadline always caps it.
		until := now + d.LeaseSeconds
		if deadline != nil {
			until = min(until, *deadline)
		}
		if now >= until {
			return d.Denied
		}
		if op == "pair" {
			out = true
			if !paired {
				return nil
			}
			return audit(0, 0)
		}
		// Read-only proof of a matching binding, never a new lease or dispatch.
		if op == "probe" {
			if *body.(*d.Plan) != plan {
				return d.Denied
			}
			out = map[string]any{"bound": plan}
			return nil
		}
		// Only the matching Desktop can disconnect a pristine pairing.
		// The row lock serializes this decision with the first offer. Never
		// strand an in-flight turn or its outstanding evidence.
		if op == "disconnect" {
			if *body.(*d.Plan) != plan {
				return d.Denied
			}
			tag, err := tx.Exec(ctx, `UPDATE desktop_delegations SET revoked_at=clock_timestamp()
 WHERE workspace_id=$1 AND project_id=$2 AND execution_id=$3 AND revoked_at IS NULL
 AND (expires_at IS NULL OR expires_at>clock_timestamp()) AND delivery::jsonb='{}'::jsonb`, ws, p, e)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return d.Denied
			}
			out = map[string]any{"disconnected": plan}
			return audit(0, 0)
		}
		before := asJSON(state)
		out, err = state.Apply(plan, op, body, agent, now, until)
		if err != nil {
			return err
		}
		after := asJSON(state)
		if before == after {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE desktop_delegations SET delivery=$4 WHERE workspace_id=$1 AND project_id=$2 AND execution_id=$3`, ws, p, e, after)
		if err != nil {
			return err
		}
		var seq, epoch int64
		if state.Current != nil {
			epoch = state.Current.Epoch
		}
		if op == "receipt" {
			seq = body.(*d.Receipt).Seq
		}
		return audit(epoch, seq)
	})
	if errors.Is(err, d.Denied) || errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(403)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
