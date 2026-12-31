package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestWishNewSession(t *testing.T) {
	ctx := t.Context()
	store := db.Owners{Pool: migratedTestPool(t), Workspace: uuid.New()}
	if err := store.Bootstrap(ctx, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	const origin = "https://core.test"
	login := func() string {
		token, err := store.OpenBrowserSession(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	first, second := login(), login()
	if first == second {
		t.Fatal("session reuse")
	}
	request := func(token string, c *wishCommand, authorized bool, want int) []byte {
		t.Helper()
		server, err := ownerHandler(store, origin, "")
		if err != nil {
			t.Fatal(err)
		}
		server.app = &installedCalendar{}
		method := "GET"
		if c != nil {
			method = "POST"
		}
		data, _ := json.Marshal(c)
		req := httptest.NewRequestWithContext(ctx, method, boardPath+"/workspace/wishes", bytes.NewReader(data))
		req.Host = "core.test"
		req.TLS = &tls.ConnectionState{}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.AddCookie(&http.Cookie{Name: ownerCookie, Value: token})
		if authorized {
			req.Header.Set("X-CSRF-Token", csrf(token))
		}
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s wish route status %d want %d", method, rec.Code, want)
		}
		return rec.Body.Bytes()
	}
	sign := wishSign{Change: "Resume from history", Target: "No re-explanation", Window: "first session", Source: "transcript", Guard: "no implicit restart"}
	w := wishCommand{ID: uuid.New(), Action: "create", Request: uuid.New(), Original: "I want to resume a paused project", Goal: &wishGoal{Signs: []wishSign{sign}}}
	request(first, &w, false, 403)
	request(first, &w, true, 204)
	e := wishEvidence{Sign: sign, Kind: "experience", Assessment: "unknown", Version: "v1", Reference: "rehearsal", Observation: "read the saved record", Sample: "one session", Gaps: "long-term experience", Handoff: &wishHandoff{Purpose: "resume", Decision: "retain scope", Verified: "first run", Next: "check results"}}
	if raw := os.Getenv("WUMODE_TEST_WISH_SAMPLE"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			t.Fatal(err)
		}
	}
	c := wishCommand{ID: w.ID, Action: "observe", Request: uuid.New(), Expected: 1, Evidence: &e}
	request(first, &c, true, 204)
	// Keep the permission in the same workspace across login expiry, a
	// different project, a new handler, and replacement DB connections.
	identity, err := store.Resolve(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	f := wishFixture{&ownerServer{store: store}, uuid.MustParse(identity.ActorID), uuid.New(), uuid.New()}
	f.projects(t)
	share := wishCommand{Action: "share", ID: w.ID, Request: uuid.New(), Expected: 2, Project: &f.p, wishContribution: wishContribution{Summary: "handoff goal", Contribution: "recover decisions", Verification: "readback"}}
	request(first, &share, true, 204)
	if _, err = store.Pool.Exec(ctx, `UPDATE owner_sessions SET created_at=created_at-interval '2 days',expires_at=expires_at-interval '2 days' WHERE workspace_id=$1 AND id=$2`, store.Workspace, uuid.MustParse(identity.SessionID)); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Pool.Exec(ctx, `UPDATE wish_events SET recorded_at=recorded_at-interval '2 days' WHERE workspace_id=$1`, store.Workspace); err != nil {
		t.Fatal(err)
	}
	request(first, nil, false, 401)
	store.Pool.Reset()
	f.s = &ownerServer{store: store}
	if strings.Contains(f.overview(t, f.other), share.Summary) || !strings.Contains(f.overview(t, f.p), share.Summary) {
		t.Fatal("permission lost or expanded")
	}
	request(second, &c, true, 204)
	var rows []struct {
		Evidence *wishEvidence
		Revision int
		Decision string
	}
	if err := json.Unmarshal(request(second, nil, false, 200), &rows); err != nil || len(rows) != 3 || rows[1].Revision != 1 || rows[1].Decision != "" {
		t.Fatal("handoff history")
	}
	h := rows[1].Evidence.Handoff
	if h == nil || !wishFilled(h.Purpose, h.Decision, h.Verified, h.Next) || h.Purpose != e.Handoff.Purpose || h.Decision != e.Handoff.Decision || h.Verified != e.Handoff.Verified || h.Next != e.Handoff.Next {
		t.Fatal("missing handoff")
	}
	if os.Getenv("WUMODE_TEST_WISH_SAMPLE") != "" {
		t.Log("new owner session recovered 4/4 handoff fields from isolated sample")
	}
	revoke := wishCommand{Action: "revoke", ID: w.ID, Request: uuid.New(), Expected: 3, Project: &f.p}
	request(second, &revoke, true, 204)
	store.Pool.Reset()
	request(login(), &share, true, 204)
	if strings.Contains(f.overview(t, f.p), share.Summary) {
		t.Fatal("revocation not durable")
	}
	if got := request(uuid.NewString(), nil, false, 401); bytes.Contains(got, []byte(w.Original)) {
		t.Fatal("invalid session read")
	}
}

func TestWishResults(t *testing.T) {
	f := newWishFixture(t)
	f.projects(t)
	sign := wishSign{Change: "continue", Target: "no repetition", Source: "chat", Window: "first day"}
	w := wishCommand{ID: uuid.New(), Request: uuid.New(), Action: "create", Original: "resume work", Goal: &wishGoal{Signs: []wishSign{sign}}}
	f.call(t, &w, 204)
	for i, p := range []uuid.UUID{f.p, f.other} {
		f.call(t, &wishCommand{ID: w.ID, Action: "share", Project: &p, Expected: int64(i + 1), Request: uuid.New(), wishContribution: wishContribution{Summary: "resume", Contribution: "carry decision", Verification: "chat"}}, 204)
	}
	e := wishEvidence{Sign: sign, Kind: "delivery", Version: "commit 1", Reference: "all three delivered", Observation: "shipped", Assessment: "met", AIReference: "trace", Sample: "3", Gaps: "actual benefit"}
	c := wishCommand{ID: w.ID, Action: "observe", Expected: 3, Request: uuid.New(), Evidence: &e}
	f.call(t, &c, 400)
	e.Assessment = "unknown"
	f.call(t, &c, 204)
	c.Request = uuid.New()
	c.Expected++
	repeats := 1
	e.Kind = "experience"
	e.Observation = "repeated a decision"
	e.Assessment = "met"
	e.Handoff = &wishHandoff{Purpose: "resume", Decision: "no moves", Verified: "delivered", Next: "measure", Repeats: &repeats, Repeated: "decision"}
	f.call(t, &c, 400)
	e.Assessment = "unmet"
	e.Drift = &wishDrift{Change: "more setup", Cost: "minutes"}
	f.call(t, &c, 400)
	e.Drift.Simpler = "read existing record"
	f.call(t, &c, 204)
	if strings.Contains(f.call(t, nil, 200), "realized") {
		t.Fatal("auto realized")
	}
	revised := sign
	revised.Target = "one click"
	f.call(t, &wishCommand{ID: w.ID, Expected: 5, Action: "revise", Request: uuid.New(), Goal: &wishGoal{Signs: []wishSign{revised}}, Reason: "new goal", Affected: "steps"}, 204)
	c.Expected = 6
	c.Request = uuid.New()
	f.call(t, &c, 400)
	e.Sign = revised
	e.Handoff = nil
	e.Drift = nil
	e.Observation = "one project enough"
	e.Assessment = "met"
	e.AIReference = ""
	f.call(t, &c, 400)
	e.AIReference = "trace 2"
	f.call(t, &c, 204)
	if strings.Contains(f.call(t, nil, 200), "realized") {
		t.Fatal("automatic decision")
	}
	f.call(t, &wishCommand{ID: w.ID, Expected: 7, Action: "decide", Decision: "realized", Reason: "already helps", Request: uuid.New()}, 204)
	var history []struct {
		Revision int
		Evidence *wishEvidence
		Decision string
	}
	if json.Unmarshal([]byte(f.call(t, nil, 200)), &history) != nil || len(history) != 8 || history[4].Revision != 1 || history[4].Evidence.Sign != sign || history[6].Revision != 2 || history[7].Decision != "realized" {
		t.Fatal("outcome revision")
	}
	for _, p := range []uuid.UUID{f.p, f.other} {
		o := f.overview(t, p)
		if !strings.Contains(o, "carry decision") || strings.Contains(o, "realized") || strings.Contains(o, "trace 2") {
			t.Fatal("project changed or private evidence leaked")
		}
	}
}
