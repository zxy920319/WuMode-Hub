package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"os"
	"path/filepath"
	"testing"
)

type shelfFixture struct {
	*testing.T
	s             *ownerServer
	owner         workCaller
	w, a, b, i, n uuid.UUID
}

func notebookFixture(t *testing.T) *shelfFixture {
	f := &shelfFixture{T: t, w: uuid.New(), a: uuid.New(), b: uuid.New(), i: uuid.New(), n: uuid.New()}
	f.s = &ownerServer{store: db.Owners{Pool: migratedTestPool(t), Workspace: f.w}}
	f.owner = workCaller{owner: true, actor: f.w}
	f.must(f.s.store.Bootstrap(t.Context(), uuid.NewString()))
	dir := t.TempDir()
	t.Setenv("WUMODE_MEMORY_STATE", dir)
	f.must(os.WriteFile(filepath.Join(dir, ".wumode-memory"), []byte(f.w.String()), 0600))
	for id, key := range map[uuid.UUID]string{f.a: "AA", f.b: "BB"} {
		_, err := db.New(f.s.store.Pool).CreateProject(t.Context(), db.CreateProjectParams{WorkspaceID: f.w, ID: id, ProjectKey: key, Name: "Same", DefaultTicketType: "general"})
		f.must(err)
	}
	f.exec(`INSERT INTO ideas(workspace_id,id,version,data) VALUES($1,$2,1,'{"title":"I","status":"Inbox","original":"Alpha. Beta. Gamma."}')`, f.w, f.i)
	f.save(0, false)
	return f
}
func (f *shelfFixture) must(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}
func (f *shelfFixture) exec(sql string, args ...any) {
	f.Helper()
	_, err := f.s.store.Pool.Exec(f.Context(), sql, args...)
	f.must(err)
}
func (f *shelfFixture) run(in memoryCommand) []byte {
	f.Helper()
	res, err := f.s.runMemory(f.Context(), in, f.owner)
	f.must(err)
	return res
}
func (f *shelfFixture) save(rev int64, disabled bool) {
	f.run(memoryCommand{personalRequest: personalRequest{Action: "save", ID: f.n, RequestID: uuid.New(), Revision: rev, Category: "note", Title: "Method", Body: "Private body", Disabled: disabled}})
}
func book(action string, id uuid.UUID, n notebookRequest) memoryCommand {
	in := memoryCommand{personalRequest: personalRequest{Action: action, ID: id}, Notebook: &n, Decision: "explicit"}
	if !readMemoryAction(action) {
		in.RequestID = uuid.New()
	}
	return in
}
func (f *shelfFixture) links() {
	for _, ref := range []notebookRequest{{Kind: "project", Target: f.a}, {Kind: "project", Target: f.b}, {Kind: "idea", Target: f.i}} {
		cmd := book("link_record", f.n, ref)
		if !bytes.Equal(f.run(cmd), f.run(cmd)) {
			f.Fatal("replay")
		}
		cmd.RequestID = uuid.New()
		f.run(cmd)
	}
}
func TestNotebookLinks(t *testing.T) {
	f := notebookFixture(t)
	f.links()
	f.save(1, false)
	for _, ref := range []notebookRequest{{Kind: "project", Target: f.a}, {Kind: "project", Target: f.b}, {Kind: "idea", Target: f.i}} {
		raw := f.run(book("references", uuid.Nil, ref))
		var rows []struct {
			ID       uuid.UUID
			Linked   bool
			Revision int
		}
		f.must(json.Unmarshal(raw, &rows))
		if len(rows) != 1 || !rows[0].Linked || rows[0].ID != f.n || rows[0].Revision != 2 || bytes.Contains(raw, []byte("Private body")) {
			t.Fatal(string(raw))
		}
	}
	f.run(book("unlink_record", f.n, notebookRequest{Kind: "project", Target: f.a}))
	if raw := f.run(book("references", f.n, notebookRequest{Kind: "project"})); bytes.Count(raw, []byte(`"linked":true`)) != 1 || !bytes.Contains(raw, []byte(f.b.String())) {
		t.Fatal(string(raw))
	}
	bad := book("link_record", f.n, notebookRequest{Kind: "project", Target: uuid.New()})
	if _, err := f.s.runMemory(t.Context(), bad, f.owner); err == nil {
		t.Fatal("missing or foreign target")
	}
	if _, err := f.s.runMemory(t.Context(), bad, workCaller{actor: uuid.New(), mayWrite: true}); !errors.Is(err, deniedMemory) {
		t.Fatal(err)
	}
	f.exec("UPDATE projects SET archived=true WHERE workspace_id=$1 AND id=$2", f.w, f.b)
	if raw := f.run(book("references", f.n, notebookRequest{Kind: "project"})); bytes.Contains(raw, []byte(f.b.String())) {
		t.Fatal("archive")
	}
	f.save(2, true)
	if string(f.run(book("references", uuid.Nil, notebookRequest{Kind: "idea", Target: f.i}))) != "[]" {
		t.Fatal("disabled")
	}
	f.run(memoryCommand{personalRequest: personalRequest{ID: f.n, Action: "forget", Revision: 3, RequestID: uuid.New()}, Confirm: true})
	var count int
	f.must(f.s.store.Pool.QueryRow(t.Context(), "SELECT count(*) FROM notebook_links WHERE workspace_id=$1", f.w).Scan(&count))
	if count != 0 {
		t.Fatal("forgotten links")
	}
}

