package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func testPersonalRace(t *testing.T, store db.Owners) {
	first, err := store.SavePersonal(t.Context(), uuid.New(), db.PersonalMemory{
		ID: uuid.New(), Category: "note", Title: "Concurrent changes", Body: "first",
	})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, body := range []string{"one", "two"} {
		go func() {
			<-start
			next := first
			next.Body = body
			_, err := store.SavePersonal(t.Context(), uuid.New(), next)
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, db.ErrPersonalConflict) || b == nil && errors.Is(a, db.ErrPersonalConflict)) {
		t.Fatalf("expected one successful revision and one conflict, got %v and %v", a, b)
	}
}

func TestPersonalRequest(t *testing.T) {
	save := personalRequest{Action: "save", ID: uuid.New(), RequestID: uuid.New(), Title: "偏好", Body: strings.Repeat("中", 16384), Category: "preference"}
	if !save.valid() {
		t.Fatal("valid Unicode entry rejected")
	}
	for _, bad := range []func(*personalRequest){
		func(r *personalRequest) { r.Body += "x" },
		func(r *personalRequest) { r.Title = "  " },
		func(r *personalRequest) { r.Title = "a\x00b" },
		func(r *personalRequest) { r.Category = "project" },
		func(r *personalRequest) { r.RequestID = uuid.Nil },
		func(r *personalRequest) { r.Revision = -1 },
		func(r *personalRequest) { r.Action = "history" },
	} {
		in := save
		bad(&in)
		if in.valid() {
			t.Fatal("invalid save accepted")
		}
	}
}

func testPersonalMemory(t *testing.T, post func(bool, personalRequest, int) string) {
	in := personalRequest{Action: "save", ID: uuid.New(), RequestID: uuid.New(), Title: "技术评审", Body: "先列成本", Category: "preference"}
	first := post(false, in, 200)
	if post(true, in, 200) != first {
		t.Fatal("non-idempotent replay")
	}
	original := in
	in.Body = "先列结论"
	post(false, in, 409)
	in.RequestID = uuid.New()
	post(true, in, 409)
	in.Revision = 1
	post(true, in, 200)
	if post(false, original, 200) != first {
		t.Fatal("late retry changed result")
	}
	list := func(r personalRequest, want int) []db.PersonalMemory {
		t.Helper()
		var page struct {
			Items []db.PersonalMemory
			More  bool
		}
		if err := json.Unmarshal([]byte(post(false, r, 200)), &page); err != nil || len(page.Items) != want || page.More {
			t.Fatalf("unexpected page: %v, got %d entries, want %d", err, len(page.Items), want)
		}
		return page.Items
	}
	list(personalRequest{Action: "list", Query: "成本"}, 0)
	if list(personalRequest{Action: "list", Query: "结论"}, 1)[0].Revision != 2 {
		t.Fatal("wrong head")
	}
	in.RequestID = uuid.New()
	in.Body = "stale"
	post(false, in, 409)
	in.Revision = 2
	in.RequestID = uuid.New()
	in.Disabled = true
	in.Body = "先列结论"
	post(false, in, 200)
	list(personalRequest{Action: "list"}, 0)
	list(personalRequest{Action: "list", Disabled: true}, 1)
	history := list(personalRequest{Action: "history", ID: in.ID}, 3)
	if history[0].Revision != 3 || history[2].Body != original.Body {
		t.Fatal("lost history")
	}
	in.RequestID = uuid.New()
	in.Revision = 3
	in.Body = history[2].Body
	in.Disabled = false
	post(true, in, 200)
	if list(personalRequest{Action: "list"}, 1)[0].Revision != 4 {
		t.Fatal("restore did not append")
	}
}
