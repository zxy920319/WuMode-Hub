package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"strings"
	"time"
)

type changeData struct {
	Title, Body, Base, Head string
	Sections                map[string]string `json:"Sections,omitempty"`
}
type changeRow struct {
	ID               uuid.UUID
	Repo, Number     int64
	URL, Status, SHA string
	Merged           *time.Time
	Data             changeData
	Notes            []changeNote
	Facts            []factRevision
}
type changeNote struct {
	Actor uuid.UUID
	At    time.Time
	Body  string
}

func (s *ownerServer) readChanges(w http.ResponseWriter, r *http.Request) {
	path, markdown := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, boardPath+"/workspace/changes/"), "/CHANGELOG.md")
	project, err := uuid.Parse(path)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	if !markdown && r.URL.RawQuery != "" {
		s.readTimeline(w, r, project)
		return
	}
	list, err := s.changes(r.Context(), project, 0)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	if markdown {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=CHANGELOG.md")
		fmt.Fprint(w, renderChanges(list))
		return
	}
	if list == nil {
		list = []changeRow{}
	}
	json.NewEncoder(w).Encode(list)
}

const activeBinding = "SELECT revision,github_id,full_name FROM active_repository_bindings WHERE workspace_id=$1 AND project_id=$2 ORDER BY revision DESC LIMIT 1"