func (f *shelfFixture) twoGroups() (notebookRequest, notebookRequest) {
	a, b := notebookRequest{Group: uuid.New(), Name: "Same"}, notebookRequest{Group: uuid.New(), Name: "Same"}
	for _, g := range []notebookRequest{a, b} {
		f.run(book("make_group", uuid.Nil, g))
		g.Revision = 1
		for range 2 {
			f.run(book("join_group", f.n, g))
		}
	}
	a.Revision, b.Revision = 1, 1
	return a, b
}
func TestNotebookGroups(t *testing.T) {
	f := notebookFixture(t)
	f.links()
	a, b := f.twoGroups()
	f.save(1, false)
	b.Direction = -1
	f.run(book("move_group", uuid.Nil, b))
	if _, err := f.s.runMemory(t.Context(), book("remove_group", uuid.Nil, a), f.owner); !errors.Is(err, conflictMemory) {
		t.Fatal(err)
	}
	a.Revision, b.Revision = 2, 2
	b.Name = "Second"
	f.run(book("rename_group", uuid.Nil, b))
	var list struct {
		Groups []struct {
			ID   uuid.UUID
			Name string
		}
		Items []struct {
			Revision int
			Category string
			Groups   []uuid.UUID
		}
	}
	for _, g := range []notebookRequest{a, b} {
		f.must(json.Unmarshal(f.run(book("notebook_list", uuid.Nil, g)), &list))
		if len(list.Groups) != 2 || list.Groups[0].ID != b.Group || list.Groups[0].Name != "Second" || len(list.Items) != 1 || len(list.Items[0].Groups) != 2 || list.Items[0].Revision != 2 {
			t.Fatal(list)
		}
	}
	f.run(book("leave_group", f.n, a))
	f.run(book("join_group", f.n, a))
	f.run(book("remove_group", uuid.Nil, a))
	f.must(json.Unmarshal(f.run(book("notebook_list", uuid.Nil, b)), &list))
	if len(list.Groups) != 1 || len(list.Items[0].Groups) != 1 || list.Items[0].Category != "note" || bytes.Count(f.run(book("references", f.n, notebookRequest{Kind: "project"})), []byte("true")) != 2 {
		t.Fatal(list)
	}
}

func TestNotebookViews(t *testing.T) {
	f := notebookFixture(t)
	a, b := f.twoGroups()
	a.View, b.View = "date", "cards"
	for _, g := range []notebookRequest{a, b} {
		f.run(book("set_view", uuid.Nil, g))
	}
	a.Name = "Dates"
	a.Revision = 2
	f.run(book("rename_group", uuid.Nil, a))
	f.exec(`UPDATE personal_memory_versions SET saved_at='2026-01-02T00:01Z' WHERE workspace_id=$1 AND id=$2`, f.w, f.n)
	a.Zone = "America/New_York"
	var page struct {
		Groups []struct{ View string }
		Items  []struct {
			SavedAt, ReadingDay string
			Revision            int
		}
	}
	read := func() { f.must(json.Unmarshal(f.run(book("notebook_list", uuid.Nil, a)), &page)) }
	read()
	if page.Items[0].ReadingDay != "2026-01-01" || page.Groups[0].View != "date" || page.Groups[1].View != "cards" {
		t.Fatal(page)
	}
	before := page.Items[0]
	f.run(book("set_day", f.n, notebookRequest{Day: "2025-03-03"}))
	read()
	if page.Items[0].ReadingDay != "2025-03-03" || page.Items[0].SavedAt != before.SavedAt || page.Items[0].Revision != before.Revision {
		t.Fatal(page)
	}
	f.run(book("set_day", f.n, notebookRequest{Previous: "2025-03-03"}))
	read()
	if page.Items[0] != before {
		t.Fatal(page)
	}
}

