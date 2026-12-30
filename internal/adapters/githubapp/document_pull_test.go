package githubapp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

func TestDocumentChange(t *testing.T) {
	b := repository.Binding{Revision: 2, Remote: repository.Remote{ID: 42, FullName: "team/renamed"}, Branch: "main"}
	tip, head, blob := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	q := DocumentProbe{Branch: "work", Head: head, Base: tip, Binding: 2, Path: "AI-Collaboration-Board-Docs/FULL-SPEC.md"}
	p := Pull{ID: 7, Number: 5, State: "open", Updated: time.Now(), URL: "https://github.com/team/renamed/pull/5"}
	p.Base.Ref, p.Base.Repo.ID, p.Base.Repo.FullName = "main", 42, "team/renamed"
	p.Head.Ref, p.Head.Repo.ID, p.Head.SHA = "work", 42, head
	const dir = "/repos/team/renamed"
	live, changed := blob, q.Path
	a, _, _ := fake(t, func(r *http.Request) (*http.Response, error) {
		path := r.URL.Path
		switch path {
		case "/repositories/42":
			return reply(200, repoJSON), nil
		case dir + "/git/ref/heads/main", dir + "/git/ref/heads/work":
			ref := strings.TrimPrefix(path, dir+"/git/ref/heads/")
			return reply(200, fmt.Sprintf(`{"ref":"refs/heads/%s","object":{"type":"commit","sha":"%s"}}`, ref, map[string]string{"main": tip, "work": head}[ref])), nil
		case dir + "/pulls/5":
			data, _ := json.Marshal(p)
			return reply(200, string(data)), nil
		case dir + "/pulls/5/files":
			return reply(200, fmt.Sprintf(`[{"filename":"%s","status":"modified"}]`, changed)), nil
		case dir + "/git/commits/" + head, dir + "/git/commits/" + tip:
			sha := path[len(path)-40:]
			return reply(200, fmt.Sprintf(`{"sha":"%s","tree":{"sha":"%s"}}`, sha, sha)), nil
		case dir + "/git/trees/" + head, dir + "/git/trees/" + tip:
			id := blob
			if strings.HasSuffix(path, tip) {
				id = live
			}
			return reply(200, fmt.Sprintf(`{"sha":"%s","truncated":false,"tree":[{"path":"%s","sha":"%s","type":"blob","size":1,"mode":"100644"}]}`, path[len(path)-40:], q.Path, id)), nil
		}
		t.Fatal(path)
		return nil, nil
	})
	check := func(state string) {
		t.Helper()
		got, err := a.DocumentChange(t.Context(), b, tip, q)
		if (state == "") != (err != nil) || got.State != state {
			t.Fatal(state, got, err)
		}
		if state == "visible" && (got.Merge != tip || len(got.Warnings) != 1 || got.Warnings[0] != "check_upstream") {
			t.Fatal(got)
		}
	}
	check("candidate")
	q.Number = 5
	check("pending")
	check("pending")
	q.Base = blob
	check("base_changed")
	p.State = "closed"
	check("closed")
	p.Merged, p.MergedAt, p.SHA = true, &p.Updated, tip
	check("visible")
	check("visible")
	live = head
	check("merged_changed")
	changed = "elsewhere.md"
	check("")
	changed = q.Path
	p.Base.Ref = "other"
	check("")
	p.Base.Ref = "main"
	q.Binding++
	check("")
}
