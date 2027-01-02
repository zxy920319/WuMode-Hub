package memorydir

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
	"golang.org/x/text/unicode/norm"
)

// Inventory compares raw managed blobs, including files outside the search index.
// Use only with a stopped, private local target.
type Inventory struct {
	Target, Archive string
	Bytes           int64
	Source, Current map[string]string
	Changes         map[string]string
}

func Inspect(ctx context.Context, tree knowledge.Manifest, target string) (Inventory, error) {
	r := Inventory{Target: target, Archive: tree.Commit(), Source: map[string]string{}, Current: map[string]string{}, Changes: map[string]string{}}
	if !filepath.IsAbs(target) || filepath.Clean(target) != target || len(tree.Paths()) > 65536 {
		return r, errArchive
	}
	seen := map[string]bool{}
	for _, name := range tree.Paths() {
		k := strings.ToLower(norm.NFC.String(name))
		if seen[k] || !validEntry(name) || !(strings.HasPrefix(name, "registry/") || strings.HasPrefix(name, "data/")) {
			return r, fmt.Errorf("%s: invalid or ambiguous archive path", name)
		}
		seen[k] = true
		b, e := tree.Read(ctx, name, (128<<20)-r.Bytes)
		if e != nil {
			return r, fmt.Errorf("%s: unreadable or oversized: %w", name, e)
		}
		r.Bytes += int64(len(b))
		r.Source[name] = fmt.Sprintf("%x", sha256.Sum256(b))
		r.Changes[name] = "missing"
	}
	if info, e := os.Lstat(target); e == nil && !info.IsDir() {
		return r, ErrConflict
	} else if os.IsNotExist(e) {
		return r, nil
	}
	e := filepath.WalkDir(target, func(file string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errArchive
		}
		rel, e := filepath.Rel(target, file)
		if e != nil {
			return e
		}
		name := filepath.ToSlash(rel)
		f, e := os.Open(file)
		if e != nil {
			return e
		}
		defer f.Close()
		h := sha256.New()
		if _, e = io.Copy(h, f); e != nil {
			return e
		}
		r.Current[name] = fmt.Sprintf("%x", h.Sum(nil))
		switch {
		case r.Source[name] == "":
			r.Changes[name] = "added"
		case r.Source[name] != r.Current[name]:
			r.Changes[name] = "modified"
		default:
			delete(r.Changes, name)
		}
		return ctx.Err()
	})
	return r, e
}

func Export(ctx context.Context, tree knowledge.Manifest, target string) error {
	r, e := Inspect(ctx, tree, target)
	if e != nil {
		return e
	}
	if len(r.Current) > 0 {
		if len(r.Changes) > 0 {
			return ErrConflict
		}
		_, e = Scan(ctx, target)
		return e
	}
	tmp, e := os.MkdirTemp(filepath.Dir(target), ".export-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	for name := range r.Source {
		b, e := tree.Read(ctx, name, 128<<20)
		if e != nil {
			return e
		}
		file := filepath.Join(tmp, filepath.FromSlash(name))
		if e = os.MkdirAll(filepath.Dir(file), 0700); e != nil {
			return e
		}
		f, e := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, writeErr := f.Write(b)
		e = f.Close()
		if writeErr != nil {
			return writeErr
		}
		if e != nil {
			return e
		}
	}
	if _, e = Scan(ctx, tmp); e != nil {
		return e
	}
	check, e := Inspect(ctx, tree, tmp)
	if e != nil || len(check.Changes) > 0 {
		return errArchive
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if info, statErr := os.Lstat(target); statErr == nil {
		if !info.IsDir() {
			return ErrConflict
		}
		if e = os.Remove(target); e != nil {
			return e
		} // only an empty directory on the stopped volume
	}
	return os.Rename(tmp, target)
}
