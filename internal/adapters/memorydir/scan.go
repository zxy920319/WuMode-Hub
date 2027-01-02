// Package memorydir captures bounded, immutable inputs from a mounted library.
package memorydir

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

type Snapshot struct {
	version string
	paths   []string
	files   map[string][]byte
	hashes  map[string]string
}

func (s *Snapshot) Commit() string                    { return s.version }
func (s *Snapshot) Paths() []string                   { return slices.Clone(s.paths) }
func (s *Snapshot) BlobID(name string) (string, bool) { h, ok := s.hashes[name]; return h, ok }
func (s *Snapshot) BlobSize(name string) (int64, bool) {
	b, ok := s.files[name]
	return int64(len(b)), ok
}
func (s *Snapshot) Read(ctx context.Context, name string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b, ok := s.files[name]
	if !ok {
		return nil, fmt.Errorf("%s: restore missing library file: %w", name, fs.ErrNotExist)
	}
	if int64(len(b)) > limit {
		return nil, knowledge.ErrCorpusBudget
	}
	return bytes.Clone(b), nil
}

// Project attachments participate in the version and recovery protocol but
// never enter the text corpus.
func Attachment(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".pdf", ".txt", ".csv", ".bin":
		return true
	}
	return false
}
func Scan(ctx context.Context, dir string) (*Snapshot, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || filepath.Dir(dir) == dir {
		return nil, fmt.Errorf("configure an absolute library subdirectory")
	}
	// Windows short names and case normalization can change the spelling
	// of a real directory. Inspect each component without following links.
	for current := dir; ; current = filepath.Dir(current) {
		info, e := os.Lstat(current)
		if e != nil || !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("restore library mount and remove root links")
		}
		if current == filepath.Dir(current) {
			break
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	s := &Snapshot{files: map[string][]byte{}, hashes: map[string]string{}}
	left := knowledge.CorpusLimit
	for _, base := range []string{"registry", "data"} {
		err = fs.WalkDir(root.FS(), base, func(name string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return fmt.Errorf("%s: restore readable directory: %w", name, walkErr)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "~") {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 || strings.Contains(name, "\\") || name == base && !d.IsDir() {
				return fmt.Errorf("%s: replace links or invalid paths with regular library entries", name)
			}
			if d.IsDir() {
				return nil
			}
			if name != "registry/projects.yaml" && name != "registry/spaces.yaml" && !(strings.HasPrefix(name, "data/projects/") && Attachment(name)) && !(base == "data" && strings.HasSuffix(name, ".md") && path.Base(name) != "index.md") {
				return nil
			}
			if base == "data" && !strings.HasPrefix(name, "data/projects/") && !strings.HasPrefix(name, "data/spaces/") && !strings.HasPrefix(name, "data/global/") {
				return fmt.Errorf("%s: move document under a registered project, space or global scope", name)
			}
			info, e := d.Info()
			if e != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("%s: expected regular file", name)
			}
			if info.Size() > left || len(s.paths) >= 65536 {
				return knowledge.ErrCorpusBudget
			}
			f, e := root.Open(filepath.FromSlash(name))
			if e != nil {
				return e
			}
			defer f.Close()
			opened, e := f.Stat()
			if e != nil || !os.SameFile(info, opened) {
				return fmt.Errorf("%s: changed during scan, retry", name)
			}
			b, e := io.ReadAll(io.LimitReader(f, left+1))
			if e != nil {
				return e
			}
			left -= int64(len(b))
			if left < 0 {
				return knowledge.ErrCorpusBudget
			}
			s.paths = append(s.paths, name)
			s.files[name] = b
			s.hashes[name] = fmt.Sprintf("%x", sha256.Sum256(b))
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"registry/projects.yaml", "registry/spaces.yaml"} {
		if _, ok := s.files[name]; !ok {
			return nil, fmt.Errorf("%s: restore required registry", name)
		}
	}
	s.seal()
	return s, nil
}