func (s *ownerServer) writeChange(ctx context.Context, owner uuid.UUID, c panelCommand) error {
	return s.importChange(ctx, owner, c, s.github.ReadPull)
}
func (s *ownerServer) importChange(ctx context.Context, owner uuid.UUID, c panelCommand, read func(context.Context, githubapp.PRSource) (githubapp.Pull, error)) error {
	return s.importChangeIn(ctx, s.store.Pool, owner, c, read)
}
func (s *ownerServer) importChangeIn(ctx context.Context, pool businessStore, owner uuid.UUID, c panelCommand, read func(context.Context, githubapp.PRSource) (githubapp.Pull, error)) error {
	ws := s.store.Workspace
	if c.ID == uuid.Nil {
		return db.ErrInvalidCommand
	}
	var revision, repo int64
	var name string
	err := pool.QueryRow(ctx, activeBinding, ws, c.Project).Scan(&revision, &repo, &name)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var info githubapp.RepoInfo
	var src githubapp.PRSource
	var pr githubapp.Pull
	switch c.Action {
	case "bind":
		info, err = s.lookupRepository(ctx, c.Name)
		if err != nil {
			return err
		}
	case "import":
		src, err = githubapp.ParsePR(c.Body, repo)
		if err != nil {
			return db.ErrInvalidCommand
		}
		pr, err = read(ctx, src)
		if err == nil {
			err = pr.Validate(src)
		}
		if owner == uuid.Nil && err != nil {
			return err
		}
		if err != nil && (!strings.EqualFold(name, src.Remote.FullName) || errors.Is(err, githubapp.ErrInvalid)) {
			return db.ErrInvalidCommand
		}
		if err != nil {
			pr = githubapp.Pull{}
		}
	case "annotate":
		if strings.TrimSpace(c.Note) == "" || len(c.Note) > 20000 {
			return db.ErrInvalidCommand
		}
	default:
		return db.ErrInvalidCommand
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var active bool
		if err := tx.QueryRow(ctx, "SELECT NOT archived FROM projects WHERE workspace_id=$1 AND id=$2 FOR UPDATE", ws, c.Project).Scan(&active); err != nil {
			return err
		}
		if !active {
			return pgx.ErrNoRows
		}
		var current int64
		if err := tx.QueryRow(ctx, "SELECT coalesce(max(revision),0) FROM active_repository_bindings WHERE workspace_id=$1 AND project_id=$2", ws, c.Project).Scan(&current); err != nil {
			return err
		}
		if current != revision {
			return pgx.ErrNoRows
		}
		if c.Action == "bind" {
			if repo == info.ID {
				return nil
			}
			if current != 0 {
				return pgx.ErrNoRows
			}
			var cfg repoSetting
			if err := tx.QueryRow(ctx, `SELECT canonical_url,integration_branch,version,COALESCE((SELECT aliases FROM project_repository_settings m WHERE (m.workspace_id,m.project_id,m.version)=(e.workspace_id,e.project_id,e.version)),''),COALESCE((SELECT strategy FROM project_repository_settings m WHERE (m.workspace_id,m.project_id,m.version)=(e.workspace_id,e.project_id,e.version)),(SELECT merge_method FROM repository_bindings b WHERE (b.workspace_id,b.project_id,b.revision)=(e.workspace_id,e.project_id,e.binding_revision)),'merge') FROM effective_repositories e WHERE workspace_id=$1 AND project_id=$2`, ws, c.Project).Scan(&cfg.URL, &cfg.Branch, &cfg.Version, &cfg.Aliases, &cfg.Strategy); err != nil {
				return err
			}
			if cfg.URL == "" {
				cfg.URL = "https://github.com/" + info.FullName + ".git"
				if cfg.Version == 0 {
					cfg.Branch = info.Branch
				}
			} else {
				remote := strings.TrimSuffix(strings.TrimSuffix(cfg.URL, "/"), ".git")
				ok := false
				for _, prefix := range []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/", "git://github.com/"} {
					if strings.EqualFold(remote, prefix+info.FullName) {
						ok = true
					}
				}
				if !ok {
					return db.ErrInvalidCommand
				}
			}
			var next int64
			if err := tx.QueryRow(ctx, `INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method)
 SELECT $1,$2,$3,coalesce(max(revision),0)+1,$4,$5,$6,$7 FROM repository_bindings WHERE workspace_id=$1 AND project_id=$2 RETURNING revision`, ws, c.Project, c.ID, info.ID, info.FullName, cfg.Branch, cfg.Strategy).Scan(&next); err != nil {
				return err
			}
			return appendSetting(ctx, tx, ws, c.Project, owner, cfg.Version, cfg.URL, cfg.Branch, &next, cfg)
		}
		var prior string
		err := tx.QueryRow(ctx, "SELECT body->>'Input' FROM delivery_history WHERE workspace_id=$1 AND project_id=$2 AND request_id=$3", ws, c.Project, c.ID).Scan(&prior)
		input := c.Action + "|" + c.Body + "|" + c.Note
		if err == nil {
			if prior == input {
				return nil
			}
			return pgx.ErrNoRows
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		source := "owner"
		var id uuid.UUID
		if c.Action == "annotate" {
			id, err = uuid.Parse(c.Body)
			if err != nil {
				return db.ErrInvalidCommand
			}
			if err = tx.QueryRow(ctx, "SELECT id FROM project_deliveries WHERE workspace_id=$1 AND project_id=$2 AND id=$3 AND status='merged'", ws, c.Project, id).Scan(&id); err != nil {
				return err
			}
		} else {
			source = "github"
			status := pr.State
			var sha, updated any
			if status == "" {
				status = "pending"
			} else {
				updated = pr.Updated
			}
			if pr.Merged {
				status = "merged"
				sha = pr.SHA
			}
			data := changeData{Title: pr.Title, Body: pr.Body, Base: pr.Base.Ref, Head: pr.Head.Ref}
			err = tx.QueryRow(ctx, `INSERT INTO project_deliveries AS d(workspace_id,project_id,id,github_id,pr,binding_revision,source_url,status,merged_at,sha,provider_updated,data)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
 ON CONFLICT(workspace_id,project_id,github_id,pr) DO UPDATE SET
 source_url=excluded.source_url,status=excluded.status,merged_at=excluded.merged_at,sha=excluded.sha,provider_updated=excluded.provider_updated,data=excluded.data,observed_at=clock_timestamp()
 WHERE (d.provider_updated IS NULL OR excluded.provider_updated>=d.provider_updated)
 AND (d.status<>'merged' OR (excluded.status='merged' AND excluded.sha=d.sha AND excluded.merged_at=d.merged_at)) RETURNING id`,
				ws, c.Project, uuid.New(), repo, src.Number, revision, src.URL(), status, pr.MergedAt, sha, updated, data).Scan(&id)
			if err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO delivery_history(workspace_id,project_id,id,request_id,actor,source,body)
 SELECT workspace_id,project_id,id,$4,$5,$6,jsonb_build_object('Input',$7::text,'Note',$8::text,'Snapshot',to_jsonb(d))
 FROM project_deliveries d WHERE workspace_id=$1 AND project_id=$2 AND id=$3`, ws, c.Project, id, c.ID, owner, source, input, c.Note)
		return err
	})
}

func (s *ownerServer) changes(ctx context.Context, project uuid.UUID, limit int) ([]changeRow, error) {
	return s.changeRows(ctx, project, limit, 0, false)
}
func (s *ownerServer) changeRows(ctx context.Context, project uuid.UUID, limit, offset int, verified bool) ([]changeRow, error) {
	return s.changeBatch(ctx, project, limit, offset, verified, uuid.Nil)
}
func (s *ownerServer) changeBatch(ctx context.Context, project uuid.UUID, limit, offset int, verified bool, id uuid.UUID) ([]changeRow, error) {
	rows, err := s.store.Pool.Query(ctx, `SELECT d.id,d.github_id,d.pr,d.source_url,d.status,coalesce(d.sha,''),d.merged_at,d.data,
 coalesce((SELECT json_agg(json_build_object('Body',h.body->>'Note','Actor',h.actor,'At',h.recorded_at) ORDER BY h.recorded_at,h.request_id)
 FROM delivery_history h WHERE (h.workspace_id,h.project_id,h.id)=(d.workspace_id,d.project_id,d.id) AND source='owner'),'[]'),
 coalesce((SELECT json_agg(json_build_object('ID',h.request_id,'Actor',h.actor,'At',h.recorded_at,'Fact',body->'Fact') ORDER BY h.recorded_at,h.request_id)
 FROM delivery_history h WHERE (h.workspace_id,h.project_id,h.id)=(d.workspace_id,d.project_id,d.id) AND source='fact'),'[]')
 FROM project_deliveries d WHERE workspace_id=$1 AND project_id=$2
 AND ($6::uuid='00000000-0000-0000-0000-000000000000' OR d.id=$6)
 AND (NOT $5::boolean OR (d.status='merged' AND d.provider_updated IS NOT NULL AND EXISTS(
 SELECT FROM repository_bindings b WHERE b.workspace_id=d.workspace_id AND b.project_id=d.project_id AND b.revision=d.binding_revision
 AND b.github_id=d.github_id AND b.canonical_branch=d.data->>'Base')
 AND (SELECT count(DISTINCT b.project_id) FROM active_repository_bindings b WHERE b.workspace_id=d.workspace_id AND b.github_id=d.github_id)=1
 AND EXISTS(SELECT FROM active_repository_bindings b WHERE b.workspace_id=d.workspace_id AND b.project_id=d.project_id AND b.github_id=d.github_id)))
 ORDER BY merged_at DESC NULLS LAST,d.id LIMIT NULLIF($3::int,0) OFFSET $4`, s.store.Workspace, project, limit, offset, verified, id)

	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[changeRow])
	for i := range list {
		list[i].Data.Sections = prSections(list[i].Data.Body)
	}
	return list, err
}
