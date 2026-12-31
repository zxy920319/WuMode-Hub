package postgres

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"strings"
	"time"
)

var ErrEmptyWorkspace = errors.New("no active projects")
var ErrPickupClosed = errors.New("connection closed")

type Consent struct {
	Business       bool
	Challenge      string
	Label          string
	Projects       []uuid.UUID
	Scopes         []authority.Scope
	MemoryRead     bool
	CreateProjects bool
	Expires        time.Time
}
type DeviceBundle struct {
	Receipt uuid.UUID `json:"Receipt,omitzero"`
	Device  uuid.UUID
	Hub     map[uuid.UUID]string
	Memory  map[uuid.UUID]string
	Vault   string
}

func (g Grants) ApproveDevice(ctx context.Context, owner uuid.UUID, c Consent) error {
	if c.Business {
		if len(c.Projects) != 0 || len(c.Scopes) != 0 || c.CreateProjects || c.MemoryRead || !c.Expires.IsZero() {
			return ErrGrant
		}
		var err error
		c.Projects, err = QueryRows(ctx, g.Pool, pgx.RowTo[uuid.UUID], "SELECT id FROM projects WHERE workspace_id=$1 AND NOT archived ORDER BY id", g.Workspace)
		if err != nil {
			return err
		}
		if len(c.Projects) == 0 {
			return ErrEmptyWorkspace
		}
		c.Scopes = businessScopes()
		c.MemoryRead = true
		c.CreateProjects = true
	}
	raw, err := hex.DecodeString(c.Challenge)
	if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != c.Challenge || len(c.Projects) == 0 || (!c.Business && len(c.Projects) > 32) || strings.TrimSpace(c.Label) == "" || len(c.Label) > 160 || strings.ContainsAny(c.Label, "\x00\r\n") || g.Keys == nil {
		return ErrGrant
	}
	if c.Expires.IsZero() {
		c.Expires = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	if !c.Expires.After(time.Now()) {
		return ErrGrant
	}
	if !validSelection(c.Scopes) {
		return ErrGrant
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return g.storeApproval(ctx, owner, c, data)
}
func validSelection(scopes []authority.Scope) bool {
	seen := map[authority.Scope]bool{}
	for _, scope := range scopes {
		switch scope {
		case authority.Read, authority.Claim, authority.PlanWrite, authority.ExecutionStart, authority.ExecutionReport, authority.ExecutionComplete, authority.VaultManage, authority.CalendarRead, authority.CalendarWrite, authority.SpecPublish, authority.InstructionPublish, authority.ProjectManage, authority.ReviewWrite:
		default:
			return false
		}
		if seen[scope] {
			return false
		}
		seen[scope] = true
	}
	return seen[authority.Read]
}
func (g Grants) storeApproval(ctx context.Context, owner uuid.UUID, c Consent, data []byte) error {
	return g.ownerChange(ctx, owner, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT count(*)=$3 FROM projects WHERE workspace_id=$1 AND id=ANY($2::uuid[]) AND NOT archived`, g.Workspace, c.Projects, len(c.Projects)).Scan(&ok); err != nil || !ok {
			return ErrGrant
		}
		tag, err := tx.Exec(ctx, `INSERT INTO device_consents(workspace_id,challenge,approved_by,selection) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, g.Workspace, c.Challenge, owner, data)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrGrant
		}
		return nil
	})
}

func productSecret() (string, []byte) {
	raw := make([]byte, 32)
	rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	h := sha256.Sum256([]byte(token))
	return token, h[:]
}

