package filestore

import (
	"bytes"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestImmutableVolume(t *testing.T) {
	s := Store{t.TempDir(), "test"}
	k := Key{uuid.New(), uuid.New(), uuid.New()}
	data := []byte("first")
	hash := Digest(data)
	if s.Put(k, data, hash) != Offline {
		t.Fatal("unmounted")
	}
	marker := filepath.Join(s.Root, ".wumode-volume")
	if e := os.WriteFile(marker, []byte("test"), 0600); e != nil {
		t.Fatal(e)
	}
	if s.Put(k, data, "bad") != Corrupt || s.Put(k, data, hash) != nil || s.Put(k, data, hash) != nil {
		t.Fatal("immutable upload")
	}
	if s.Put(k, nil, Digest(nil)) != Corrupt {
		t.Fatal("overwritten")
	}
	other := k
	other.Project = uuid.New()
	if _, e := s.Get(other, hash); e == nil {
		t.Fatal("wrong project")
	}
	if e := s.Put(other, nil, Digest(nil)); e != nil {
		t.Fatal(e)
	}
	if classify(syscall.EROFS) != ReadOnly || classify(syscall.ENOSPC) != Full {
		t.Fatal("diagnostics")
	}
	if s.Put(k, make([]byte, Limit+1), "") != TooLarge {
		t.Fatal("limit")
	}
	if e := s.Quarantine(other, func(Key) (bool, error) { return false, nil }); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Get(other, Digest(nil)); e != Offline {
		t.Fatal("orphan still served")
	}
	backup := Store{t.TempDir(), "test"}
	if e := os.CopyFS(backup.Root, os.DirFS(s.Root)); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(marker, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Get(k, hash); e != Offline {
		t.Fatal("changed volume")
	}
	got, e := backup.Get(k, hash)
	if e != nil || !bytes.Equal(got, data) {
		t.Fatal("restore", e)
	}
	if e := os.WriteFile(filepath.Join(backup.Root, k.Relative()), nil, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := backup.Get(k, hash); e != Corrupt {
		t.Fatal("tamper")
	}
}
func TestRejectLink(t *testing.T) {
	s := Store{t.TempDir(), "test"}
	if e := os.WriteFile(filepath.Join(s.Root, ".wumode-volume"), []byte("test"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(t.TempDir(), filepath.Join(s.Root, "projects")); e != nil {
		t.Skip(e)
	}
	if s.Put(Key{uuid.New(), uuid.New(), uuid.New()}, nil, Digest(nil)) != Offline {
		t.Fatal("escape")
	}
}
