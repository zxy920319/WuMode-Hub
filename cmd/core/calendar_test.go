package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"

	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func TestCalendarRequiresOwner(t *testing.T) {
	view := calendarView{token: uuid.NewString()}
	for _, method := range []string{"GET", "POST"} {
		r := httptest.NewRequest(method, "/calendar/data", nil)
		w := httptest.NewRecorder()
		view.routes(http.NotFoundHandler(), "").ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
}

func TestCalendarBrowser(t *testing.T) {
	if os.Getenv("WUMODE_TEST_CALENDAR_BROWSER") != "1" || os.Getenv("WUMODE_TEST_POSTGRES") == "" {
		t.Skip("requires disposable PostgreSQL, built web client and Edge")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("WUMODE_TEST_POSTGRES"))
	if err != nil {
		t.Fatal("invalid test database")
	}
	schema := "calendar_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer pool.Close()
	_, err = pool.Exec(ctx, "CREATE SCHEMA "+schema)
	must(err)
	defer func() { _, err := pool.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); must(err) }()
	sql := stdlib.OpenDBFromPool(pool)
	defer sql.Close()
	provider, err := migrations.Provider(sql)
	must(err)
	_, err = provider.Up(ctx)
	must(err)
	v := calendarView{pool: pool, workspace: uuid.New(), owner: uuid.New(), project: uuid.New(), token: uuid.NewString()}
	q := db.New(pool)
	must(q.CreateWorkspace(ctx, v.workspace))
	_, err = q.CreateActor(ctx, db.CreateActorParams{WorkspaceID: v.workspace, ID: v.owner, Role: "owner"})
	must(err)
	_, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: v.workspace, ID: v.project, ProjectKey: "DEMO", Name: "Calendar", DefaultTicketType: "general"})
	must(err)
	if os.Getenv("WUMODE_TEST_FEED_SCALE") == "1" {
		testFeedScale(t, ctx, v)
		return
	}
	t.Run("owner day across projects", func(t *testing.T) {
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		second := uuid.New()
		_, err := q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: v.workspace, ID: second, ProjectKey: "SECOND", Name: "Second", DefaultTicketType: "general"})
		must(err)
		for _, project := range []any{nil, v.project, second} {
			_, err = pool.Exec(ctx, `INSERT INTO calendar_items(workspace_id,owner_id,id,project_id,kind,title,time_zone,local_start,all_day)
 VALUES($1,$2,gen_random_uuid(),$3,'event','meeting','UTC','2023-02-01 09:00',false)`, v.workspace, v.owner, project)
			must(err)
		}
		read := func(day string) []agendaEntry {
			t.Helper()
			w := httptest.NewRecorder()
			v.ownerDay(w, httptest.NewRequest("GET", "/app/data/agenda/"+day, nil), day)
			if w.Code != 200 {
				t.Fatal(w.Code)
			}
			var entries []agendaEntry
			must(json.Unmarshal(w.Body.Bytes(), &entries))
			return entries
		}
		got := read("2023-02-01")
		names := map[string]int{}
		for _, entry := range got {
			names[entry.ProjectName]++
			if entry.ProjectName == "Second" && (entry.ProjectID == nil || *entry.ProjectID != second) {
				t.Fatal("wrong project")
			}
		}
		if len(got) != 3 || names[""] != 1 || names["Second"] != 1 || names["Calendar"] != 1 || len(read("2023-02-02")) != 0 {
			t.Fatal(names)
		}
		_, err = pool.Exec(ctx, "UPDATE projects SET archived=true WHERE id=$1", second)
		must(err)
		if len(read("2023-02-01")) != 2 {
			t.Fatal("archived project exposed")
		}
		must(v.change(ctx, "create", calendarRow{Project: true, Kind: "recurring_task", Title: "Daily", Zone: "UTC", Start: "2023-02-03T10:00", Rule: "FREQ=DAILY;COUNT=2"}))
		day := read("2023-02-04")
		if len(day) != 1 || day[0].Occurrence == nil {
			t.Fatal("missing recurring instance", day)
		}
		normal, err := v.list(ctx, time.Date(2023, 2, 4, 0, 0, 0, 0, time.UTC), 1)
		must(err)
		found := false
		for _, entry := range normal {
			if entry.Occurrence != nil && *entry.Occurrence == *day[0].Occurrence && entry.ID == day[0].ID {
				found = true
			}
		}
		if !found {
			t.Fatal("agenda and calendar identify different instances")
		}
	})
	t.Run("calendar create receipts", func(t *testing.T) {
		for _, path := range []string{"/calendar/data", "/app/data"} {
			t.Run(path, func(t *testing.T) {
				title := "repeat" + path
				post := func(view calendarView, key, title string, want int) string {
					t.Helper()
					input := map[string]any{"Action": "create", "Row": map[string]string{"Kind": "event", "Title": title, "Start": "2024-05-04T09:00", "Zone": "UTC"}}
					if key != "" {
						input["RequestID"] = key
					}
					body, err := json.Marshal(input)
					must(err)
					w := httptest.NewRecorder()
					r := httptest.NewRequest("POST", path, strings.NewReader(string(body)))
					if path == "/calendar/data" {
						r.Header.Set("Authorization", "Bearer "+view.token)
						view.handle(w, r)
					} else {
						view.token = ""
						view.authorized(w, r, "")
					}
					if w.Code != want {
						t.Fatalf("create got %d want %d", w.Code, want)
					}
					if w.Header().Get("X-Witchup-Entry") != "" {
						t.Fatal("retired receipt emitted")
					}
					return w.Header().Get("X-WuMode-Entry")
				}
				key := uuid.NewString()
				post(v, "", title, 400)
				post(v, uuid.Nil.String(), title, 400)
				first := post(v, key, title, 204)
				denied := v
				denied.owner = uuid.New()
				post(denied, key, title, 403)
				if !strings.HasSuffix(first, ":1") || first != post(v, key, title, 204) {
					t.Fatal("missing or changed create receipt")
				}
				post(v, key, "conflict", 409)
				post(v, uuid.NewString(), title, 204)
				var count int
				if err := pool.QueryRow(ctx, "SELECT count(*) FROM calendar_items WHERE owner_id=$1 AND title=$2", v.owner, title).Scan(&count); err != nil || count != 2 {
					t.Fatal(count, err)
				}
			})
		}
	})
	t.Run("feeds", func(t *testing.T) { testFeed(t, ctx, v) })
	id := uuid.New()
	must(q.RegisterTicket(ctx, db.RegisterTicketParams{WorkspaceID: v.workspace, ProjectID: v.project, ID: id}))
	for _, name := range []string{"calendar.html", "calendar.css", "assets/calendar.js"} {
		if _, err := os.Stat("../../apps/web/dist/" + name); !os.IsNotExist(err) {
			t.Fatalf("calendar output in board dist: %s (%v)", name, err)
		}
	}
	server := httptest.NewServer(v.routes(http.NotFoundHandler(), "../../apps/web/calendar-dist"))
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", "../../apps/web/test/calendar.browser.mjs")
	cmd.Env = append(os.Environ(), "CALENDAR_TEST_URL="+server.URL, "CALENDAR_TEST_TOKEN="+v.token)
	output, err := cmd.CombinedOutput()
	t.Log(strings.ReplaceAll(string(output), v.token, "[redacted]"))
	must(err)
	var recovered int
	must(pool.QueryRow(ctx, "SELECT count(*) FROM calendar_items WHERE owner_id=$1 AND title='Recovered web entry'", v.owner).Scan(&recovered))
	if recovered != 1 {
		t.Fatalf("expected one recovered event, got %d", recovered)
	}
	ticket, err := q.GetWork(ctx, db.GetWorkParams{WorkspaceID: v.workspace, ProjectID: v.project, ID: id})
	must(err)
	if !ticket.DueDate.Valid || ticket.RowVersion != 2 {
		t.Fatal("ticket projection did not update canonical row")
	}
	_, err = pool.Exec(ctx, "UPDATE ticket_work SET state='cancelled' WHERE workspace_id=$1 AND project_id=$2 AND id=$3", v.workspace, v.project, id)
	must(err)
	rows, err := v.list(ctx, ticket.DueDate.Time, 1)
	must(err)
	for _, row := range rows {
		if row.ID == id {
			t.Fatal("cancelled ticket still visible")
		}
	}
	if err = v.change(ctx, "due", calendarRow{ID: id, Version: ticket.RowVersion}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("cancelled date writable", err)
	}

}
