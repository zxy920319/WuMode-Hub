package main

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"net/http"
	"net/url"
	"strings"
)

// Allow exactly the two identifiers the owner review reader needs.
func reviewQuery(r *http.Request) bool {
	if r.Method != http.MethodGet || r.URL.Path != boardPath+"/workspace/reviews" {
		return false
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != 2 {
		return false
	}
	for _, k := range []string{"project", "ticket"} {
		id, e := uuid.Parse(q.Get(k))
		if len(q[k]) != 1 || len(q.Get(k)) != 36 || e != nil || id == uuid.Nil {
			return false
		}
	}
	return true
}

func (s *ownerServer) reviews(w http.ResponseWriter, r *http.Request) {
	p, err := uuid.Parse(r.URL.Query().Get("project"))
	id, e := uuid.Parse(r.URL.Query().Get("ticket"))
	if err != nil || e != nil {
		w.WriteHeader(400)
		return
	}
	s.readReviews(w, r, s.store.Pool, p, id)
}
func (s *ownerServer) readReviews(w http.ResponseWriter, r *http.Request, pool db.DBTX, p, id uuid.UUID) {
	var raw []byte
	err := pool.QueryRow(r.Context(), `SELECT (SELECT coalesce(json_agg(json_build_object('kind',kind,'note',note,'at',recorded_at,'version',ticket_version,'id',request_id) ORDER BY seq),'[]') FROM result_reviews WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3)
 FROM ticket_work WHERE workspace_id=$1 AND project_id=$2 AND id=$3`, s.store.Workspace, p, id).Scan(&raw)
	if err == pgx.ErrNoRows {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Write(raw)
}
func reviewResult(ctx context.Context, tx pgx.Tx, ws, owner uuid.UUID, c panelCommand) error {
	req, e := uuid.Parse(c.Key)
	if e != nil || req == uuid.Nil || c.ID == uuid.Nil || strings.TrimSpace(c.Note) == "" || len([]rune(c.Note)) > 200 || (c.Kind != "defect" && c.Kind != "verified" && c.Kind != "addition") {
		return db.ErrInvalidCommand
	}
	var version int64
	if err := tx.QueryRow(ctx, `SELECT t.row_version FROM ticket_work t JOIN projects p ON t.workspace_id=p.workspace_id AND t.project_id=p.id WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND t.state='done' AND NOT p.archived FOR UPDATE OF t,p`, ws, c.Project, c.ID).Scan(&version); err != nil {
		return err
	}
	var seq int64
	var replay, open bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(seq),0),coalesce(bool_or(request_id=$4 AND actor_id=$5 AND kind=$6 AND note=$7 AND seq=$8::bigint+1),false),
 EXISTS(SELECT FROM outstanding_defects WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3)
 FROM result_reviews WHERE workspace_id=$1 AND project_id=$2 AND ticket_id=$3`, ws, c.Project, c.ID, req, owner, c.Kind, c.Note, c.Version).Scan(&seq, &replay, &open); err != nil {
		return err
	}
	if replay {
		return nil
	}
	if seq != c.Version || c.Kind == "verified" && !open {
		return pgx.ErrNoRows
	}
	if c.Kind == "addition" {
		if _, err := tx.Exec(ctx, `INSERT INTO ticket_work(workspace_id,project_id,id) VALUES($1,$2,$3)`, ws, c.Project, req); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO owner_captures(workspace_id,project_id,id,owner_id,title,task_type) SELECT $1,$2,$3,$4,$5,default_ticket_type FROM projects WHERE workspace_id=$1 AND id=$2`, ws, c.Project, req, owner, c.Note); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO result_reviews(workspace_id,project_id,ticket_id,seq,request_id,actor_id,ticket_version,kind,note) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, ws, c.Project, c.ID, seq+1, req, owner, version, c.Kind, c.Note)
	return err
}
