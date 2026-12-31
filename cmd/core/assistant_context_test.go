package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestContextModeBoundaries(t *testing.T) {
	for _, action := range []string{"review", "develop"} {
		in := assistantInput{Action: action}
		if validAssistantContextFields(in, false) {
			t.Fatal("missing mode accepted", action)
		}
		in.ContextMode = "snapshot"
		if !validAssistantContextFields(in, false) {
			t.Fatal("snapshot rejected", action)
		}
		in.CleanBrief = "must stay private"
		if validAssistantContextFields(in, false) {
			t.Fatal("brief mixed with snapshot", action)
		}
	}
	for _, raw := range []string{`null`, `""`, `"Normal"`, `"custom"`, `42`} {
		var in assistantInput
		if json.Unmarshal([]byte(`{"context_mode":`+raw+`}`), &in) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	project, ticket := uuid.New(), uuid.New()
	modes := map[string]string{"develop.codex.normal": "v1", "develop.codex.native": "v1", "review.codex.clean": "v1"}
	current := db.RemoteContextRow{SnapshotID: uuid.New(), RowVersion: 3, State: "todo", CanonicalJson: `{"ticket":{"title":"Private title","definition":{"goal":"Export report","description":"Private details"}},"instruction":{"revision":2,"body":"Project policy"}}`}
	clean, text, err := buildContext("clean", "review", "codex", "Neutral brief", modes, project, ticket, current)
	if err != nil || text != "Neutral brief" || clean.Compiled {
		t.Fatal("clean projection")
	}
	if _, _, err := buildContext("clean", "develop", "codex", "Neutral brief", modes, project, ticket, current); err == nil {
		t.Fatal("clean development")
	}
	native, text, err := buildContext("native", "develop", "codex", "", modes, project, ticket, current)
	if err != nil || text != "Export report" || native.Compiled {
		t.Fatal("native preload")
	}
	normal, text, err := buildContext("normal", "develop", "codex", "", modes, project, ticket, current)
	if err != nil || !normal.Compiled || !strings.Contains(text, "Project policy") {
		t.Fatal("normal projection")
	}
	current.RowVersion += 2
	current.State = "in_progress"
	resumed, _, err := buildContext("normal", "develop", "codex", "", modes, project, ticket, current)
	if err != nil || !matchesContext(normal, resumed) {
		t.Fatal("same snapshot cannot resume")
	}
	modes[normal.Key] = "v2"
	if normal.live(assistantInput{ContextProtocol: 1}, modes) {
		t.Fatal("upgraded adapter reused")
	}
	for _, bad := range []string{
		strings.Replace(current.CanonicalJson, "Project policy", strings.Repeat("x", 60000), 1),
		strings.Replace(current.CanonicalJson, "Project policy", "", 1),
		strings.Replace(current.CanonicalJson, `"goal":`, `"spec_ids":["`+uuid.NewString()+`"],"goal":`, 1),
	} {
		current.CanonicalJson = bad
		if _, _, err := buildContext("normal", "develop", "codex", "", modes, project, ticket, current); err == nil {
			t.Fatal("missing or oversized required context")
		}
	}
}
