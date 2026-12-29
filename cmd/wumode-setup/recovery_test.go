package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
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
	memory := append(bytes.Repeat([]byte("a"), 40), []byte("PACKfixture")...)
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
