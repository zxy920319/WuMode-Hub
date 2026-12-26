package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	a "github.com/zxy920319/WuMode-Hub/internal/core/automation"
)

type DefinitionRequest struct {
	SampleLabel  string    `json:"sample_label,omitempty"`
	SampleCreate bool      `json:"sample_create,omitempty"`
	Kind         string    `json:"kind"`
	ID           uuid.UUID `json:"id"`
	Key          uuid.UUID `json:"request_id"`
	Version      int64     `json:"version"`
	Revision     uuid.UUID `json:"revision_id"`
	Preview      string    `json:"preview"`
	Draft        *a.Recipe `json:"draft,omitempty"`
}

type DefinitionView struct {
	Impacts    []uuid.UUID             `json:"impacts,omitempty"`
	Version    int64                   `json:"version"`
	Active     *uuid.UUID              `json:"active,omitempty"`
	Revision   uuid.UUID               `json:"revision_id"`
	Preview    string                  `json:"preview,omitempty"`
	Snapshot   *a.Snapshot             `json:"snapshot,omitempty"`
	Draft      *a.Recipe               `json:"draft,omitempty"`
	Parameters map[string]a.Parameters `json:"parameters,omitempty"`
}

type InvalidDefinition string

func (e InvalidDefinition) Error() string { return string(e) }

func (q *Queries) freeze(ctx context.Context, w uuid.UUID, recipe a.Recipe) (a.Snapshot, error) {
	if recipe.Planning() {
		recipe.Exclusive = "breakdown"
	}
	snap := a.Snapshot{Recipe: recipe, Sources: map[string]a.Source{}}
	total := 0
	for _, s := range recipe.Steps {
		if s.Kind != "analyze" && s.Kind != "plan" && s.Kind != "summary" {
			continue
		}
		var source a.Source
		if s.Combo == uuid.Nil {
			var prompt a.Prompt
			err := q.db.QueryRow(ctx, "SELECT id,version,body FROM waza_prompts WHERE workspace_id=$1 AND id=$2", w, s.Prompt).Scan(&prompt.ID, &prompt.Version, &prompt.Body)
			if err != nil {
				return snap, err
			}
			source.Prompts = []a.Prompt{prompt}
		} else {
			rows, err := q.db.Query(ctx, `SELECT c.version,p.id,p.version,p.body FROM waza_combos c
 JOIN waza_steps s ON (s.workspace_id,s.combo_id)=(c.workspace_id,c.id)
 JOIN waza_prompts p ON (p.workspace_id,p.id)=(s.workspace_id,s.prompt_id)
 WHERE c.workspace_id=$1 AND c.id=$2 ORDER BY s.position LIMIT 65`, w, s.Combo)
			if err != nil {
				return snap, err
			}
			source.Prompts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (a.Prompt, error) {
				var p a.Prompt
				err := row.Scan(&source.ComboVersion, &p.ID, &p.Version, &p.Body)
				return p, err
			})
			if err != nil {
				return snap, err
			}
		}
		if len(source.Prompts) == 0 || len(source.Prompts) > 64 {
			return snap, InvalidDefinition("invalid combo at " + s.ID)
		}
		for _, p := range source.Prompts {
			total += len(p.Body)
		}
		if total > 512<<10 {
			return snap, InvalidDefinition("prompt budget exceeded")
		}
		snap.Sources[s.ID] = source
	}
	return snap, nil
}

