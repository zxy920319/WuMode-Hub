package memorydir

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

var ErrConflict = errors.New("directory changed")

type Change struct {
	Path, Temp, Before, After string
}
type Intent struct {
	Base, Target string
	Changes      []Change
}

func (s *Snapshot) seal() {
	slices.Sort(s.paths)
	h := sha256.New()
	for _, name := range s.paths {
		fmt.Fprintf(h, "%s\x00%s\n", name, s.hashes[name])
	}
	s.version = fmt.Sprintf("dir:%x", h.Sum(nil))
}

// A nil value removes a file. Empty but non-nil bytes create an empty file.
func (s *Snapshot) Candidate(files map[string][]byte) (*Snapshot, error) {
	next := &Snapshot{files: maps.Clone(s.files), hashes: maps.Clone(s.hashes)}
	for name, data := range files {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || !filepath.IsLocal(filepath.FromSlash(name)) {
			return nil, fs.ErrInvalid
		}
		for _, part := range strings.Split(name, "/") {
			if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "~") {
				return nil, fs.ErrInvalid
			}
		}
		if data == nil {
			delete(next.files, name)
			delete(next.hashes, name)
			continue
		}
		next.files[name] = slices.Clone(data)
		next.hashes[name] = fmt.Sprintf("%x", sha256.Sum256(data))
	}
	left := int64(knowledge.CorpusLimit)
	for _, b := range next.files {
		left -= int64(len(b))
		if left < 0 {
			return nil, knowledge.ErrCorpusBudget
		}
	}
	next.paths = slices.Collect(maps.Keys(next.files))
	if len(next.paths) > 65536 {
		return nil, knowledge.ErrCorpusBudget
	}
	next.seal()
	if _, err := knowledge.MeasureInput(next); err != nil {
		return nil, err
	}
	return next, nil
}

func (s *Snapshot) Stage(dir string, next *Snapshot) (Intent, error) {
	plan := Intent{Base: s.version, Target: next.version}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Intent{}, err
	}
	defer root.Close()
	ok := false
	defer func() {
		if !ok {
			for _, c := range plan.Changes {
				if c.Temp != "" {
					_ = root.Remove(c.Temp)
				}
			}
		}
	}()
	// Stage additions before retirements so interruption cannot lose a moved note.
	for _, name := range next.paths {
		if s.hashes[name] == "" {
			if _, e := root.Lstat(name); e == nil {
				return Intent{}, ErrConflict
			} else if !errors.Is(e, fs.ErrNotExist) {
				return Intent{}, e
			}
		}
		if s.hashes[name] == next.hashes[name] {
			continue
		}
		folder := path.Dir(name)
		if err = root.MkdirAll(folder, 0700); err != nil {
			return Intent{}, err
		}
		temp := path.Join(folder, ".wumode-"+uuid.NewString())
		f, e := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return Intent{}, e
		}
		plan.Changes = append(plan.Changes, Change{name, temp, s.hashes[name], next.hashes[name]})
		_, e = f.Write(next.files[name])
		if e == nil {
			e = f.Sync()
		}
		if closeErr := f.Close(); e == nil {
			e = closeErr
		}
		if e != nil {
			return Intent{}, e
		}
	}
	for _, name := range s.paths {
		if next.hashes[name] == "" {
			plan.Changes = append(plan.Changes, Change{Path: name, Before: s.hashes[name]})
		}
	}
	if len(plan.Changes) == 0 {
		return Intent{}, ErrConflict
	}
	ok = true
	return plan, nil
}

// Resume only if the entire observed tree is a combination of this intent's
// expected and completed entries. External changes preserve all staged bytes.
func (p Intent) Apply(ctx context.Context, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, c := range p.Changes {
		tree, e := Scan(ctx, dir)
		if e != nil {
			return e
		}

		projected := maps.Clone(tree.hashes)
		for _, change := range p.Changes {
			if tree.hashes[change.Path] != change.After && tree.hashes[change.Path] != change.Before {
				return ErrConflict
			}
			if change.After == "" {
				delete(projected, change.Path)
			} else {
				projected[change.Path] = change.After
			}
		}
		final := Snapshot{hashes: projected, paths: slices.Collect(maps.Keys(projected))}
		final.seal()
		if final.version != p.Target {
			return ErrConflict
		}
		if tree.hashes[c.Path] == c.After {
			continue
		}
		if c.After == "" {
			if e = root.Remove(c.Path); e != nil {
				return e
			}
			continue
		}
		info, e := root.Lstat(c.Temp)
		if e != nil || !info.Mode().IsRegular() || info.Size() > knowledge.CorpusLimit {
			return ErrConflict
		}
		b, e := root.ReadFile(c.Temp)
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != c.After {
			return ErrConflict
		}
		if c.Before == "" {
			if e = root.Link(c.Temp, c.Path); e != nil {
				return e
			}
			if e = root.Remove(c.Temp); e != nil {
				return e
			}
		} else if e = root.Rename(c.Temp, c.Path); e != nil {
			return e
		}
	}
	tree, err := Scan(ctx, dir)
	if err != nil {
		return err
	}
	if tree.version != p.Target {
		return ErrConflict
	}
	return nil
}
