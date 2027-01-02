package core

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/authority"
	"github.com/zxy920319/WuMode-Hub/internal/core/board"
)

// ProjectPreview owns one isolated empty project. Its receipts live only as
// long as this instance. Never attach it to the installed application's data.
type ProjectPreview struct {
	mu                 sync.Mutex
	project            *board.Project
	workspace, created string
	verifier           authority.Verifier
	auditor            authority.Auditor
	receipts           map[receiptKey]board.Details
}

type receiptKey struct{ actor, session, key string }

func NewProjectPreview(workspace, id, key, name string, v authority.Verifier, a authority.Auditor) (*ProjectPreview, error) {
	if workspace == "" || v == nil || a == nil {
		return nil, board.ErrInvalid
	}
	p, err := board.NewProject(id, key, name, board.General)
	if err != nil {
		return nil, err
	}
	return &ProjectPreview{project: p, workspace: workspace, created: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), verifier: v, auditor: a, receipts: make(map[receiptKey]board.Details)}, nil
}

var keyPattern = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

func projectTag(d board.Details) string { return fmt.Sprintf(`"project-%s-v%d"`, d.ID, d.Version) }

// HandlerWithProjects enables the in-memory fixture only. Storage is used for readiness.
func HandlerWithProjects(storage Storage, projects *ProjectPreview) http.Handler {
	return apiHandler(storage, projects.patch)
}

func (p *ProjectPreview) patch(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code string) { projectFailure(w, status, code) }
	meta := map[string]any{"request_id": rand.Text()}
	id := chi.URLParam(r, "id")
	if len(id) != 36 || uuid.Validate(id) != nil {
		fail(400, "VALIDATION_FAILED")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(400, "VALIDATION_FAILED")
		return
	}
	// Read through trailing whitespace before locking so over-limit bodies
	// cannot be mistaken for malformed JSON or delay other writers.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512*1024))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		fail(413, "PAYLOAD_TOO_LARGE")
		return
	}
	var input map[string]*string
	if err != nil || json.Unmarshal(body, &input) != nil || len(input) != 1 || input["name"] == nil {
		fail(400, "VALIDATION_FAILED")
		return
	}

	token := ""
	if parts := strings.Fields(r.Header.Get("Authorization")); len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		token = parts[1]
	}
	// Serialize permission checks, replay lookup and mutation for this fixture.
	p.mu.Lock()
	defer p.mu.Unlock()
	op := authority.Operation{WorkspaceID: p.workspace, ProjectID: id, Scope: authority.PlanWrite}
	event, err := authority.CheckEvent(r.Context(), p.verifier, p.auditor, token, op, time.Now())
	if err != nil {
		fail(503, "AUTHORITY_UNAVAILABLE")
		return
	}
	switch event.Decision {
	case authority.Allowed:
	case authority.NotFound:
		fail(404, "NOT_FOUND")
		return
	case authority.Forbidden:
		fail(403, "FORBIDDEN")
		return
	default:
		fail(401, string(event.Decision))
		return
	}
	d := p.project.Details()
	if id != d.ID {
		fail(404, "NOT_FOUND")
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		fail(428, "PRECONDITION_REQUIRED")
		return
	}
	if !keyPattern.MatchString(key) {
		fail(400, "VALIDATION_FAILED")
		return
	}
	name := *input["name"]
	// The instance fixes workspace, project and operation. Name is the entire
	// canonical payload for this slice of the legacy PATCH contract.
	k := receiptKey{event.ActorID, event.SessionID, key}
	if previous, ok := p.receipts[k]; ok {
		if previous.Name != name {
			fail(409, "IDEMPOTENCY_KEY_REUSED")
			return
		}
		d = previous
		meta["replayed"] = true
	} else {
		match := r.Header.Get("If-Match")
		if match == "" {
			fail(428, "PRECONDITION_REQUIRED")
			return
		}
		if match != projectTag(d) {
			fail(412, "VERSION_MISMATCH")
			return
		}
		if err := p.project.UpdateProject(d.Version, name, d.Description, d.Archived); err != nil {
			fail(projectError(err))
			return
		}
		d = p.project.Details()
		p.receipts[k] = d
	}
	w.Header().Set("ETag", projectTag(d))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": p.view(d), "meta": meta})
}

// Empty-project defaults match legacy project creation. No ticket, repository
// or directory mutations are supported by this preview.
func (p *ProjectPreview) view(d board.Details) map[string]any {
	return map[string]any{
		"id": d.ID, "etag": projectTag(d), "name": d.Name, "key": d.Key, "description": d.Description,
		"default_ticket_type": d.DefaultKind, "workspace_id": p.workspace, "archived": d.Archived,
		"row_version": d.Version, "created_at": p.created, "directory_grant_id": nil,
		"repository": nil, "repository_configuration_revision": 0,
		"background":   map[string]any{"kind": "solid", "asset_id": nil, "color": "#f5f2eb", "shade_percent": 0, "photographer": nil, "source_url": nil},
		"counts":       map[string]int{"todo": 0, "in_progress": 0, "done": 0},
		"work_summary": map[string]any{"effective_leaves": 0, "done_leaves": 0, "blocked_leaves": 0, "last_report_at": nil},
	}
}

func projectError(err error) (int, string) {
	switch {
	case errors.Is(err, board.ErrInvalid):
		return 422, "VALIDATION_FAILED"
	case errors.Is(err, board.ErrArchived):
		return 409, "ARCHIVED"
	case errors.Is(err, board.ErrActiveExecution):
		return 409, "ACTIVE_EXECUTION"
	case errors.Is(err, board.ErrVersion):
		return 412, "VERSION_MISMATCH"
	case errors.Is(err, board.ErrNotFound):
		return 404, "NOT_FOUND"
	default:
		return 503, "SERVICE_UNAVAILABLE"
	}
}