// The browser sees only a public SHA-256 challenge. The initiating application
// keeps its verifier protected until local installation is acknowledged.
func (g Grants) Connect(ctx context.Context, verifier string, native uuid.UUID, path, branch string) (DeviceBundle, error) {
	raw, err := hex.DecodeString(verifier)
	if err != nil || len(raw) != 32 || native == uuid.Nil || g.Keys == nil || strings.TrimSpace(path) == "" || strings.TrimSpace(branch) == "" || len(path) > 2048 || len(branch) > 512 || strings.ContainsAny(path+branch, "\r\n\x00") {
		return DeviceBundle{}, ErrGrant
	}
	hash := sha256.Sum256(raw)
	challenge := hex.EncodeToString(hash[:])
	w := g.Workspace
	var owner uuid.UUID
	err = g.Pool.QueryRow(ctx, `SELECT approved_by FROM device_consents WHERE workspace_id=$1 AND challenge=$2`, w, challenge).Scan(&owner)
	if err != nil {
		return DeviceBundle{}, err
	}
	d, actor, profile := uuid.New(), uuid.New(), uuid.New()
	out := DeviceBundle{Device: d, Hub: map[uuid.UUID]string{}, Memory: map[uuid.UUID]string{}}
	err = g.ownerChange(ctx, owner, func(tx pgx.Tx) error {
		var c struct {
			Consent
			Pickup *connectionPickup
		}
		var existing *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT selection,device FROM device_consents WHERE workspace_id=$1 AND challenge=$2 AND approved_by=$3 FOR UPDATE`, w, challenge, owner).Scan(&c, &existing)
		if err != nil {
			return err
		}
		if !c.Expires.After(time.Now()) {
			return ErrPickupClosed
		}
		if existing != nil {
			return g.resumeConnection(ctx, tx, verifier, *existing, native, c.Pickup, &out)
		}
		q := New(tx)
		if _, err = q.CreateActor(ctx, CreateActorParams{WorkspaceID: w, ID: actor, Role: "agent"}); err != nil {
			return err
		}
		if _, err = q.RegisterDevice(ctx, RegisterDeviceParams{WorkspaceID: w, ID: d, Label: c.Label, PublicID: uuid.New()}); err != nil {
			return err
		}
		if _, err = q.RegisterAgentInstance(ctx, RegisterAgentInstanceParams{WorkspaceID: w, DeviceID: d, ID: profile, ActorID: actor, Provider: "codex", ProfileLabel: "Codex"}); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE device_consents SET device=$3,redeemed_at=clock_timestamp() WHERE workspace_id=$1 AND challenge=$2`, w, challenge, d); err != nil {
			return err
		}
		if c.Business {
			if err = g.enableBusiness(ctx, tx, owner, d, profile, actor); err != nil {
				return err
			}
		}
		scopes := []string{}
		if c.CreateProjects {
			scopes = append(scopes, string(authority.ProjectCreate))
		}
		vault := false
		for _, s := range c.Scopes {
			scopes = append(scopes, string(s))
			vault = vault || s == authority.VaultManage
		}
		for _, p := range c.Projects {
			var locked uuid.UUID
			if err = tx.QueryRow(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 AND NOT archived FOR SHARE", w, p).Scan(&locked); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrPickupClosed
				}
				return err
			}
			binding, sid, gid := uuid.New(), uuid.New(), uuid.New()
			if _, err = q.BindWorkspace(ctx, BindWorkspaceParams{WorkspaceID: w, ProjectID: p, DeviceID: d, ID: binding, LocalPath: path, Branch: branch}); err != nil {
				return err
			}
			if _, err = q.RegisterSession(ctx, RegisterSessionParams{WorkspaceID: w, ProjectID: p, DeviceID: d, ProfileID: profile, BindingID: binding, ID: sid, ActorID: actor, NativeID: native.String()}); err != nil {
				return err
			}
			secret := make([]byte, 32)
			rand.Read(secret)
			token := "wu2_" + hex.EncodeToString(secret)
			digest, e := g.Keys.Digest(token)
			if e != nil {
				return e
			}
			if _, err = tx.Exec(ctx, `INSERT INTO agent_grants(workspace_id,id,project_id,session_id,verifier,scopes,issued_by,expires_at,codex_device)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,true)`, w, gid, p, sid, digest[:], scopes, owner, c.Expires); err != nil {
				return err
			}
			if err = g.record(ctx, tx, gid, owner, "issue", "", authority.Allowed); err != nil {
				return err
			}
			out.Hub[p] = token
			var mh []byte
			if c.MemoryRead {
				out.Memory[p], mh = productSecret()
			}
			if _, err = tx.Exec(ctx, `INSERT INTO consent_projects(workspace_id,device,project_id,grant_id,memory_hash) VALUES($1,$2,$3,$4,$5)`, w, d, p, gid, mh); err != nil {
				return err
			}
		}
		if vault {
			var vh []byte
			out.Vault, vh = productSecret()
			_, err = tx.Exec(ctx, `INSERT INTO vault_pairs(workspace_id,owner_id,device,token_hash,expires)
 SELECT workspace_id,id,$2,$3,$4 FROM actors WHERE workspace_id=$1 AND role='owner' AND NOT disabled`, w, d, vh, c.Expires)
			if err != nil {
				return err
			}
		}
		out.Receipt = uuid.New()
		aead, e := pickupCipher("connection:" + verifier)
		if e != nil {
			return e
		}
		payload, e := json.Marshal(out)
		if e != nil {
			return e
		}
		defer clear(payload)
		pickup := connectionPickup{Native: native, Receipt: out.Receipt, Sealed: aead.Seal(nil, nil, payload, pickupBinding(w, d, native, out.Receipt))}
		_, err = tx.Exec(ctx, `UPDATE device_consents SET selection=jsonb_set(selection,'{Pickup}',$3::jsonb) WHERE workspace_id=$1 AND challenge=$2`, w, challenge, pickup)
		return err
	})
	if err != nil {
		return DeviceBundle{}, err
	}
	return out, nil
}

