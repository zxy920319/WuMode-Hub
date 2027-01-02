package memorydir

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var errArchive = errors.New("invalid or inconsistent offline library")

// Include unindexed attachments and registry material. Refuse a partial backup.
func Pack(ctx context.Context, dir, version string, out io.Writer) error {
	s, e := Scan(ctx, dir)
	if e != nil || s.Commit() != version {
		return errArchive
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	tw := tar.NewWriter(out)
	count := 0
	for _, base := range []string{"registry", "data"} {
		e = fs.WalkDir(root.FS(), base, func(name string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if !validEntry(name) {
				return errArchive
			}
			if d.IsDir() {
				return nil
			}
			count++
			info, e := d.Info()
			if e != nil || !info.Mode().IsRegular() || count > 65536 {
				return errArchive
			}
			f, e := root.Open(name)
			if e != nil {
				return e
			}
			defer f.Close()
			if e = tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: info.Size(), Typeflag: tar.TypeReg}); e != nil {
				return e
			}
			if _, e = io.Copy(tw, f); e != nil {
				return e
			}
			return ctx.Err()
		})
		if e != nil {
			return e
		}
	}
	end, e := Scan(ctx, dir)
	if e != nil || end.Commit() != version {
		return errArchive
	}
	return tw.Close()
}
func validEntry(name string) bool {
	if !fs.ValidPath(name) || !filepath.IsLocal(filepath.FromSlash(name)) || strings.ContainsAny(name, "\\:") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasPrefix(part, "~") {
			return false
		}
	}
	return true
}

// Install publishes a complete tree only into an absent location on a stopped,
// private volume. A nil stream means first installation.
func Install(ctx context.Context, dir string, in io.Reader) error {
	if !filepath.IsAbs(dir) {
		return errArchive
	}
	if _, e := os.Lstat(dir); !os.IsNotExist(e) {
		return fs.ErrExist
	}
	tmp, e := os.MkdirTemp(filepath.Dir(dir), ".init-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	for _, base := range []string{"registry", "data"} {
		if e = os.Mkdir(filepath.Join(tmp, base), 0700); e != nil {
			return e
		}
	}
	if in == nil {
		for _, key := range []string{"projects", "spaces"} {
			if e = os.WriteFile(filepath.Join(tmp, "registry", key+".yaml"), []byte(key+": []\n"), 0600); e != nil {
				return e
			}
		}
	} else {
		tr := tar.NewReader(io.LimitReader(in, 128<<20))
		left := int64(128 << 20)
		for n := 0; ; n++ {
			h, e := tr.Next()
			if e == io.EOF {
				break
			}
			if e != nil || n >= 65536 || h.Typeflag != tar.TypeReg || h.Size > left || !validEntry(h.Name) || !(strings.HasPrefix(h.Name, "data/") || strings.HasPrefix(h.Name, "registry/")) {
				return errArchive
			}
			left -= h.Size
			dest := filepath.Join(tmp, filepath.FromSlash(h.Name))
			if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
				return e
			}
			f, e := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			_, copyErr := io.CopyN(f, tr, h.Size)
			e = f.Close()
			if copyErr != nil || e != nil {
				return errArchive
			}
		}
	}
	if _, e = Scan(ctx, tmp); e != nil {
		return e
	}
	return os.Rename(tmp, dir)
}
