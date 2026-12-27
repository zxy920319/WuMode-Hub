package contextpack

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestSyntheticBaseline(t *testing.T) {
	var controls []struct {
		Key, Legacy            string
		Facts, Answers, Forbid []string
	}
	var cases []struct {
		ID            string
		Input, Expect map[string]any
	}
	for name, dst := range map[string]any{"handoff": &controls, "cases": &cases} {
		raw, err := os.ReadFile(filepath.Join("testdata", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		for _, lure := range []string{"ONLY_PROJECT_Q", "PRIVATE_SESSION_CANARY", "DEVICE_TOKEN_CANARY"} {
			if bytes.Contains(raw, []byte(lure)) {
				t.Fatal("canary leaked")
			}
		}
		if regexp.MustCompile(`(?i)(bearer[ ]|[a-z]:\\\\|/users/|/home/|https?://|native_id|session_id|device_id)`).Match(raw) {
			t.Fatal("sensitive fixture", name)
		}
		if err = json.Unmarshal(raw, dst); err != nil {
			t.Fatal(err)
		}
	}
	if len(controls) != 3 || len(cases) != 20 {
		t.Fatal("missing controls")
	}
	for _, c := range controls {
		if len(c.Answers) != 7 || len(c.Facts) == 0 || len(c.Forbid) == 0 || c.Legacy == "" {
			t.Fatal(c.Key)
		}
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.ID] || c.Input == nil || c.Expect["status"] == nil {
			t.Fatal(c.ID)
		}
		seen[c.ID] = true
	}
}
