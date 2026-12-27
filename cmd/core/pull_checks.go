package main

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// Only tests supply a publisher. Do not bind a shared Actions identity here.
type ticketPublisher interface {
	Publish(context.Context, repository.Remote, string, string) error
}
type ticketMapping map[int64][]string

func (b pullBinding) evaluate(ctx context.Context, tx pgx.Tx, group []githubapp.Pull) (ticketMapping, string, error) {
	mapping := ticketMapping{}
	decision := "success"
	var first []string
	for i, pr := range group {
		tickets := []string{}
		if !pr.TicketCandidate(githubapp.PRSource{Remote: b.Remote, Number: pr.Number}, b.Target) {
			decision = "failure"
		}
		rows, err := tx.Query(ctx, `SELECT l.ticket_id, l.reason<>'', NOT a.disabled AND (a.role='owner' OR EXISTS(
 SELECT FROM business_access ba JOIN consent_projects c USING(workspace_id,device)
 JOIN execution_devices d ON (d.workspace_id,d.id)=(c.workspace_id,c.device)
 JOIN agent_grants g ON (g.workspace_id,g.id,g.project_id)=(c.workspace_id,c.grant_id,c.project_id)
 WHERE ba.workspace_id=l.workspace_id AND ba.actor=l.actor_id AND c.project_id=l.project_id AND ba.revoked_at IS NULL
 AND d.revoked_at IS NULL AND g.revoked_at IS NULL AND g.codex_device AND g.expires_at>clock_timestamp() AND 'plan:write'=ANY(g.scopes)))
 FROM pull_ticket_links l JOIN actors a ON (a.workspace_id,a.id)=(l.workspace_id,l.actor_id)
 WHERE l.workspace_id=$1 AND l.project_id=$2 AND l.binding_revision=$3 AND l.policy_revision=$4 AND l.target=$5
 AND l.pull_id=$6 AND l.pr=$7 AND l.head=$8 AND l.github_id=$9 ORDER BY l.ticket_id`,
			b.WS, b.Project, b.Revision, b.Policy, b.Target, pr.ID, pr.Number, pr.Head.SHA, b.Remote.ID)
		if err != nil {
			return nil, "", err
		}
		type link struct {
			ticket            uuid.UUID
			backfill, allowed bool
		}
		links, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (link, error) {
			var l link
			err := row.Scan(&l.ticket, &l.backfill, &l.allowed)
			return l, err
		})
		if err != nil {
			return nil, "", err
		}
		for _, l := range links {
			tickets = append(tickets, l.ticket.String())
			err = b.eligible(ctx, tx, l.ticket, l.backfill)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return nil, "", err
			}
			if err != nil || !l.allowed {
				decision = "failure"
			}
		}
		if len(tickets) == 0 || i > 0 && !slices.Equal(first, tickets) {
			decision = "failure"
		}
		if i == 0 {
			first = tickets
		}
		mapping[pr.Number] = tickets
	}
	return mapping, decision, nil
}

