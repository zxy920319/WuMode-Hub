package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
	"github.com/zxy920319/WuMode-Hub/internal/core/knowledge"
)

type acceptanceTree map[string][]byte

func (acceptanceTree) Commit() string { return "1d4665e9a9c7a93c87a54bfe35ebc7e13f8b1ffc" }
func (a acceptanceTree) Paths() []string {
	var out []string
	for k := range a {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
func (a acceptanceTree) BlobID(k string) (string, bool) {
	b, ok := a[k]
	return fmt.Sprintf("%x", sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(b))), b...))), ok
}
func (a acceptanceTree) Read(_ context.Context, k string, limit int64) ([]byte, error) {
	b, ok := a[k]
	if !ok || int64(len(b)) > limit {
		return nil, fs.ErrInvalid
	}
	return b, nil
}

func TestMemoryClientPackageRequiresDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "cmd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd", "wumode"), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := memoryClientPackage(root); err == nil {
		t.Fatal("accepted cmd/wumode as a file")
	}
	if err := os.Remove(filepath.Join(root, "cmd", "wumode")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "cmd", "wumode"), 0700); err != nil {
		t.Fatal(err)
	}
	pkg, err := memoryClientPackage(root)
	if err != nil || pkg != "./cmd/wumode" {
		t.Fatalf("%s %v", pkg, err)
	}
}

func clientCmdDir(root, name string) bool {
	info, err := os.Stat(filepath.Join(root, "cmd", name))
	return err == nil && info.IsDir()
}

func memoryClientPackage(root string) (string, error) {
	if clientCmdDir(root, "wumode") {
		return "./cmd/wumode", nil
	}
	return "", fmt.Errorf("client root must contain cmd/wumode")
}

func memoryClientRoot() (string, string, error) {
	root := os.Getenv("WUMODE_TEST_CLIENT_ROOT")
	if root == "" {
		return "", "", fmt.Errorf("WUMODE_TEST_CLIENT_ROOT is required")
	}
	if !filepath.IsAbs(root) {
		return "", "", fmt.Errorf("WUMODE_TEST_CLIENT_ROOT must be an absolute path")
	}
	pkg, err := memoryClientPackage(root)
	if err != nil {
		return "", "", err
	}
	return root, pkg, nil
}

// Opt-in isolated database test. Only disposable fixture credentials travel
// over the child's stdin. Never write the grant bundle or query data to logs.
func testMemoryArchive(t *testing.T, h *ownerServer, p uuid.UUID, b db.DeviceBundle, dir string) {
	ctx := t.Context()
	client := filepath.Join(t.TempDir(), "client.test")
	root, pkg, err := memoryClientRoot()
	if err != nil {
		t.Fatal(err)
	}
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", client, pkg)
	build.Dir = root
	if err := build.Run(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(h)
	oldHost, oldOrigin := h.host, h.origin
	defer func() { h.host, h.origin = oldHost, oldOrigin }()
	h.host = server.Listener.Addr().String()
	h.origin = "https://" + h.host
	server.StartTLS()
	defer server.Close()
	run := func(stage string) {
		data, _ := json.Marshal(map[string]any{"Origin": server.URL, "Project": p, "Native": b.Device.String(), "Token": b.Memory[p], "Hub": b.Hub[p], "Stage": stage, "Commit": acceptanceTree{}.Commit(), "Roots": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})})
		cmd := exec.CommandContext(ctx, client, "-test.run=^TestMemoryFixtureCLI$", "-test.v")
		cmd.Env = append(os.Environ(), "MI_CHILD=1")
		cmd.Stdin = bytes.NewReader(data)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal("MI18 CLI", stage, err)
		}
		found := false
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "MI18 ") {
				found = true
				t.Log(line)
			}
		}
		if !found {
			t.Fatal("MI18 missing client result")
		}
	}
	index := h.store.MemoryIndex(42, "main")
	tree := acceptanceTree{}
	target, err := index.Target(ctx, tree.Commit())
	if err != nil {
		t.Fatal(err)
	}
	run("unavailable")
	runtime.GC()
	before := h.store.Pool.Stat().TotalConns()
	var start runtime.MemStats
	runtime.ReadMemStats(&start)
	stop, done := make(chan struct{}), make(chan struct{})
	var peakHeap uint64
	var peakPool int32
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				var sample runtime.MemStats
				runtime.ReadMemStats(&sample)
				peakHeap = max(peakHeap, sample.HeapAlloc)
				peakPool = max(peakPool, h.store.Pool.Stat().TotalConns())
			}
		}
	}()
	defer func() {
		close(stop)
		<-done
		t.Logf("MI18 sampled heap delta=%d bytes, pool baseline=%d peak=%d", int64(peakHeap)-int64(start.HeapAlloc), before, peakPool)
	}()
	now := time.Now()
	archive := os.DirFS(dir)
	err = fs.WalkDir(archive, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		tree[path], err = fs.ReadFile(archive, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	corpus, err := knowledge.LoadCorpus(ctx, tree, func(string) bool { return true }, 1<<20)
	if err != nil || len(corpus.Documents) != 27 {
		t.Fatal("archive", err)
	}
	setup := time.Now()
	q := db.New(h.store.Pool)
	for id, project := range corpus.Registry.Projects {
		if id == p.String() {
			continue
		}
		if _, err = q.CreateProject(ctx, db.CreateProjectParams{WorkspaceID: index.Workspace, ID: uuid.MustParse(id), ProjectKey: "FIX" + strings.ToUpper(id[:8]), Name: project.Slug, DefaultTicketType: "general"}); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(time.Since(setup))
	if _, err = index.Publish(ctx, target, corpus); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(now)

	t.Logf("MI18 files=%d documents=%d rebuild=%s", len(tree), len(corpus.Documents), elapsed)
	run("ready")
	b.Memory = map[uuid.UUID]string{p: uuid.NewString()}
	run("denied")
}
