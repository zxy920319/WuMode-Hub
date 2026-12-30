package githubapp

import (
	"context"
	"crypto/sha1" // Git object identity, not authentication.
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/url"
	"sort"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/repository"
)

// MemorySource comes from trusted Hub configuration. Resolve the branch once,
// then reuse the returned commit for retries even if the branch moves.
type MemorySource struct {
	RepositoryID int64
	Branch       string
}

type MemoryTree struct {
	app          *App
	id           int64
	base, commit string
	entries      map[string]memoryBlob
}
type memoryBlob struct {
	sha  string
	size int64
}

func (s *MemoryTree) Commit() string { return s.commit }
func (s *MemoryTree) Paths() []string {
	paths := make([]string, 0, len(s.entries))
	for name := range s.entries {
		paths = append(paths, name)
	}
	sort.Strings(paths)
	return paths
}
func (s *MemoryTree) BlobSize(name string) (int64, bool) {
	entry, ok := s.entries[name]
	return entry.size, ok
}
func (s *MemoryTree) BlobID(name string) (string, bool) {
	entry, ok := s.entries[name]
	return entry.sha, ok
}

func (a *App) MemoryTip(ctx context.Context, source MemorySource) (string, error) {
	if !repository.ValidBranch(source.Branch) {
		return "", ErrInvalid
	}
	remote, err := a.Repository(ctx, source.RepositoryID)
	if err != nil {
		return "", err
	}
	var ref struct {
		Ref    string
		Object struct{ Type, SHA string }
	}
	if err = a.get(ctx, remote.ID, "repos/"+remote.FullName+"/git/ref/heads/"+url.PathEscape(source.Branch), &ref); err != nil {
		return "", err
	}
	if ref.Ref != "refs/heads/"+source.Branch || ref.Object.Type != "commit" || !validSHA(ref.Object.SHA) {
		return "", ErrInvalid
	}
	return ref.Object.SHA, nil
}

// OpenMemoryTree takes an internal pinned commit, never a caller-provided path.
// Fail closed on truncated trees. Callers must not publish incomplete snapshots.
func (a *App) OpenMemoryTree(ctx context.Context, id int64, commit string) (*MemoryTree, error) {
	return a.openTree(ctx, id, commit, true)
}

// DocumentPaths exposes names only at a server-resolved integration commit.
func (a *App) DocumentPaths(ctx context.Context, source MemorySource) (string, []string, error) {
	sha, err := a.MemoryTip(ctx, source)
	if err != nil {
		return "", nil, err
	}
	tree, err := a.openTree(ctx, source.RepositoryID, sha, false)
	if err != nil {
		return "", nil, err
	}
	return sha, tree.Paths(), nil
}

func (a *App) openTree(ctx context.Context, id int64, commit string, memory bool) (*MemoryTree, error) {
	if !validSHA(commit) {
		return nil, ErrInvalid
	}
	remote, err := a.Repository(ctx, id)
	if err != nil {
		return nil, err
	}
	base := "repos/" + remote.FullName + "/git/"
	var revision struct {
		SHA  string
		Tree struct{ SHA string }
	}
	if err = a.get(ctx, id, base+"commits/"+commit, &revision); err != nil {
		return nil, err
	}
	if revision.SHA != commit || !validSHA(revision.Tree.SHA) {
		return nil, ErrInvalid
	}
	var tree struct {
		SHA       string
		Truncated *bool
		Tree      []struct {
			Path, Mode, Type, SHA string
			Size                  *int64
		}
	}
	if err = a.get(ctx, id, base+"trees/"+revision.Tree.SHA+"?recursive=1", &tree); err != nil {
		return nil, err
	}
	if tree.SHA != revision.Tree.SHA || tree.Truncated == nil || *tree.Truncated || tree.Tree == nil {
		return nil, ErrInvalid
	}
	s := &MemoryTree{a, id, base, commit, make(map[string]memoryBlob)}
	for _, item := range tree.Tree {
		name := item.Path
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\\x00") {
			return nil, ErrInvalid
		}
		if !memory && name != "cmd/core/hub.css" && !strings.HasSuffix(strings.ToLower(name), ".md") {
			continue
		}
		if memory && name != "registry/projects.yaml" && name != "registry/spaces.yaml" && !(strings.HasPrefix(name, "data/") && strings.HasSuffix(name, ".md")) {
			continue
		}
		if item.Mode == "120000" || item.Mode == "160000" || item.Mode == "040000" {
			continue
		}
		if item.Type != "blob" || (item.Mode != "100644" && item.Mode != "100755") || !validSHA(item.SHA) || item.Size == nil || *item.Size < 0 {
			return nil, ErrInvalid
		}
		if _, exists := s.entries[name]; exists {
			return nil, ErrInvalid
		}
		s.entries[name] = memoryBlob{item.SHA, *item.Size}
	}
	if !memory {
		return s, nil
	}
	for _, name := range []string{"registry/projects.yaml", "registry/spaces.yaml"} {
		if _, ok := s.entries[name]; !ok {
			return nil, ErrInvalid
		}
	}
	return s, nil
}

// Read fetches only a regular file in this manifest. Bound allocations using
// the advertised size before issuing a blob request on a small Hub.
func (s *MemoryTree) Read(ctx context.Context, name string, maxBytes int64) ([]byte, error) {
	entry, ok := s.entries[name]
	if !ok || entry.size > maxBytes {
		return nil, ErrInvalid
	}
	var blob struct {
		SHA, Encoding string
		Content       *string
		Size          *int64
	}
	if err := s.app.get(ctx, s.id, s.base+"blobs/"+entry.sha, &blob); err != nil {
		return nil, err
	}
	if blob.SHA != entry.sha || blob.Encoding != "base64" || blob.Content == nil || blob.Size == nil || *blob.Size != entry.size {
		return nil, ErrInvalid
	}
	data, err := base64.StdEncoding.DecodeString(*blob.Content)
	if err != nil || int64(len(data)) != entry.size {
		return nil, ErrInvalid
	}
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	if fmt.Sprintf("%x", h.Sum(nil)) != entry.sha {
		return nil, ErrInvalid
	}
	return data, nil
}

func (a *App) ConfigureMemory(id int64, branch string) (*MemorySource, error) {
	if a == nil || !a.selected[id] {
		return nil, ErrDenied
	}
	if !repository.ValidBranch(branch) {
		return nil, ErrInvalid
	}
	return &MemorySource{RepositoryID: id, Branch: branch}, nil
}