const consentJoins = ` FROM consent_projects c JOIN agent_grants g ON (g.workspace_id,g.id,g.project_id)=(c.workspace_id,c.grant_id,c.project_id)
 JOIN execution_devices d ON (d.workspace_id,d.id)=(c.workspace_id,c.device)
 JOIN projects p ON (p.workspace_id,p.id)=(c.workspace_id,c.project_id)
 JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id,s.device_id)=(g.workspace_id,g.project_id,g.session_id,c.device)
 JOIN actors a ON a.workspace_id=s.workspace_id AND a.id=s.actor_id
`
const deviceFilter = ` WHERE c.workspace_id=$1 AND c.device=$2 AND NOT a.disabled AND NOT p.archived AND d.revoked_at IS NULL AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp()`

const consentForDevice = consentJoins + deviceFilter
const liveFilter = deviceFilter + " AND c.project_id=$3"

const liveConsent = consentJoins + liveFilter

func (q *Queries) CheckMemorySession(ctx context.Context, w, d, p, grant uuid.UUID) error {
	var id uuid.UUID
	return q.db.QueryRow(ctx, "SELECT g.id"+liveConsent+" AND c.memory_hash IS NOT NULL AND g.id=$4 FOR SHARE", w, d, p, grant).Scan(&id)
}

func (g Grants) CheckMemory(ctx context.Context, d, p uuid.UUID, token string) error {
	h := sha256.Sum256([]byte(token))
	var id uuid.UUID
	return pgx.BeginFunc(ctx, g.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT g.id"+liveConsent+" AND c.memory_hash=$4 FOR SHARE", g.Workspace, d, p, h[:]).Scan(&id); err != nil {
			return err
		}
		return g.record(ctx, tx, id, uuid.Nil, "authorize", "memory:read", authority.Allowed)
	})
}

func (q *Queries) VaultConsent(ctx context.Context, w, d uuid.UUID, p *uuid.UUID) (bool, error) {
	var linked bool
	if err := q.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM device_consents WHERE workspace_id=$1 AND device=$2)", w, d).Scan(&linked); err != nil || !linked {
		return false, err
	}
	if p == nil {
		return true, ErrGrant
	}
	var ok bool
	err := q.db.QueryRow(ctx, "SELECT true"+liveConsent+" AND 'vault:manage'=ANY(g.scopes) FOR SHARE", w, d, *p).Scan(&ok)
	return true, err
}

