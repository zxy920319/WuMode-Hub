package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"io"
	"log/slog"
	"net/http"
	"time"
)

type recentPR func(context.Context, repository.Remote, time.Time, func(githubapp.PRSource) error) error

// Inbox deliveries are durable independently of the incremental scan cursor.
func (s *ownerServer) syncProject(ctx context.Context, id uuid.UUID) error {
	return s.syncWith(ctx, id, s.github.ReadPull, s.github.Recent)
}
func (s *ownerServer) syncWith(ctx context.Context, id uuid.UUID, read readPR, recent recentPR) error {
	var active bool
	if err := s.store.Pool.QueryRow(ctx, "SELECT NOT archived FROM projects WHERE workspace_id=$1 AND id=$2", s.store.Workspace, id).Scan(&active); err != nil {
		return err
	}
	if !active {
		return pgx.ErrNoRows
	}
	inbox, cancel := context.WithTimeout(ctx, time.Minute)
	err := s.drainInbox(inbox, id, read)
	cancel()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.Join(err, s.scanChanges(ctx, panelCommand{Project: id, ID: uuid.New()}, read, recent))
}
func (s *ownerServer) drainInbox(ctx context.Context, id uuid.UUID, read readPR) error {
	pool, ws := s.store.Pool, s.store.Workspace
	type item struct {
		ID   uuid.UUID
		Repo int64
		Name string
		PR   int64
	}
	entries, err := db.QueryRows(ctx, pool, pgx.RowToStructByPos[item], `SELECT i.delivery_id,i.github_id,i.full_name,i.pr FROM delivery_inbox i
 JOIN (SELECT github_id FROM active_repository_bindings WHERE workspace_id=$1 AND project_id=$2 ORDER BY revision DESC LIMIT 1)b ON b.github_id=i.github_id
 WHERE i.workspace_id=$1 AND i.completed_at IS NULL
 AND coalesce(i.next_attempt_at,i.received_at)<=statement_timestamp()
 ORDER BY coalesce(i.next_attempt_at,i.received_at),i.delivery_id LIMIT 20`, ws, id)
	if err != nil {
		return err
	}
	var failed error
	for _, i := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		src := githubapp.PRSource{Remote: repository.Remote{ID: i.Repo, FullName: i.Name}, Number: i.PR}
		if err = s.ingest(ctx, i.ID, src, read); err != nil {
			failed = err
		}
	}
	return failed
}
func (s *ownerServer) followMerges(ctx context.Context, id uuid.UUID) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		task, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err := s.syncProject(task, id)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("GitHub sync incomplete; check pending events and last successful scan")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *ownerServer) githubEvent(w http.ResponseWriter, r *http.Request) {
	if len(s.hookKey) < 32 || r.Method != "POST" || !single(r, "X-GitHub-Event", "pull_request") || len(r.Header.Values("X-Hub-Signature-256")) != 1 {
		w.WriteHeader(403)
		return
	}
	delivery, e := uuid.Parse(r.Header.Get("X-GitHub-Delivery"))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil || e != nil || delivery == uuid.Nil {
		w.WriteHeader(400)
		return
	}
	src, err := githubapp.SignedPull(s.hookKey, body, r.Header.Get("X-Hub-Signature-256"))
	if err != nil {
		w.WriteHeader(403)
		return
	}
	if err = s.ingest(r.Context(), delivery, src, s.github.ReadPull); err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(204)
}

type readPR func(context.Context, githubapp.PRSource) (githubapp.Pull, error)

