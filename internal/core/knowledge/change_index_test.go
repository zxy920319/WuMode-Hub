package knowledge

import (
	"strings"
	"testing"
	"time"
)

func TestBatchChangeIndex(t *testing.T) {
	tree := sample()
	r, err := ReadRegistry([]byte(tree["registry/projects.yaml"]), []byte(tree["registry/spaces.yaml"]), func(id string) bool { return id == demoID })
	if err != nil {
		t.Fatal(err)
	}
	when, _ := time.Parse(time.RFC3339, "2026-01-03T00:59:00+01:00")
	c := ChangeIndex{RepositoryID: 4242, Repository: "example/demo", Number: 17, Target: "main", Merged: when, SHA: strings.Repeat("b", 40), URL: "https://github.com/example/demo/pull/17", Summary: ChangeSummary("feat(x): 搜索无结果时提示修改关键词")}
	name, raw, err := r.MergeChangeIndex(demoID, "# Manual annotation\n", []ChangeIndex{c, c})
	if err != nil || name != logName || raw != "# Manual annotation\n"+logEntry+"\n" {
		t.Fatal("line", err, raw)
	}
	c.Repository = "example/renamed"
	c.URL = "https://github.com/example/renamed/pull/17"
	_, again, err := r.MergeChangeIndex(demoID, raw, []ChangeIndex{c})
	if err != nil || again != raw {
		t.Fatal("rename")
	}
	c.RepositoryID = 123
	c.Repository = "example/second"
	c.URL = "https://github.com/example/second/pull/17"
	c.Merged = when.Add(time.Hour)
	_, both, err := r.MergeChangeIndex(demoID, raw, []ChangeIndex{c})
	if err != nil || strings.Count(both, "change:github-") != 2 || strings.Index(both, "github-123") > strings.Index(both, "github-4242") {
		t.Fatal("cross repo", err)
	}
	tree[name] = both
	corpus, err := LoadCorpus(t.Context(), tree, func(id string) bool { return id == demoID }, 1<<20)
	if err != nil || corpus.Documents[c.Key()].Title != c.Summary {
		t.Fatal("corpus", err)
	}
	c.Target = "other"
	if _, _, err = r.MergeChangeIndex(demoID, raw, []ChangeIndex{c}); err == nil {
		t.Fatal("branch mismatch")
	}
}