// MemoryIdentity is valid for one request only. Device consent spans chats,
// so the original grant session must not be reported as the calling chat.
type MemoryIdentity struct{ Device, Project, Grant uuid.UUID }

// AuthorizeMemory resolves the device from the project-bound product credential.
// No native session ID, cached decision or caller-supplied device is needed.
func (g Grants) AuthorizeMemory(ctx context.Context, p uuid.UUID, token string) (MemoryIdentity, error) {
	if token == "" || p == uuid.Nil {
		return MemoryIdentity{}, ErrGrant
	}
	h := sha256.Sum256([]byte(token))
	var result MemoryIdentity
	err := pgx.BeginFunc(ctx, g.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT device FROM consent_projects WHERE workspace_id=$1 AND project_id=$2 AND memory_hash=$3 LIMIT 2", g.Workspace, p, h[:])
		if err != nil {
			return err
		}
		device, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[uuid.UUID])
		if err == pgx.ErrNoRows || err == pgx.ErrTooManyRows {
			return ErrGrant
		}
		if err != nil {
			return err
		}
		result = MemoryIdentity{Device: device, Project: p}
		if err = tx.QueryRow(ctx, "SELECT g.id"+liveConsent+" AND c.memory_hash=$4 FOR SHARE", g.Workspace, device, p, h[:]).Scan(&result.Grant); err != nil {
			if err == pgx.ErrNoRows {
				return ErrGrant
			}
			return err
		}
		return g.record(ctx, tx, result.Grant, uuid.Nil, "authorize", "memory:read", authority.Allowed)
	})
	if err != nil {
		return MemoryIdentity{}, err
	}
	return result, nil
}

type connectionPickup struct {
	Native, Receipt uuid.UUID
	Sealed          []byte
}

func (g Grants) resumeConnection(ctx context.Context, tx pgx.Tx, verifier string, device, native uuid.UUID, pickup *connectionPickup, out *DeviceBundle) error {
	if pickup == nil || pickup.Native != native || len(pickup.Sealed) == 0 {
		return ErrPickupClosed
	}
	aead, err := pickupCipher("connection:" + verifier)
	if err != nil {
		return err
	}
	raw, err := aead.Open(nil, nil, pickup.Sealed, pickupBinding(g.Workspace, device, native, pickup.Receipt))
	if err != nil {
		return ErrPickupClosed
	}
	defer clear(raw)
	if json.Unmarshal(raw, out) != nil || out.Device != device || out.Receipt != pickup.Receipt {
		return ErrPickupClosed
	}
	// Never reconstruct a credential or deliver a replaced or revoked grant.
	for p, token := range out.Hub {
		digest, e := g.Keys.Digest(token)
		if e != nil {
			return e
		}
		var ok bool
		e = tx.QueryRow(ctx, "SELECT true"+liveConsent+" AND g.verifier=$4 FOR SHARE", g.Workspace, device, p, digest[:]).Scan(&ok)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrPickupClosed
		}
		if e != nil {
			return e
		}
	}
	return nil
}

// Repeated acknowledgements only confirm deletion, never return credentials.
func (g Grants) ConfirmConnection(ctx context.Context, verifier string, native, receipt uuid.UUID) error {
	raw, err := hex.DecodeString(verifier)
	if err != nil || len(raw) != 32 || native == uuid.Nil || receipt == uuid.Nil {
		return ErrGrant
	}
	hash := sha256.Sum256(raw)
	tag, err := g.Pool.Exec(ctx, `UPDATE device_consents SET selection=selection #- '{Pickup,Sealed}' WHERE workspace_id=$1 AND challenge=$2 AND selection#>>'{Pickup,Native}'=$3 AND selection#>>'{Pickup,Receipt}'=$4`, g.Workspace, hex.EncodeToString(hash[:]), native.String(), receipt.String())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrPickupClosed
	}
	return nil
}