func (s *ownerServer) checkPulls(ctx context.Context, pool businessStore, p uuid.UUID, writer ticketPublisher) error {
	b, err := currentPullBinding(ctx, pool, s.store.Workspace, p)
	if err != nil {
		return err
	}
	started := time.Now().UTC()
	var cursor, retry *time.Time
	err = pool.QueryRow(ctx, `SELECT cursor_at,retry_at FROM pull_ticket_scans WHERE workspace_id=$1 AND project_id=$2 AND binding_revision=$3`, b.WS, p, b.Revision).Scan(&cursor, &retry)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if retry != nil && started.Before(*retry) {
		return githubapp.ErrLimited
	}
	pulls, err := s.github.OpenPulls(ctx, b.Remote, b.Target)
	if err != nil {
		return err
	}
	groups := map[string][]githubapp.Pull{}
	changed := map[string]bool{}
	for _, pr := range pulls {
		head := pr.Head.SHA
		groups[head] = append(groups[head], pr)
		if cursor == nil || !pr.Updated.Before(cursor.Add(-time.Minute)) {
			changed[head] = true
		}
	}
	// Catch up changed heads first, then revalidate unchanged heads for local
	// revocation, policy changes and newly conflicting associations.
	for _, catchup := range []bool{true, false} {
		for head, group := range groups {
			if changed[head] != catchup {
				continue
			}
			err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, "SELECT id FROM projects WHERE workspace_id=$1 AND id=$2 FOR UPDATE", b.WS, p); err != nil {
					return err
				}
				current, err := currentPullBinding(ctx, tx, b.WS, p)
				if err != nil {
					return err
				}
				if current != b {
					return pgx.ErrNoRows
				}
				mapping, state, err := b.evaluate(ctx, tx, group)
				if err != nil {
					return err
				}
				raw, err := json.Marshal(mapping)
				if err != nil {
					return err
				}
				var published string
				err = tx.QueryRow(ctx, `INSERT INTO pull_ticket_checks AS x(workspace_id,project_id,github_id,binding_revision,policy_revision,target,head,mapping,decision)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
 ON CONFLICT(workspace_id,project_id,binding_revision,policy_revision,target,head)
 DO UPDATE SET mapping=excluded.mapping,decision=excluded.decision,checked_at=clock_timestamp()
 RETURNING coalesce(published,'')`, b.WS, p, b.Remote.ID, b.Revision, b.Policy, b.Target, head, raw, state).Scan(&published)
				if err != nil || writer == nil || !b.Required || published == state {
					return err
				}
				for _, pr := range group {
					latest, err := s.github.ReadPull(ctx, githubapp.PRSource{Remote: b.Remote, Number: pr.Number})
					if err != nil {
						return err
					}
					if latest.ID != pr.ID || latest.Base.Ref != b.Target || latest.Head.SHA != head || latest.Head.Repo.ID != pr.Head.Repo.ID || latest.Head.Repo.FullName != pr.Head.Repo.FullName || latest.State != "open" || latest.Draft != pr.Draft {
						return pgx.ErrNoRows
					}
				}
				if err = writer.Publish(ctx, b.Remote, head, state); err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `UPDATE pull_ticket_checks SET published=decision,published_at=clock_timestamp()
 WHERE workspace_id=$1 AND project_id=$2 AND binding_revision=$3 AND policy_revision=$4 AND target=$5 AND head=$6`, b.WS, p, b.Revision, b.Policy, b.Target, head)
				return err
			})
			if err != nil {
				return err
			}
		}
	}
	_, err = pool.Exec(ctx, `INSERT INTO pull_ticket_scans AS s(workspace_id,project_id,binding_revision,cursor_at) VALUES($1,$2,$3,$4)
 ON CONFLICT(workspace_id,project_id,binding_revision) DO UPDATE SET cursor_at=greatest(s.cursor_at,excluded.cursor_at),retry_at=NULL`, b.WS, p, b.Revision, started)
	return err
}

func (s *ownerServer) followPullTickets(ctx context.Context, p uuid.UUID) {
	for {
		delay := time.Minute
		if err := s.checkPulls(ctx, s.store.Pool, p, nil); err != nil {
			delay = 5 * time.Minute
			if errors.Is(err, githubapp.ErrLimited) {
				delay = time.Hour
			}
			if b, e := currentPullBinding(ctx, s.store.Pool, s.store.Workspace, p); e == nil {
				_, _ = s.store.Pool.Exec(ctx, `INSERT INTO pull_ticket_scans AS s(workspace_id,project_id,binding_revision,retry_at) VALUES($1,$2,$3,$4)
 ON CONFLICT(workspace_id,project_id,binding_revision) DO UPDATE SET retry_at=excluded.retry_at WHERE s.retry_at IS NULL OR s.retry_at<=now()`, b.WS, p, b.Revision, time.Now().Add(delay))
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
