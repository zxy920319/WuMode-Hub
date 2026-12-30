package knowledge

import "testing"

func TestScopedOverride(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		allow, owner, reverse bool
		reason                string
		want                  int
	}{
		{"default", true, true, false, "component build", 1}, {"order", true, true, true, "component build", 1}, {"mandatory", false, true, false, "ignore", 0}, {"unsigned", true, false, false, "owner", 0}, {"no reason", true, true, false, " ", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shared := GuideSource{Project: "other", Document: "first", Revision: 2, Kind: "charter.inherited", OwnerPublished: true, Spaces: []string{"one"}, Guide: &Guide{Rules: []GuidanceRule{{Decision: "build", Scope: "project", Value: "full", Overridable: tc.allow}}}}
			local := GuideSource{Project: "p", Kind: "instruction", OwnerPublished: tc.owner, Guide: &Guide{Rules: []GuidanceRule{{Decision: "build", Scope: "web", Value: "web", OverrideReason: tc.reason}, {Decision: "lint", Scope: "project", Value: "strict"}}}}
			f := Foundations{Project: "p", Sources: []GuideSource{shared, local, {Format: "plain_text"}}}
			if tc.reverse {
				f.Sources[0], f.Sources[1] = f.Sources[1], f.Sources[0]
			}
			f.Resolve()
			if len(f.Review) != 1 || len(f.Overrides) != tc.want || len(f.Conflicts) != 1-tc.want {
				t.Fatal(f)
			}
			if tc.want == 1 && f.Overrides[0].Reason != tc.reason {
				t.Fatal(f)
			}
			if tc.want == 0 && (f.Conflicts[0].Scope != "web" || f.Conflicts[0].Decision != "build") {
				t.Fatal(f)
			}
		})
	}
}
