package githubapp

import (
	"context"
	"fmt"
	"io/fs"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// DocumentProbe identifies the existing branch or PR. This path never
// creates or updates a ref, even when the previous response was lost.
type DocumentProbe struct {
	Binding uint64 `json:"binding_revision"`
	Branch  string `json:"branch"`
	Base    string `json:"base"`
	Head    string `json:"head"`
	Path    string `json:"path"`
	Number  int64  `json:"number,omitempty"`
}
type DocumentReceipt struct {
	State    string   `json:"state"`
	Tip      string   `json:"tip"`
	Path     string   `json:"path"`
	URL      string   `json:"url,omitempty"`
	Merge    string   `json:"merge,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

func (a *App) DocumentChange(ctx context.Context, b repository.Binding, tip string, q DocumentProbe) (DocumentReceipt, error) {
	var zero DocumentReceipt
	if !a.Selected(b.Remote.ID) || b.Revision != q.Binding || !validSHA(tip) || !validSHA(q.Head) || !validSHA(q.Base) || q.Number < 0 || !repository.ValidBranch(q.Branch) || q.Branch == b.Branch || !fs.ValidPath(q.Path) || strings.ContainsAny(q.Path, "\\\x00") || !strings.HasSuffix(strings.ToLower(q.Path), ".md") {
		return zero, ErrInvalid
	}
	r := repoReader{ctx: ctx, app: a, remote: b.Remote}
	receipt := DocumentReceipt{State: "candidate", Tip: tip, Path: q.Path}
	head, err := a.openTree(ctx, b.Remote.ID, q.Head, false)
	if err != nil {
		return zero, err
	}
	blob, ok := head.BlobID(q.Path)
	if !ok {
		return zero, ErrInvalid
	}
	if q.Number == 0 {
		ref, err := r.branchHead(q.Branch)
		if err != nil || ref != q.Head {
			return zero, ErrInvalid
		}
		if tip != q.Base {
			receipt.State = "base_changed"
		}
	} else {
		src := PRSource{Remote: b.Remote, Number: q.Number}
		p, err := r.pull(q.Number)
		if err != nil || p.Base.Ref != b.Branch || p.Head.Ref != q.Branch || p.Head.Repo.ID != b.Remote.ID || p.Head.SHA != q.Head {
			return zero, ErrInvalid
		}
		receipt.URL = src.URL()
		paths, err := r.documentChanges(q.Number)
		if err != nil || !paths[q.Path] {
			return zero, ErrInvalid
		}
		const dir = "AI-Collaboration-Board-Docs/"
		if paths[dir+"FULL-SPEC.md"] {
			upstream := false
			for name := range paths {
				if strings.HasPrefix(name, dir) && name != dir+"FULL-SPEC.md" && strings.HasSuffix(name, ".md") {
					upstream = true
				}
			}
			if !upstream {
				receipt.Warnings = append(receipt.Warnings, "check_upstream")
			}
		}
		switch {
		case p.Merged:
			if err = r.ancestor(p.SHA, tip); err != nil {
				return zero, err
			}
			receipt.State, receipt.Merge = "merged_changed", p.SHA
			live, err := a.openTree(ctx, b.Remote.ID, tip, false)
			if err != nil {
				return zero, err
			}
			if current, ok := live.BlobID(q.Path); ok && current == blob {
				receipt.State = "visible"
			}
		case p.State == "closed":
			receipt.State = "closed"
		case tip != q.Base:
			receipt.State = "base_changed"
		default:
			receipt.State = "pending"
		}
		now, err := r.pull(q.Number)
		if err != nil || now.ID != p.ID || !now.Updated.Equal(p.Updated) || now.Base != p.Base || now.Head != p.Head || now.Merged != p.Merged || now.State != p.State || now.SHA != p.SHA {
			return zero, ErrInvalid
		}
	}
	if live, err := r.branchHead(b.Branch); err != nil || live != tip {
		return zero, ErrInvalid
	}
	return receipt, nil
}

func (r repoReader) documentChanges(n int64) (map[string]bool, error) {
	paths := map[string]bool{}
	// Never infer completeness at the provider's 3000-file cutoff.
	for page := 1; page <= 30; page++ {
		var files []struct{ Filename, Status string }
		if err := r.get("files", fmt.Sprintf("/pulls/%d/files?per_page=100&page=%d", n, page), &files); err != nil {
			return nil, err
		}
		if files == nil || len(files) > 100 {
			return nil, ErrInvalid
		}
		for _, f := range files {
			if !fs.ValidPath(f.Filename) {
				return nil, ErrInvalid
			}
			if f.Status == "modified" || f.Status == "added" || f.Status == "renamed" {
				paths[f.Filename] = true
			}
		}
		if len(files) < 100 {
			return paths, nil
		}
	}
	return nil, ErrInvalid
}
