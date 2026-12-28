package main

import (
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMemoryFilterCompatibility(t *testing.T) {
	view := &db.MemoryView{Documents: map[string]knowledge.Document{"note:a": {Type: "note"}, "spec:b": {Type: "spec"}}}
	for _, tc := range []struct {
		types string
		want  int
	}{
		{"", 2}, {`,"types":["future"]`, 0}, {`,"types":["future","note"]`, 1}, {`,"types":["note","note"]`, -1}, {`,"types":[]`, -1},
	} {
		r := httptest.NewRequest("POST", memoryPrefix+"search", strings.NewReader(`{"query":"雨","project_id":"12345678-0000-4000-8000-000000000001"`+tc.types+"}"))
		r.Header.Set("Content-Type", "application/json")
		req, ok := parseMemory(r)
		if ok != (tc.want >= 0) || ok && len(req.allowed(view)) != tc.want {
			t.Errorf("%s: valid=%t", tc.types, ok)
		}
	}
}

func TestMemoryBodyLimit(t *testing.T) {
	for _, route := range []string{"search", "context"} {
		field := "query"
		if route == "context" {
			field = `token_budget":1,"task`
		}
		prefix := `{"project_id":"12345678-0000-4000-8000-000000000001","` + field + `":"雨`
		for _, delta := range []int{-1, 0, 1} {
			body := prefix + strings.Repeat("x", (1<<20)+delta-len(prefix)-2) + `"}`
			r := httptest.NewRequest("POST", memoryPrefix+route, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			if _, ok := parseMemory(r); ok != (delta <= 0) {
				t.Errorf("%s: bytes=%d valid=%t", route, len(body), ok)
			}
		}
	}
}

func TestMemoryDetailedOrigin(t *testing.T) {
	for _, scope := range []string{"project", "repository", "component"} {
		d := knowledge.Document{Scope: scope, ProjectID: "p", RepositoryID: "42", ComponentID: "ui"}
		for _, detail := range []bool{false, true} {
			r := httptest.NewRequest("GET", memoryPrefix+"documents/note:a%2Fb?project_id=12345678-0000-4000-8000-000000000001&snapshot=s", nil)
			if detail {
				r.Header.Set("X-Memory-Origin", "detailed")
			}
			req, ok := parseMemory(r)
			if !ok || req.id != "note:a/b" {
				t.Fatal(req)
			}
			origin := req.memoryFields(d)["origin"].(memoryResult)
			for key, value := range map[string]string{"repository": "42", "component": "ui"} {
				got, has := origin[key+"_id"]
				if has != (detail && scope == key) || has && got != value {
					t.Fatal(origin)
				}
			}
			r.Header.Add("X-Memory-Origin", "invalid")
			if _, ok := parseMemory(r); ok {
				t.Fatal("invalid header")
			}
		}
	}
}

func TestMemoryIDEncoding(t *testing.T) {
	for path, want := range map[string]string{"note:a/b": "", "note:a%252Fb": "note:a%2Fb", "note:%E9%9B%A8": "note:雨", "note:%00": "", "note:%FF": ""} {
		r := httptest.NewRequest("GET", memoryPrefix+"documents/"+path+"?project_id=12345678-0000-4000-8000-000000000001&snapshot=s", nil)
		req, ok := parseMemory(r)
		if ok != (want != "") || ok && req.id != want {
			t.Errorf("%s: %q %t", path, req.id, ok)
		}
	}
}
