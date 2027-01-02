package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// For small, offline local instances. Never stage unencrypted database bytes on the host.
const maxDump = 128 << 20
const format = "wumode-local-pg17-v2"

// UUID, capture time, payload length, optional DIR1 plus managed tar, PGDMP.
const headerSize = 16 + 8 + 4

var badArchive = errors.New("backup authentication or format failed: verify the original key, archive and size")

func publishBytes(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".private-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func createRecoveryKey(path string) error {
	key := make([]byte, 32)
	defer clear(key)
	if _, err := rand.Read(key); err != nil || publishBytes(path, key) != nil {
		return errors.New("choose a new key file in private storage with hard link support")
	}
	fmt.Println("Recovery key created. Keep an independent protected copy separate from the archive.")
	return nil
}

func recoveryCipher(input io.Reader) (cipher.AEAD, error) {
	invalid := errors.New("supply the separate 32-byte recovery key on protected binary stdin")
	if input == nil {
		return nil, invalid
	}
	key, err := io.ReadAll(io.LimitReader(input, 33))
	defer clear(key)
	if err != nil || len(key) != 32 || bytes.Equal(key, make([]byte, 32)) {
		return nil, invalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, invalid
	}
	return cipher.NewGCMWithRandomNonce(block)
}

type snapshot struct {
	workspace uuid.UUID
	created   time.Time
	dump      []byte
	memory    []byte
}

func readBackup(path string, c cipher.AEAD) (snapshot, error) {
	var s snapshot
	info, e := os.Lstat(path)
	limit := int64(maxDump + headerSize + c.Overhead())
	if e != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return s, badArchive
	}
	f, e := os.Open(path)
	if e != nil {
		return s, badArchive
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(data)) != info.Size() {
		return s, badArchive
	}
	raw, e := c.Open(data[:0], nil, data, []byte(format))
	if e != nil || len(raw) < headerSize {
		clear(data)
		return s, badArchive
	}
	copy(s.workspace[:], raw[:16])
	s.created = time.Unix(int64(binary.BigEndian.Uint64(raw[16:24])), 0).UTC()
	if s.workspace == uuid.Nil || s.created.Unix() <= 0 || s.created.After(time.Now().Add(5*time.Minute)) {
		clear(data)
		return snapshot{}, badArchive
	}
	length := int(binary.BigEndian.Uint32(raw[24:headerSize]))
	if length < 0 || length > len(raw)-headerSize || !bytes.HasPrefix(raw[headerSize+length:], []byte("PGDMP")) {
		clear(data)
		return snapshot{}, badArchive
	}
	s.memory = raw[headerSize : headerSize+length]
	if length > 0 && (length < 1028 || string(s.memory[:4]) != "DIR1") {
		clear(data)
		return snapshot{}, badArchive
	}
	s.dump = raw[headerSize+length:]
	return s, nil
}

type dumpBuffer struct{ bytes.Buffer }

func (b *dumpBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxDump+headerSize {
		return 0, errors.New("local dump exceeds 128 MiB")
	}
	return b.Buffer.Write(p)
}

func dbQuery(ctx context.Context, id, sql string) (string, error) {
	return docker(ctx, strings.NewReader(sql), "exec", "-i", "--user", "nobody", id, "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-d", "wumode")
}