func (f *shelfFixture) clip(n notebookRequest) uuid.UUID {
	x := book("excerpt", uuid.New(), n)
	x.Title, x.Category, x.Body = "Clip", "note", "Edited selection"
	if !bytes.Equal(f.run(x), f.run(x)) {
		f.Fatal("duplicate excerpt")
	}
	return x.ID
}
func TestNotebookExcerpts(t *testing.T) {
	f := notebookFixture(t)
	i := f.clip(notebookRequest{Kind: "idea", Target: f.i, Revision: 1})
	r := uuid.New()
	for rev := 1; rev <= 2; rev++ {
		f.exec(`INSERT INTO retrospectives(workspace_id,project_id,id,revision,actor_id,report) SELECT $1,$2,$3,$4,id,'{"body":"Two lines"}' FROM actors WHERE workspace_id=$1 AND role='owner'`, f.w, f.a, r, rev)
	}
	f.clip(notebookRequest{Kind: "review", Project: f.a, Target: r, Revision: 1})
	f.exec(`UPDATE ideas SET version=2,data='{"original":"Different","status":"Inbox"}' WHERE workspace_id=$1 AND id=$2`, f.w, f.i)
	read := func() []byte { return f.run(book("notebook_list", uuid.Nil, notebookRequest{})) }
	if bytes.Count(read(), []byte("Edited selection")) != 2 {
		t.Fatal("source edit changed clip")
	}
	f.run(memoryCommand{personalRequest: personalRequest{Action: "save", ID: i, RequestID: uuid.New(), Revision: 1, Category: "note", Title: "Revised", Body: "Independent"}})
	f.exec(`UPDATE projects SET archived=true WHERE workspace_id=$1 AND id=$2`, f.w, f.a)
	var p struct {
		Items []struct {
			Source *struct {
				Target    uuid.UUID
				Revision  int
				Available bool
			}
		}
	}
	f.must(json.Unmarshal(read(), &p))
	var count int
	for _, item := range p.Items {
		if s := item.Source; s != nil {
			count++
			if s.Revision != 1 || s.Available != (s.Target == f.i) {
				t.Fatal(s)
			}
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
	var original string
	f.must(f.s.store.Pool.QueryRow(t.Context(), `SELECT data->>'original' FROM ideas WHERE workspace_id=$1 AND id=$2`, f.w, f.i).Scan(&original))
	if original != "Different" {
		t.Fatal("overwrote source")
	}
}

func TestNotebookConcurrentPair(t *testing.T) {
	f := notebookFixture(t)
	ref := notebookRequest{Kind: "project", Target: f.a}
	cmd := book("link_record", f.n, ref)
	start := make(chan struct{})
	done := make(chan error, 8)
	for range cap(done) {
		go func() {
			<-start
			_, err := f.s.runMemory(t.Context(), cmd, f.owner)
			done <- err
		}()
	}
	close(start)
	for range cap(done) {
		if err := <-done; err != nil && !errors.Is(err, conflictMemory) {
			t.Fatal(err)
		}
	}
	f.run(cmd)
	var pairs, receipts int
	f.must(f.s.store.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM notebook_links WHERE workspace_id=$1 AND note_id=$2),(SELECT count(*) FROM memory_actions WHERE workspace_id=$1 AND request_id=$3)`, f.w, f.n, cmd.RequestID).Scan(&pairs, &receipts))
	if pairs != 1 || receipts != 1 {
		t.Fatal(pairs, receipts)
	}
}
