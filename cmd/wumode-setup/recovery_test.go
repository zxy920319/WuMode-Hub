package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

func TestRecoveryEnvelope(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "recovery.key")
	if createRecoveryKey(key) != nil || createRecoveryKey(key) == nil {
		t.Fatal("key replacement")
	}
	data, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(data)
	c, e := recoveryCipher(bytes.NewReader(data))
	if e != nil {
		t.Fatal(e)
	}
	for _, bad := range [][]byte{nil, make([]byte, 32), data[:31], append(data[:32:32], 0)} {
		if _, e := recoveryCipher(bytes.NewReader(bad)); e == nil {
			t.Fatal("invalid key accepted")
		}
	}
	ws := uuid.New()
	raw := binary.BigEndian.AppendUint64(ws[:], uint64(time.Now().Unix()))
	raw = append(binary.BigEndian.AppendUint32(raw, 0), []byte("PGDMPtestdata")...)
	box := c.Seal(nil, nil, raw, []byte(format))
	path := filepath.Join(dir, "snapshot")
	if publishBytes(path, box) != nil || publishBytes(path, nil) == nil {
		t.Fatal("archive overwrite")
	}
	s, e := readBackup(path, c)
	if e != nil || s.workspace != ws || !bytes.Equal(s.dump, raw[headerSize:]) {
		t.Fatal("archive readback", e)
	}
	data[0] ^= 1
	other, _ := recoveryCipher(bytes.NewReader(data))
	if _, e := readBackup(path, other); e == nil {
		t.Fatal("wrong key accepted")
	}
	box[len(box)-1] ^= 1
	for _, bad := range [][]byte{box, box[:8], nil} {
		if os.WriteFile(path, bad, 0600) != nil {
			t.Fatal("fixture")
		}
		if _, e := readBackup(path, c); e == nil {
			t.Fatal("damaged archive accepted")
		}
	}
}

func TestInterruptedClone(t *testing.T) {
	if migrations.LatestVersion() < 103 {
		t.Fatal("invalid migration bound")
	}
	src := instance{Workspace: uuid.New()}
	clone := src
	clone.Storage = uuid.New()
	dir := t.TempDir()
	if src.name("db") == clone.name("db") || src.name("local") == clone.name("local") {
		t.Fatal("restore reused original resources")
	}
	if publish(filepath.Join(dir, "restoring.json"), clone) != nil {
		t.Fatal("fixture")
	}
	if _, _, e := load(dir); e == nil {
		t.Fatal("interrupted restore treated as usable")
	}
	if e := src.restore(t.Context(), t.TempDir(), snapshot{}); e == nil {
		t.Fatal("missing clone identity accepted")
	}
}

func TestMemoryEnvelopeBounds(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	c, err := recoveryCipher(bytes.NewReader(key))
	if err != nil {
		t.Fatal(err)
	}
	ws := uuid.New()
	raw := binary.BigEndian.AppendUint64(ws[:], uint64(time.Now().Unix()))
	memory := append([]byte("DIR1"), make([]byte, 1024)...)
	for _, n := range []uint32{1, 40, 44, uint32(len(memory)), ^uint32(0)} {
		payload := binary.BigEndian.AppendUint32(raw[:len(raw):len(raw)], n)
		payload = append(append(payload, memory...), []byte("PGDMPtest")...)
		path := filepath.Join(t.TempDir(), "snapshot")
		if err := publishBytes(path, c.Seal(nil, nil, payload, []byte(format))); err != nil {
			t.Fatal(err)
		}
		s, err := readBackup(path, c)
		if n == uint32(len(memory)) {
			if err != nil || !bytes.Equal(s.memory, memory) || string(s.dump) != "PGDMPtest" {
				t.Fatal("round trip", err)
			}
		} else if err == nil {
			t.Fatal("invalid Memory boundary", n)
		}
	}
}

func TestDirectoryKitClone(t *testing.T) {
	image := os.Getenv("WUMODE_TEST_DIRECTORY_IMAGE")
	if image == "" {
		t.Skip("requires disposable local Core image without Git and PostgreSQL 17")
	}
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	i := instance{Workspace: uuid.New(), Postgres: "postgres:17-alpine", Core: image, Memory: true, Files: true, Port: 39471}
	target := i
	target.Storage = uuid.New()
	clean := func(v instance) {
		for _, part := range []string{"db", "keys", "files", "socket", "memory", "tls"} {
			name := v.name(part)
			owner, e := docker(ctx, nil, "volume", "inspect", "--format", `{{index .Labels "wumode.install"}}`, name)
			if e == nil && owner == i.Workspace.String() {
				if _, e = docker(ctx, nil, "volume", "rm", name); e != nil {
					t.Error(e)
				}
			}
		}
	}
	defer clean(i)
	defer clean(target)
	must(i.prepareStorage(ctx, "new"))
	must(i.localTLS(ctx, t.TempDir()))
	must(i.setup(ctx, strings.NewReader(rand.Text())))
	must(i.prepareStorage(ctx, "existing"))
	must(i.setup(ctx, nil))
	key := make([]byte, 32)
	_, e := rand.Read(key)
	must(e)
	c, e := recoveryCipher(bytes.NewReader(key))
	must(e)
	path := filepath.Join(t.TempDir(), "offline")
	must(i.backup(ctx, path, c))
	snap, e := readBackup(path, c)
	must(e)
	if len(snap.memory) == 0 {
		t.Fatal("missing directory")
	}
	must(target.restore(ctx, t.TempDir(), snap))
	must(target.setup(ctx, nil))
	must(target.backup(ctx, filepath.Join(t.TempDir(), "second"), c))
}