// The database and Memory volumes are offline during capture.
func (i instance) packMemory(ctx context.Context, id string, buf *dumpBuffer) error {
	source := uuid.NewSHA1(i.Workspace, []byte("directory//memory/library"))
	version, e := dbQuery(ctx, id, `SELECT s.commit_sha FROM memory_source_state st JOIN memory_snapshots s ON (s.workspace_id,s.source_id,s.id)=(st.workspace_id,st.source_id,st.active_snapshot)
 WHERE st.workspace_id='`+i.Workspace.String()+`' AND st.source_id='`+source.String()+`'
 AND NOT EXISTS(SELECT FROM memory_writes WHERE state='pending')
 AND NOT EXISTS(SELECT FROM memory_actions WHERE file_intent IS NOT NULL)`)
	if e != nil || !strings.HasPrefix(version, "dir:") {
		return errors.New("Memory unavailable or pending")
	}
	if _, e = buf.Write([]byte("DIR1")); e != nil {
		return e
	}
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--user", "65534:65534", "-v", i.name("memory")+":/memory:ro", "-e", "WUMODE_MEMORY_DIR=/memory/library", "-e", "WUMODE_MEMORY_KIT=1", i.Core, "memory-kit-pack", version)
	cmd.Stdout = struct{ io.Writer }{buf}
	if cmd.Run() != nil {
		return errors.New("Memory changed or cannot archive within 128 MiB")
	}
	binary.BigEndian.PutUint32(buf.Bytes()[24:headerSize], uint32(buf.Len()-headerSize))
	return nil
}
func (i instance) restoreMemory(ctx context.Context, memory []byte) error {
	return i.runCore(ctx, bytes.NewReader(memory[4:]), "memory-kit-unpack")
}

func (i instance) backup(ctx context.Context, path string, c cipher.AEAD) error {
	if _, e := os.Lstat(path); !os.IsNotExist(e) {
		return errors.New("choose a new backup path")
	}
	if err := i.retainedVolumes(ctx); err != nil {
		return err
	}
	if err := i.prepareStorage(ctx, "existing"); err != nil {
		return err
	}
	var buf dumpBuffer
	defer func() { clear(buf.Bytes()) }()
	buf.Write(i.Workspace[:])
	buf.Write(binary.BigEndian.AppendUint64(nil, uint64(time.Now().Unix())))
	buf.Write(make([]byte, 4))
	err := i.withDB(ctx, func(id string) error {
		ok, e := dbQuery(ctx, id, `SELECT count(*)=1 AND bool_and(id='`+i.Workspace.String()+`') AND NOT EXISTS (SELECT FROM file_versions) AND NOT EXISTS (SELECT FROM attachments) FROM workspaces`)
		if e != nil || ok != "t" {
			return errors.New("wrong workspace or external files present: use a full file-inclusive backup")
		}
		if i.Memory {
			if e = i.packMemory(ctx, id, &buf); e != nil {
				return e
			}
		}
		offset := buf.Len()
		cmd := exec.CommandContext(ctx, "docker", "exec", "--user", "nobody", id, "pg_dump", "--format=custom", "--no-owner", "--no-acl", "-d", "wumode")
		cmd.Stdout = struct{ io.Writer }{&buf}
		if cmd.Run() != nil || !bytes.HasPrefix(buf.Bytes()[offset:], []byte("PGDMP")) {
			return errors.New("local dump failed: check disk, schema and 128 MiB dump limit")
		}
		return nil
	})
	if err != nil {
		return err
	}
	encrypted := c.Seal(nil, nil, buf.Bytes(), []byte(format))
	if publishBytes(path, encrypted) != nil {
		return errors.New("cannot publish backup: use private storage, a new filename and hard link support")
	}
	return nil
}

// The clone never inherits access to a user's desktop or an active device.
// Keep the original owner password hash and history, but require a new login.
const revokeRestoredAccess = `
BEGIN;
UPDATE owner_sessions SET revoked_at=clock_timestamp(),revoked_by=id WHERE revoked_at IS NULL;
UPDATE desktop_delegations SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
UPDATE business_access SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
UPDATE agent_grants SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
UPDATE execution_devices SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
UPDATE assistant_devices SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
UPDATE calendar_feeds SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
UPDATE vault_pairs SET revoked=true,code_hash=NULL,token_hash=NULL WHERE NOT revoked;
UPDATE automation_grants SET enabled=false WHERE enabled;
DELETE FROM device_consents WHERE device IS NULL;
DELETE FROM agent_access_pending;
UPDATE access_requests SET expires_at=clock_timestamp() WHERE decision IS NULL AND expires_at>clock_timestamp();
COMMIT;`