func (s *ownerServer) ingest(ctx context.Context, delivery uuid.UUID, src githubapp.PRSource, read readPR) error {
	pool, ws := s.store.Pool, s.store.Workspace
	var done bool
	err := pool.QueryRow(ctx, `INSERT INTO delivery_inbox AS i(workspace_id,delivery_id,github_id,pr,full_name,outcome)
 VALUES($1,$2,$3,$4,$5,'received') ON CONFLICT(workspace_id,delivery_id) DO UPDATE SET delivery_id=excluded.delivery_id
 WHERE (i.github_id,i.pr)=(excluded.github_id,excluded.pr) RETURNING completed_at IS NOT NULL`, ws, delivery, src.Remote.ID, src.Number, src.Remote.FullName).Scan(&done)
	if err != nil || done {
		return err
	}
	var project uuid.UUID
	err = pool.QueryRow(ctx, `SELECT project_id FROM (SELECT DISTINCT ON (b.project_id) b.project_id,b.github_id
 FROM active_repository_bindings b JOIN projects p ON p.workspace_id=b.workspace_id AND p.id=b.project_id
 WHERE b.workspace_id=$1 AND NOT p.archived ORDER BY b.project_id,b.revision DESC) latest
 WHERE github_id=$2 AND (SELECT count(*) FROM (SELECT DISTINCT ON (project_id) github_id FROM active_repository_bindings WHERE workspace_id=$1 ORDER BY project_id,revision DESC) b WHERE b.github_id=$2)=1`, ws, src.Remote.ID).Scan(&project)
	if errors.Is(err, pgx.ErrNoRows) {
		_, err = pool.Exec(ctx, "UPDATE delivery_inbox SET outcome='unmapped',next_attempt_at=clock_timestamp()+interval '5 minutes' WHERE workspace_id=$1 AND delivery_id=$2 AND completed_at IS NULL", ws, delivery)
		return err
	}
	if err != nil {
		return err
	}
	cmd := panelCommand{Action: "import", Body: src.URL(), Project: project, ID: delivery}
	err = s.importChange(ctx, uuid.Nil, cmd, func(ctx context.Context, chosen githubapp.PRSource) (githubapp.Pull, error) {
		if chosen.Remote.ID != src.Remote.ID {
			return githubapp.Pull{}, githubapp.ErrInvalid
		}
		attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return read(attempt, chosen)
	})
	if err != nil {
		_, scheduleErr := pool.Exec(ctx, "UPDATE delivery_inbox SET outcome='retry',next_attempt_at=clock_timestamp()+interval '5 minutes' WHERE workspace_id=$1 AND delivery_id=$2 AND completed_at IS NULL", ws, delivery)
		return errors.Join(err, scheduleErr)
	}
	_, err = pool.Exec(ctx, "UPDATE delivery_inbox SET project_id=$3,outcome='processed',next_attempt_at=NULL,completed_at=clock_timestamp() WHERE workspace_id=$1 AND delivery_id=$2 AND completed_at IS NULL", ws, delivery, project)
	return err
}

func (s *ownerServer) reconcile(ctx context.Context, c panelCommand) error {
	return s.scanChanges(ctx, c, s.github.ReadPull, s.github.Recent)
}
func (s *ownerServer) scanChanges(ctx context.Context, c panelCommand, read readPR, recent recentPR) error {
	return s.scanChangesIn(ctx, s.store.Pool, c, read, recent)
}
func (s *ownerServer) scanChangesIn(ctx context.Context, pool businessStore, c panelCommand, read readPR, recent recentPR) error {
	ws := s.store.Workspace
	var rev int64
	var remote repository.Remote
	if err := pool.QueryRow(ctx, activeBinding, ws, c.Project).Scan(&rev, &remote.ID, &remote.FullName); err != nil {
		return err
	}
	if s.github != nil && s.github.Selected(remote.ID) {
		current, e := s.github.Lookup(ctx, remote.ID)
		if e != nil {
			return e
		}
		remote.FullName = current.FullName
	}
	start := time.Now().UTC()
	var since time.Time
	// A new connection does not authorize an unbounded history import.
	if err := pool.QueryRow(ctx, `SELECT coalesce((SELECT cursor_at FROM delivery_sync WHERE workspace_id=$1 AND project_id=$2 AND revision=$3),recorded_at)
 FROM active_repository_bindings WHERE workspace_id=$1 AND project_id=$2 AND revision=$3`, ws, c.Project, rev).Scan(&since); err != nil {
		return err
	}
	var gap error
	err := recent(ctx, remote, since.Add(-10*time.Minute), func(src githubapp.PRSource) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
		pull, importErr := read(attempt, src)
		cancel()
		if importErr == nil {
			// Overlap and recovery can revisit the same provider revision.
			// Preserve webhook delivery IDs separately from scan observations.
			key := uuid.NewSHA1(c.Project, []byte(fmt.Sprintf("scan/%d/%d/%s/%s/%s", rev, remote.ID, src.URL(), pull.Updated.UTC().Format(time.RFC3339Nano), pull.SHA)))
			importErr = s.importChangeIn(ctx, pool, uuid.Nil, panelCommand{Action: "import", Project: c.Project, ID: key, Body: src.URL()}, func(_ context.Context, chosen githubapp.PRSource) (githubapp.Pull, error) {
				if chosen.Remote.ID != src.Remote.ID {
					return githubapp.Pull{}, githubapp.ErrInvalid
				}
				return pull, pull.Validate(chosen)
			})
		}
		if importErr != nil {
			gap = importErr
		}
		return ctx.Err()
	})
	if err != nil || gap != nil {
		return errors.Join(err, gap)
	}
	_, err = pool.Exec(ctx, `INSERT INTO delivery_sync AS s(workspace_id,project_id,revision,cursor_at) VALUES($1,$2,$3,$4)
 ON CONFLICT(workspace_id,project_id,revision) DO UPDATE SET cursor_at=greatest(s.cursor_at,excluded.cursor_at),success_at=clock_timestamp()`, ws, c.Project, rev, start)
	return err
}
