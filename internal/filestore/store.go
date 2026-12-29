// Package filestore keeps immutable objects on an explicitly identified volume.
package filestore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/google/uuid"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

const Limit = 8 << 20

type Store struct{ Root, Volume string }
type Key struct{ Project, File, Version uuid.UUID }

var (
	Offline  = errors.New("volume_unavailable")
	ReadOnly = errors.New("volume_not_writable")
	Full     = errors.New("volume_full")
	Corrupt  = errors.New("digest_mismatch")
	TooLarge = errors.New("size_limit")
)

func Digest(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func classify(e error) error {
	if errors.Is(e, syscall.ENOSPC) {
		return Full
	}
	if errors.Is(e, syscall.EROFS) || errors.Is(e, os.ErrPermission) {
		return ReadOnly
	}
	return Offline
}
func (s Store) root() (*os.Root, error) {
	if !filepath.IsAbs(s.Root) || s.Volume == "" {
		return nil, Offline
	}
	st, e := os.Lstat(s.Root)
	if e != nil || !st.IsDir() {
		return nil, Offline
	}
	r, e := os.OpenRoot(s.Root)
	if e != nil {
		return nil, Offline
	}
	markerName := ".wumode-volume"
	if !regular(r, markerName) {
		markerName = ".witchup-volume"
	}
	if !regular(r, markerName) {
		r.Close()
		return nil, Offline
	}
	marker, e := r.ReadFile(markerName)
	if e != nil || strings.TrimSpace(string(marker)) != s.Volume {
		r.Close()
		return nil, Offline
	}
	return r, nil
}

func (s Store) open(k Key, create bool) (*os.Root, error) {
	if k.Project == uuid.Nil || k.File == uuid.Nil || k.Version == uuid.Nil {
		return nil, Offline
	}
	r, e := s.root()
	if e != nil {
		return nil, e
	}
	for _, part := range []string{"projects", k.Project.String(), k.File.String(), k.Version.String()} {
		if create {
			if e = r.Mkdir(part, 0700); e != nil && !errors.Is(e, os.ErrExist) {
				r.Close()
				return nil, classify(e)
			}
		}
		info, e := r.Lstat(part)
		if e != nil || !info.IsDir() {
			r.Close()
			return nil, Offline
		}
		child, e := r.OpenRoot(part)
		r.Close()
		if e != nil {
			return nil, Offline
		}
		r = child
	}
	return r, nil
}
func regular(r *os.Root, name string) bool {
	info, e := r.Lstat(name)
	return e == nil && info.Mode().IsRegular()
}
func read(r *os.Root, name, hash string) ([]byte, error) {
	if !regular(r, name) {
		return nil, Offline
	}
	f, e := r.Open(name)
	if e != nil {
		return nil, Offline
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, Limit+1))
	if e != nil {
		return nil, Offline
	}
	if len(data) > Limit || Digest(data) != hash {
		return nil, Corrupt
	}
	return data, nil
}
func (s Store) Get(k Key, hash string) ([]byte, error) {
	r, e := s.open(k, false)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	return read(r, "content", hash)
}

// The caller serializes each file under a DB lock. A retry can adopt an
// already renamed object only after re-reading and verifying its digest.
func (s Store) Put(k Key, data []byte, hash string) error {
	if len(data) > Limit {
		return TooLarge
	}
	if Digest(data) != hash {
		return Corrupt
	}
	return s.Write(k, bytes.NewReader(data), hash)
}
func (s Store) Write(k Key, src io.Reader, hash string) error {
	r, e := s.open(k, true)
	if e != nil {
		return e
	}
	defer r.Close()
	if _, e = r.Lstat("content"); e == nil {
		_, e = read(r, "content", hash)
		return e
	} else if !errors.Is(e, os.ErrNotExist) {
		return classify(e)
	}
	name := ".pending-" + uuid.NewString()
	f, e := r.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return classify(e)
	}
	defer r.Remove(name)
	n, e := io.Copy(f, io.LimitReader(src, Limit+1))
	if n > Limit {
		f.Close()
		return TooLarge
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return classify(e)
	}
	if _, e = read(r, name, hash); e != nil {
		return e
	}
	if e = r.Rename(name, "content"); e != nil {
		return classify(e)
	}
	return nil
}
func (k Key) Relative() string {
	return path.Join("projects", k.Project.String(), k.File.String(), k.Version.String(), "content")
}

// Quarantine only while the caller holds the project lock and has checked
// absence in the catalog. Keep bytes for manual reconciliation.
func (s Store) Quarantine(k Key, known func(Key) (bool, error)) error {
	r, e := s.open(k, false)
	if e != nil {
		return e
	}
	defer r.Close()
	exists, e := known(k)
	if e != nil {
		return e
	}
	dir, e := r.Open(".")
	if e != nil {
		return Offline
	}
	defer dir.Close()
	names, e := dir.Readdirnames(-1)
	if e != nil {
		return Offline
	}
	for _, name := range names {
		if (!exists && name == "content" || strings.HasPrefix(name, ".pending-")) && regular(r, name) {
			if e = r.Rename(name, ".orphan-"+uuid.NewString()); e != nil {
				return classify(e)
			}
		}
	}
	return nil
}
