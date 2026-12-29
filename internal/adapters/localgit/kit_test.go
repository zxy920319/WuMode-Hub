package localgit

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestKitMemory(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "library.git")
	if CheckKit(ctx, dir, false) == nil {
		t.Fatal("missing volume accepted")
	}
	if err := CheckKit(ctx, dir, true); err != nil {
		t.Fatal(err)
	}
	r, err := Open(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	base, err := r.Head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	commit, err := r.Register(ctx, base, ids[:1])
	if err != nil || commit == base {
		t.Fatal("first project", err)
	}
	if err = r.Publish(ctx, base, commit); err != nil {
		t.Fatal(err)
	}
	if err = CheckKit(ctx, dir, true); err != nil {
		t.Fatal(err)
	}
	if tip, e := r.Head(ctx); e != nil || tip != commit {
		t.Fatal("replaced existing main")
	}
	if _, e := r.Register(ctx, commit, ids[1:]); e == nil {
		t.Fatal("accepted foreign project")
	}
	both, e := r.Register(ctx, commit, ids)
	if e != nil || both == commit {
		t.Fatal("second project", e)
	}
	if r.Publish(ctx, base, both) == nil {
		t.Fatal("stale update")
	}
	if again, e := r.Register(ctx, both, ids); e != nil || again != both {
		t.Fatal("not idempotent", e)
	}
	bad := t.TempDir()
	if err = os.WriteFile(filepath.Join(bad, "keep"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if CheckKit(ctx, bad, true) == nil {
		t.Fatal("overwrote unknown directory")
	}
}