func (q *Queries) AutomationLabel(ctx context.Context, w, p uuid.UUID, label string) error {
	var exists bool
	err := q.db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM projects p LEFT JOIN board_properties b ON (b.workspace_id,b.project_id)=(p.workspace_id,p.id)
 WHERE p.workspace_id=$1 AND p.id=$2 AND NOT p.archived AND ($3::text='' OR b.data->'Labels' @> jsonb_build_array(jsonb_build_object('Name',$3::text))))`, w, p, label).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return InvalidDefinition(fmt.Sprintf("project %s unavailable or missing label %q", p, label))
	}
	return nil
}

// Definition is restricted to the workspace owner. Only a named revision
// can be selected. Publishing alone doesn't grant access or change the active ID.
func (q *Queries) Definition(ctx context.Context, w, actor uuid.UUID, in DefinitionRequest) (DefinitionView, error) {
	var out DefinitionView
	var allowed bool
	err := q.db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM actors WHERE workspace_id=$1 AND id=$2 AND role='owner' AND NOT disabled)", w, actor).Scan(&allowed)
	if err != nil {
		return out, err
	}
	if !allowed || in.ID == uuid.Nil {
		return out, ErrInvalidCommand
	}
	return q.definition(ctx, w, actor, in)
}
func (q *Queries) definition(ctx context.Context, w, actor uuid.UUID, in DefinitionRequest) (DefinitionView, error) {
	var out DefinitionView
	var err error
	if in.Kind == "impact" {
		return q.automationImpact(ctx, w, uuid.Nil, in.ID)
	}
	if in.Kind == "draft" {
		if in.Draft == nil || in.Version < 0 {
			return out, ErrInvalidCommand
		}
		if err = in.Draft.Validate(); err != nil {
			return out, InvalidDefinition(err.Error())
		}
		if in.Version == 0 {
			err = q.db.QueryRow(ctx, "INSERT INTO automation_definitions(workspace_id,id,version,draft) VALUES($1,$2,1,$3) ON CONFLICT DO NOTHING RETURNING version", w, in.ID, in.Draft).Scan(&out.Version)
		} else {
			err = q.db.QueryRow(ctx, "UPDATE automation_definitions SET draft=$4,version=version+1 WHERE workspace_id=$1 AND id=$2 AND version=$3 RETURNING version", w, in.ID, in.Version, in.Draft).Scan(&out.Version)
		}
		return out, err
	}
	var draft a.Recipe
	err = q.db.QueryRow(ctx, "SELECT version,active,draft FROM automation_definitions WHERE workspace_id=$1 AND id=$2", w, in.ID).Scan(&out.Version, &out.Active, &draft)
	if err != nil {
		return out, err
	}
	if in.Kind == "get" && in.Revision == uuid.Nil {
		out.Draft = &draft
		return out, nil
	}
	if in.Kind == "disable" {
		err = q.db.QueryRow(ctx, "UPDATE automation_definitions SET active=NULL,version=version+1 WHERE workspace_id=$1 AND id=$2 AND version=$3 RETURNING version", w, in.ID, in.Version).Scan(&out.Version)
		out.Active = nil
		return out, err
	}
	var snapshot a.Snapshot
	out.Revision = in.Revision
	if in.Revision != uuid.Nil {
		err = q.db.QueryRow(ctx, "SELECT snapshot FROM automation_revisions WHERE workspace_id=$1 AND definition_id=$2 AND id=$3", w, in.ID, in.Revision).Scan(&snapshot)
	} else {
		snapshot, err = q.freeze(ctx, w, draft)
	}
	if err != nil {
		return out, err
	}
	out.Snapshot = &snapshot
	if in.Kind == "get" {
		return out, nil
	}
	out.Parameters = map[string]a.Parameters{}
	for key, mapping := range snapshot.Projects {
		p := uuid.MustParse(key)
		param, err := snapshot.Resolve(p, "")
		if err != nil {
			return out, InvalidDefinition(err.Error())
		}
		event := mapping.Label
		if event == "" {
			event = snapshot.DefaultLabel
		}
		if mapping.OnLabel == "" {
			event = ""
		} else if event == "" {
			for _, step := range snapshot.Steps {
				if step.Kind == "label" {
					return out, InvalidDefinition("missing event label mapping")
				}
			}
		}
		for _, label := range append([]string{param.Label, mapping.OnLabel, event}, mapping.Choices...) {
			if err = q.AutomationLabel(ctx, w, p, label); err != nil {
				return out, err
			}
		}
		out.Parameters[key] = param
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	out.Preview = fmt.Sprintf("%x", sha256.Sum256(raw))
	if in.Kind == "simulate" {
		return out, nil
	}
	if in.Preview != out.Preview || out.Version != in.Version {
		return out, pgx.ErrNoRows
	}
	// Keep command receipts free of prompt bodies.
	out.Snapshot = nil
	switch in.Kind {
	case "publish":
		if in.Revision != uuid.Nil {
			return out, ErrInvalidCommand
		}
		out.Revision = uuid.New()
		_, err = q.db.Exec(ctx, "INSERT INTO automation_revisions(workspace_id,definition_id,id,snapshot,published_by) VALUES($1,$2,$3,$4,$5)", w, in.ID, out.Revision, snapshot, actor)
		if err != nil {
			return out, err
		}
	case "select":
		if in.Revision == uuid.Nil {
			return out, ErrInvalidCommand
		}
		out.Active = &in.Revision
	default:
		return out, ErrInvalidCommand
	}
	err = q.db.QueryRow(ctx, "UPDATE automation_definitions SET active=$4,version=version+1 WHERE workspace_id=$1 AND id=$2 AND version=$3 RETURNING version", w, in.ID, in.Version, out.Active).Scan(&out.Version)
	return out, err
}

func DefinitionStatus(err error) int {
	var invalid InvalidDefinition
	switch {
	case err == nil:
		return 200
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, ErrKeyReused):
		return 409
	case errors.As(err, &invalid):
		return 422
	case errors.Is(err, ErrInvalidCommand):
		return 400
	default:
		return 503
	}
}

func (q *Queries) automationImpact(ctx context.Context, w, project, source uuid.UUID) (DefinitionView, error) {
	var out DefinitionView
	// Include indirect references through legacy combo membership, even
	// before the first publication. Old snapshots remain unchanged.
	err := q.db.QueryRow(ctx, `SELECT coalesce(array_agg(d.id ORDER BY d.id),'{}')
 FROM automation_definitions d WHERE workspace_id=$1 AND
 ($3::uuid='00000000-0000-0000-0000-000000000000' OR
 (d.draft->'projects' ? $3::uuid::text AND (d.draft->'projects')-($3::uuid::text)='{}'::jsonb AND NOT EXISTS(
 SELECT FROM automation_revisions v WHERE v.workspace_id=$1 AND v.definition_id=d.id AND (v.snapshot->'projects')-($3::uuid::text)<>'{}'::jsonb)))
 AND EXISTS (
 SELECT FROM jsonb_array_elements(d.draft->'steps') s
 WHERE s->>'waza'=$2::uuid::text OR s->>'combo'=$2::uuid::text OR EXISTS (
 SELECT FROM waza_steps x WHERE x.workspace_id=$1 AND x.combo_id::text=s->>'combo' AND x.prompt_id=$2))`, w, source, project).Scan(&out.Impacts)
	return out, err
}
