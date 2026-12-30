package main

import "testing"

func TestDocumentRouting(t *testing.T) {
	s := pilotSources()
	for _, q := range []string{"共享架构", "https://example.org/api/README.md", "共享品牌色"} {
		for _, item := range s.preview(q).Items {
			if item.Role == "primary" && item.Via == "pull_request" {
				t.Fatal(item)
			}
		}
	}
	if p := s.preview("更新 FULL-SPEC.md 的 PRD"); len(p.Checks) != 2 || len(p.Items) != 2 {
		t.Fatal(p)
	}
	if p := s.preview("README.md"); p.State != "clarify" || len(p.Items) != 3 {
		t.Fatal(p)
	}
	if p := s.preview("更新 api/README.md"); p.State != "preview" || len(p.Items) != 1 || p.Items[0].Path != "api/README.md" {
		t.Fatal(p)
	}
}