func (i instance) restore(ctx context.Context, dir string, s snapshot) error {
	if i.Storage == uuid.Nil || i.Storage == i.Workspace {
		return errors.New("restore requires separate storage")
	}
	// Use a distinct marker. Interrupted restores must never enter normal setup or startup.
	if publish(filepath.Join(dir, "restoring.json"), i) != nil {
		return errors.New("select an empty private restore directory")
	}
	mode := "new"
	if len(s.memory) > 0 {
		mode = "restore"
	}
	if e := i.prepareStorage(ctx, mode); e != nil {
		return e
	}
	if len(s.memory) > 0 {
		if e := i.restoreMemory(ctx, s.memory); e != nil {
			return e
		}
	}
	if err := i.withDB(ctx, func(id string) error {
		if err := i.provision(ctx, id, nil, s.dump); err != nil {
			return err
		}
		if _, e := dbQuery(ctx, id, revokeRestoredAccess); e != nil {
			return errors.New("cannot isolate restored authorizations")
		}
		return nil
	}); err != nil {
		return err
	}
	if err := i.localTLS(ctx, dir); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := publish(filepath.Join(dir, "instance.json"), i); err != nil {
		return errors.New("cannot publish restored instance")
	}
	if os.Remove(filepath.Join(dir, "restoring.json")) != nil {
		return errors.New("restore finished but staging marker could not be retired")
	}
	fmt.Println("Restored to new volumes. Verify the new certificate and original Owner login. Pair devices again before use.")
	return nil
}

func (k kit) recovery(ctx context.Context, root, action, dir, path string, input io.Reader) error {
	c, e := recoveryCipher(input)
	if e != nil {
		return e
	}
	i, fresh, e := load(dir)
	if e != nil {
		return e
	}
	if action == "--restore" || action == "--restore-private" {
		if !fresh {
			return errors.New("restore only into an empty directory")
		}
		s, e := readBackup(path, c)
		if e != nil {
			return e
		}
		defer clear(s.dump)
		defer clear(s.memory)
		port, e := portNumber(os.Getenv("WUMODE_INSTALL_PORT"))
		if e != nil {
			return e
		}
		target := instance{Workspace: s.workspace, Storage: uuid.New(), Port: port, Memory: true, Files: true}
		if action == "--restore-private" {
			target.PrivateIP = os.Getenv("WUMODE_SERVER_IP")
			if e = checkServerIP(target.PrivateIP); e != nil {
				return e
			}
		}
		if e = checkBind(target.host(), port); e != nil {
			return e
		}
		if e = localDocker(ctx); e != nil {
			return e
		}
		if e = k.loadImages(ctx, root); e != nil {
			return e
		}
		target.Postgres, target.Core = k.Postgres, k.Core
		return target.restore(ctx, dir, s)
	}
	// Older kits did not ship recovery commands. For pre-Memory backups only the pinned database image
	// runs during backup. Never launch the source Core during an upgrade.
	if i.Messaging {
		return errors.New("use a complete backup including Messenger data")
	}
	if fresh || (i.Memory && !k.matches(i)) || (!i.Memory && i.Postgres != k.Postgres) {
		return errors.New("use a kit matching the source PostgreSQL image")
	}
	if _, e = os.Lstat(filepath.Join(dir, "instance.json")); e != nil {
		return errors.New("initialization incomplete")
	}
	if action == "--backup" {
		if e = localDocker(ctx); e != nil {
			return e
		}
		if e = i.backup(ctx, path, c); e != nil {
			return e
		}
	}
	s, e := readBackup(path, c)
	if e != nil {
		return e
	}
	defer clear(s.dump)
	defer clear(s.memory)
	if s.workspace != i.Workspace {
		return errors.New("archive workspace mismatch")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"authenticated": true, "snapshot_utc": s.created, "older_than_24h": time.Since(s.created) > 24*time.Hour, "schedule": "not_managed", "restore_test": "not_checked"})
}
