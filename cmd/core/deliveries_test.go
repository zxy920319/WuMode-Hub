package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/internal/adapters/githubapp"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
	"github.com/zxy920319/WuMode-Hub/migrations"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestChangeExport(t *testing.T) {
	at := time.Date(2026, 7, 1, 23, 10, 0, 0, time.UTC)
	c := changeRow{ID: uuid.New(), Merged: &at, Status: "merged", Number: 72, Data: changeData{Title: "abc\r## forged", Body: "\n### [PR #77]\n<script>"}}
	got := renderChanges([]changeRow{c, {Status: "closed"}})
	if !strings.Contains(got, "## 2026-07-02") || strings.Contains(got, "\n## forged") || strings.Count(got, "\n### [PR") != 1 || !strings.Contains(got, c.ID.String()) {
		t.Fatal(got)
	}
}

func TestDeliveryPostgres(t *testing.T) {
	url := os.Getenv("WUMODE_TEST_POSTGRES")
	if url == "" {
		t.Skip("requires disposable postgres")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(url)
	must(err)
	schema := "changes_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	q := db.New(pool)
	ws, p, owner := uuid.New(), uuid.New(), uuid.New()
	must(q.CreateWorkspace(ctx, ws))
	_, err = q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: ws, ID: owner, Role: "owner"})
	must(err)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: p, ProjectKey: "TEST", Name: "Hub", DefaultTicketType: "code"})
	must(err)
	const bind = "INSERT INTO repository_bindings(workspace_id,project_id,binding_id,revision,github_id,full_name,canonical_branch,merge_method) VALUES($1,$2,$3,1,1478474222,'zxy920319/WuMode-Hub','main','merge')"
	_, err = pool.Exec(ctx, bind, ws, p, uuid.New())
	must(err)
	server := ownerServer{store: db.Owners{Pool: pool, Workspace: ws}}
	link := "https://github.com/zxy920319/WuMode-Hub/pull/72"
	cmd := panelCommand{Action: "import", Body: link, ID: uuid.New(), Project: p}
	now := time.Now().UTC().Truncate(time.Second)
	pull := githubapp.Pull{Number: 72, URL: link, State: "closed", Merged: true, MergedAt: &now, Updated: now, SHA: strings.Repeat("a", 40), Title: "Example"}
	pull.Base.Ref = "main"
	pull.Base.Repo = githubapp.RepoInfo{ID: 1478474222, FullName: "zxy920319/WuMode-Hub"}
	if path := os.Getenv("WUMODE_PR72_FIXTURE"); path != "" {
		raw, e := os.ReadFile(path)
		must(e)
		pull = githubapp.Pull{}
		must(json.Unmarshal(raw, &pull))
		if pull.SHA != "f9f0cbc4bdefa4c993e0a71bd4ebbac43c44b536" {
			t.Fatal("unexpected PR")
		}
	}
	reader := func(_ context.Context, s githubapp.PRSource) (githubapp.Pull, error) { return pull, pull.Validate(s) }
	get := func(format string) string {
		w := httptest.NewRecorder()
		path := boardPath + "/workspace/changes/" + p.String()
		if strings.HasPrefix(format, "?") {
			path += format
		}
		if format == "md" {
			path += "/CHANGELOG.md"
		}
		r := httptest.NewRequest("GET", path, nil)
		r.TLS = &tls.ConnectionState{}
		server.host = r.Host
		if !server.trusted(r) {
			t.Fatal("owner transport rejected delivery path")
		}
		server.board(w, r, owner)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	denied := func(context.Context, githubapp.PRSource) (githubapp.Pull, error) {
		return githubapp.Pull{}, githubapp.ErrDenied
	}
	must(server.importChange(ctx, owner, cmd, denied))
	if !strings.Contains(get("json"), "pending") || strings.Contains(get("md"), "PR #") {
		t.Fatal("pending became delivery")
	}
	cmd.ID = uuid.New()
	done := make(chan error, 4)
	for i := 0; i < 4; i++ {
		c := cmd
		if i > 1 {
			c.ID = uuid.New()
		}
		go func() { done <- server.importChange(ctx, owner, c, reader) }()
	}
	for i := 0; i < 4; i++ {
		must(<-done)
	}
	var rows []changeRow
	must(json.Unmarshal([]byte(get("json")), &rows))
	if len(rows) != 1 || rows[0].SHA != pull.SHA {
		t.Fatal("invalid merge")
	}
	if got := get("?view=merges&pr=72"); !strings.Contains(got, pull.SHA) || strings.Contains(got, "Body") {
		t.Fatal("merge summary")
	}
	if got := get("?view=manage&id=" + rows[0].ID.String()); !strings.Contains(got, pull.SHA) {
		t.Fatal("missing source")
	}
	if got := get("?view=merges&offset=20"); !strings.Contains(got, `"items":[]`) {
		t.Fatal("empty page")
	}
	if got := get("?view=evidence"); !strings.Contains(got, `"records":[]`) {
		t.Fatal("no execution evidence")
	}
	chainReq := httptest.NewRequest("GET", boardPath+"/workspace/changes/"+p.String()+"?view=requirements&ticket=APP-01&pr=72&id="+rows[0].ID.String(), nil)
	deniedChain := httptest.NewRecorder()
	server.readChanges(deniedChain, chainReq)
	if deniedChain.Code != 404 || deniedChain.Body.Len() != 0 {
		t.Fatal("unlinked requirement exposed")
	}
	note := panelCommand{Action: "annotate", ID: uuid.New(), Project: p, Body: rows[0].ID.String(), Note: "Follow-up"}
	must(server.writeChange(ctx, owner, note))
	must(server.writeChange(ctx, owner, note))
	cmd.ID = uuid.New()
	must(server.importChange(ctx, owner, cmd, reader))
	event := uuid.New()
	src, err := githubapp.ParsePR(link, 1478474222)
	must(err)
	if server.ingest(ctx, event, src, denied) == nil {
		t.Fatal("delivery lost on revoked access")
	}
	must(server.ingest(ctx, event, src, reader))
	must(server.ingest(ctx, event, src, denied))
	bad := src
	bad.Remote.ID++
	must(server.ingest(ctx, uuid.New(), bad, denied))
	var outcome string
	must(pool.QueryRow(ctx, "SELECT outcome FROM delivery_inbox WHERE github_id=$1", bad.Remote.ID).Scan(&outcome))
	if outcome != "unmapped" {
		t.Fatal(outcome)
	}
	md := get("md")
	if strings.Count(md, "Follow-up") != 1 || strings.Count(md, "### [PR #72]") != 1 || !strings.Contains(md, pull.Title) {
		t.Fatal(md)
	}
	page, err := server.changeLog(ctx, remote.Request{Project: p, Task: json.RawMessage(`{"pr":72,"limit":1}`)})
	must(err)
	if len(page.Items) != 1 || page.Items[0].Key != "change:github-1478474222-pr-72" || len(page.Items[0].Corrections) != 1 {
		t.Fatal("missing or duplicate merge")
	}
	page, err = server.changeLog(ctx, remote.Request{Project: p, Task: json.RawMessage(`{"from":"2099-01-01"}`)})
	must(err)
	if len(page.Items) != 0 {
		t.Fatal("date filter")
	}
	for _, kind := range []string{"archive_only", "include_change"} {
		fact, _ := json.Marshal(changeFact{Kind: kind, SHA: pull.SHA, Summary: "verify archive", Evidence: link})
		must(server.recordFact(ctx, owner, panelCommand{Project: p, ID: uuid.New(), Body: rows[0].ID.String(), Note: string(fact)}))
		page, err = server.changeLog(ctx, remote.Request{Project: p})
		must(err)
		if (len(page.Items) == 0) != (kind == "archive_only") {
			t.Fatal("archive classification")
		}
	}
	md = get("md")
	pull.Merged = false
	pull.MergedAt = nil
	pull.State = "open"
	cmd.ID = uuid.New()
	if server.importChange(ctx, owner, cmd, reader) == nil || md != get("md") {
		t.Fatal("regression")
	}
	var count int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE workspace_id=$1", ws).Scan(&count))
	if count != 0 {
		t.Fatal("import created ticket")
	}
	captureID := uuid.New()
	for _, title := range []string{"直接工作", "直接工作", "冲突"} {
		raw, _ := json.Marshal(map[string]any{"ID": captureID, "Project": p, "Title": title})
		r := httptest.NewRequest("POST", boardPath, strings.NewReader(string(raw)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.board(w, r, owner)
		if title == "冲突" && w.Code != 409 || title != "冲突" && w.Code != 204 {
			t.Fatal(w.Code)
		}
	}
	must(pool.QueryRow(ctx, "SELECT count(*) FROM ticket_work WHERE workspace_id=$1", ws).Scan(&count))
	if count != 1 {
		t.Fatal("capture replay")
	}
	for i := 0; i < 2; i++ {
		raw, _ := json.Marshal(map[string]any{"ID": uuid.New(), "Project": p, "Title": "Another"})
		r := httptest.NewRequest("POST", boardPath, strings.NewReader(string(raw)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.board(w, r, owner)
		if w.Code != 204 {
			t.Fatal(w.Code)
		}
	}
	list := func() []uuid.UUID {
		r := httptest.NewRequest("GET", boardPath+"/"+p.String(), nil)
		w := httptest.NewRecorder()
		server.board(w, r, owner)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		var items []struct{ ID uuid.UUID }
		must(json.Unmarshal(w.Body.Bytes(), &items))
		var order []uuid.UUID
		for _, it := range items {
			order = append(order, it.ID)
		}
		return order
	}
	ids := list()
	move := func(request uuid.UUID) int {
		raw, _ := json.Marshal(db.BoardEdit{ID: ids[2], Request: request, Version: 1, Project: p, Title: "Another", Tags: []string{}, Placement: &db.Placement{Expected: ids, Anchor: ids[1]}})
		r := httptest.NewRequest("POST", boardPath+"/edit", strings.NewReader(string(raw)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.board(w, r, owner)
		return w.Code
	}
	req := uuid.New()
	if code := move(req); code != 204 {
		t.Fatal("move", code)
	}
	if move(req) != 204 || move(uuid.New()) != 409 {
		t.Fatal("move replay/conflict")
	}
	after := list()
	if after[0] != ids[0] || after[1] != ids[2] || after[2] != ids[1] {
		t.Fatal(ids, after)
	}
	fact := changeFact{Kind: "link", Ticket: captureID, Summary: "Contribution", Coverage: "partial", Evidence: link}
	record := func(id uuid.UUID) error {
		raw, _ := json.Marshal(fact)
		return server.recordFact(ctx, owner, panelCommand{Project: p, ID: id, Body: rows[0].ID.String(), Note: string(raw)})
	}
	linkID := uuid.New()
	must(record(linkID))
	must(record(linkID))
	chain := "?view=requirements&ticket=TEST-001&pr=72&id=" + rows[0].ID.String()
	if got := get(chain); !strings.Contains(got, captureID.String()) || strings.Contains(got, "Another") || strings.Contains(got, "candidates") {
		t.Fatal("requirement history did not isolate the linked ticket")
	}
	if record(uuid.New()) == nil {
		t.Fatal("stale update")
	}
	fact.Kind = "unlink"
	fact.Previous = linkID
	must(record(uuid.New()))
	unlinked := httptest.NewRecorder()
	server.readChanges(unlinked, httptest.NewRequest("GET", boardPath+"/workspace/changes/"+p.String()+chain, nil))
	if unlinked.Code != 404 || unlinked.Body.Len() != 0 {
		t.Fatal("withdrawn link still exposes requirement history")
	}
	fact.Kind = "link"
	fact.Previous = uuid.Nil
	fact.Ticket = uuid.New()
	if record(uuid.New()) == nil {
		t.Fatal("foreign ticket")
	}
	if !strings.Contains(get("md"), "Contribution") || !strings.Contains(get("md"), "unlink") {
		t.Fatal("missing history")
	}
	doc := uuid.New()
	_, err = pool.Exec(ctx, "INSERT INTO documents(workspace_id,project_id,id,kind,title,body) VALUES($1,$2,$3,'spec','Charter','Principle')", ws, p, doc)
	must(err)
	_, err = q.Publish(ctx, db.PublishParams{WorkspaceID: ws, ProjectID: p, ID: doc, RowVersion: 1, ActorID: owner, ChangeNote: "initial"})
	must(err)
	raw, _ := json.Marshal(map[string]any{"Project": p, "Doc": doc, "Revision": 1})
	adopt := panelCommand{ID: uuid.New(), Project: p, Body: string(raw), Note: "explicit opt-in"}
	must(server.adopt(ctx, owner, adopt))
	must(server.adopt(ctx, owner, adopt))
	other := uuid.New()
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: ws, ID: other, ProjectKey: "SECOND", Name: "Other", DefaultTicketType: "general"})
	must(err)
	untouched, err := server.overview(ctx, other)
	must(err)
	if string(untouched.Principles) != "[]" {
		t.Fatal("unrelated charter inherited")
	}
	adopt.Project = other
	adopt.ID = uuid.New()
	must(server.adopt(ctx, owner, adopt))
	inherited, err := server.overview(ctx, other)
	must(err)
	if !strings.Contains(string(inherited.Principles), "inherited") || inherited.ID != other || inherited.ProjectKey != "SECOND" {
		t.Fatal("incorrect project context")
	}
	o, err := server.overview(ctx, p)
	must(err)
	var binding struct {
		ID     int64
		Branch string
	}
	must(json.Unmarshal(o.Repository, &binding))
	if o.ID != p || o.ProjectKey != "TEST" || binding.ID != 1478474222 || binding.Branch != "main" {
		t.Fatal("overview lost project identity or repository binding")
	}
	data, err := json.Marshal(o)
	must(err)
	var fields map[string]json.RawMessage
	must(json.Unmarshal(data, &fields))
	if fields["TicketKeys"] != nil || fields["Recent"] != nil {
		t.Fatal("overview includes a ticket index or delivery history")
	}
	deliveries, err := server.changes(ctx, p, 0)
	must(err)
	if len(deliveries) != 1 || deliveries[0].ID != rows[0].ID {
		t.Fatal("explicit delivery history mismatch")
	}
	if os.Getenv("WUMODE_LIVE_PR74") == "yes" {
		_, err = pool.Exec(ctx, "INSERT INTO delivery_sync(workspace_id,project_id,revision,cursor_at) VALUES($1,$2,1,'2026-12-14T10:19:00Z')", ws, p)
		must(err)
		must(server.syncProject(ctx, p))
		must(server.reconcile(ctx, panelCommand{Project: p, ID: uuid.New()}))
		out := get("md")
		if strings.Count(out, "### [PR #74]") != 1 || !strings.Contains(out, "3ee298bf5c6ee173acc3f057593ca2b273fdf385") {
			t.Fatal("missing verified PR #74")
		}
	}
	// The same change can be delivered before planning and linked later.
	_, err = pool.Exec(ctx, "INSERT INTO legacy_imports VALUES ($1,now(),repeat('0',64),'{}')", ws)
	must(err)
	a, b := uuid.New(), uuid.New()
	for i, id := range []uuid.UUID{a, b} {
		_, err = pool.Exec(ctx, "INSERT INTO ticket_work(workspace_id,project_id,id) VALUES($1,$2,$3)", ws, p, id)
		must(err)
		source, _ := json.Marshal(map[string]any{"id": id, "project_id": p, "task_version": 2, "definition": map[string]any{"acceptance": []map[string]string{{"id": "AC-1"}, {"id": "AC-2"}}}})
		_, err = pool.Exec(ctx, `INSERT INTO workspace_evidence VALUES($1,'tickets',$2,$3,$4::text::json,encode(sha256(convert_to($4,'UTF8')),'hex'))`, ws, i+1, id.String(), string(source))
		must(err)
	}
	changes := []uuid.UUID{rows[0].ID}
	for _, num := range []int64{901, 902} {
		pull.Number = num
		pull.URL = strings.TrimSuffix(link, "72") + fmt.Sprint(num)
		pull.Updated = now
		cmd.Body = pull.URL
		cmd.ID = uuid.New()
		pull.State = "open"
		pull.Merged = false
		pull.MergedAt = nil
		must(server.importChange(ctx, owner, cmd, reader))
		pull.State = "closed"
		cmd.ID = uuid.New()
		must(server.importChange(ctx, owner, cmd, reader))
		if strings.Contains(get("md"), fmt.Sprintf("### [PR #%d]", num)) {
			t.Fatal("unmerged delivery")
		}
		pull.Merged = true
		pull.MergedAt = &now
		pull.SHA = fmt.Sprintf("%040x", num)
		cmd.ID = uuid.New()
		must(server.importChange(ctx, owner, cmd, reader))
		var change uuid.UUID
		must(pool.QueryRow(ctx, "SELECT id FROM project_deliveries WHERE project_id=$1 AND pr=$2", p, num).Scan(&change))
		changes = append(changes, change)
	}
	add := func(i int, f changeFact) {
		f.Evidence = link
		body, _ := json.Marshal(f)
		must(server.recordFact(ctx, owner, panelCommand{Project: p, ID: uuid.New(), Body: changes[i].String(), Note: string(body)}))
	}
	for _, part := range []struct {
		i      int
		ticket uuid.UUID
		ac     string
	}{{0, a, "AC-1"}, {1, a, "AC-2"}, {1, b, "AC-1"}, {2, b, "AC-2"}} {
		add(part.i, changeFact{Kind: "link", Ticket: part.ticket, Criterion: part.ac, Summary: "own contribution", Coverage: "partial"})
	}
	for _, k := range []string{"check", "deployment", "runtime"} {
		status := "pass"
		if k == "runtime" {
			status = "fail"
		}
		add(2, changeFact{Kind: k, Summary: k + " observed", SHA: pull.SHA, Environment: "isolated", Coverage: status})
	}
	add(2, changeFact{Kind: "rollback", Reverts: changes[1], Summary: "revert B"})
	var matrix []changeRow
	must(json.Unmarshal([]byte(get("json")), &matrix))
	hits := map[uuid.UUID]int{}
	for _, row := range matrix {
		for _, item := range row.Facts {
			if item.Fact.Version == 2 && item.Fact.Kind == "link" {
				hits[item.Fact.Ticket]++
			}
		}
	}
	out := get("md")
	if len(matrix) < 3 || hits[a] != 2 || hits[b] != 2 || out != get("md") || !strings.Contains(out, "runtime observed") || !strings.Contains(out, "revert B") {
		t.Fatal("invalid contribution or evidence history")
	}
	if os.Getenv("WUMODE_LIVE_PR74") != "yes" {
		_, err = pool.Exec(ctx, `INSERT INTO delivery_inbox(workspace_id,delivery_id,github_id,pr,full_name,received_at,outcome)
 SELECT $1,gen_random_uuid(),$2,n,$3,now()-interval '1 hour'+n*interval '1 second','received' FROM generate_series(1,21)n`, ws, src.Remote.ID, src.Remote.FullName)
		must(err)
		failFirst := true
		seen := map[int64]int{}
		readFake := func(ctx context.Context, s githubapp.PRSource) (githubapp.Pull, error) {
			seen[s.Number]++
			if failFirst && s.Number == 1 {
				return githubapp.Pull{}, githubapp.ErrDenied
			}
			item := pull
			item.Number = s.Number
			item.URL = s.URL()
			item.SHA = fmt.Sprintf("%040x", s.Number)
			return item, item.Validate(s)
		}
		scans := 0
		recent := func(ctx context.Context, remote repository.Remote, since time.Time, visit func(githubapp.PRSource) error) error {
			scans++
			for _, number := range []int64{1, 22} {
				if err := visit(githubapp.PRSource{Remote: remote, Number: number}); err != nil {
					return err
				}
			}
			return nil
		}
		if server.syncWith(ctx, p, readFake, recent) == nil || scans != 1 || seen[2] != 1 || seen[22] != 1 || seen[21] != 0 {
			t.Fatal("did not isolate failures", seen)
		}
		var deferred, cursors int
		must(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM delivery_inbox WHERE workspace_id=$1 AND pr=1 AND outcome='retry' AND next_attempt_at>now()),(SELECT count(*) FROM delivery_sync WHERE project_id=$2)`, ws, p).Scan(&deferred, &cursors))
		if deferred != 1 || cursors != 0 {
			t.Fatal("missing gap or advanced cursor", deferred, cursors)
		}
		empty := func(context.Context, repository.Remote, time.Time, func(githubapp.PRSource) error) error { return nil }
		must(server.syncWith(ctx, p, readFake, empty))
		if seen[21] != 1 || seen[1] != 2 {
			t.Fatal("retry crowded out next event", seen)
		}
		failFirst = false
		_, err = pool.Exec(ctx, "UPDATE delivery_inbox SET next_attempt_at=now() WHERE workspace_id=$1 AND pr=1", ws)
		must(err)
		must(server.syncWith(ctx, p, readFake, recent))
		must(server.syncWith(ctx, p, readFake, recent))
		var imported, finished int
		must(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM project_deliveries WHERE project_id=$1 AND pr BETWEEN 1 AND 22),
 (SELECT count(*) FROM delivery_inbox WHERE project_id=$1 AND pr BETWEEN 1 AND 21 AND completed_at IS NOT NULL AND next_attempt_at IS NULL),
 (SELECT count(*) FROM delivery_sync WHERE project_id=$1)`, p).Scan(&imported, &finished, &cursors))
		var observations int
		must(pool.QueryRow(ctx, `SELECT count(*) FROM delivery_history h JOIN project_deliveries d USING(workspace_id,project_id,id) WHERE h.project_id=$1 AND d.pr=22`, p).Scan(&observations))
		if observations != 1 {
			t.Fatal("duplicate observation", observations)
		}
		if imported != 22 || finished != 21 || cursors != 1 || seen[2] != 1 || seen[21] != 1 {
			t.Fatal("lost or duplicated results", imported, finished, cursors, seen)
		}
	}
	// A second active binding must exclude imports even in a single-project query.
	_, err = pool.Exec(ctx, bind, ws, other, uuid.New())
	must(err)
	if !strings.Contains(get("?view=merges&pr=72"), `"items":[]`) {
		t.Fatal("shared repository exposed in project merges")
	}
	view, err := q.DeliveryView(ctx, ws, p)
	must(err)
	for _, target := range view.Inventory {
		if len(target.Main) != 0 {
			t.Fatal("shared repository included in release inventory")
		}
	}
	saveRepo := func(address, branch string, v int64) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return saveSetting(ctx, tx, ws, owner, panelCommand{Project: p, Repository: &repoSetting{URL: address, Branch: branch, Version: v}})
		})
	}
	if validRemote("https://user:pass@example.org/repo") || saveRepo("", "bad..branch", 0) == nil {
		t.Fatal("invalid configuration accepted")
	}
	must(saveRepo("https://github.com/zxy920319/WuMode-Hub.git", "release/test", 0))
	if saveRepo("git@example.org:team/project.git", "main", 0) == nil {
		t.Fatal("stale edit accepted")
	}
	must(saveRepo("git@example.org:team/project.git", "main", 1))
	var history, active int
	must(pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM repository_bindings WHERE project_id=$1),(SELECT count(*) FROM active_repository_bindings WHERE project_id=$1)`, p).Scan(&history, &active))
	if history != 2 || active != 0 {
		t.Fatal(history, active)
	}
	// Release reservations only in this disposable downgrade fixture.
	_, err = pool.Exec(ctx, "TRUNCATE ticket_numbers")
	must(err)
	if _, err = provider.DownTo(ctx, 29); err == nil {
		t.Fatal("downgrade discarded code capture type")
	}
	// Only remove disposable fixture captures after verifying the downgrade guard.
	_, err = pool.Exec(ctx, "DELETE FROM owner_captures WHERE project_id=$1 AND task_type='code'", p)
	must(err)
	_, err = provider.DownTo(ctx, 18)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
}
