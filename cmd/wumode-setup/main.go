// Command wumode-setup initializes one offline Docker installation.
// It never connects to an existing Hub, reads a developer profile or serves HTTP.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

//go:embed prepare.sh
var prepare string

// prepare.sh reserves this status for unsafe key metadata. Do not expose
// arbitrary Docker output or change permissions on an existing installation.
const unsafeDeviceKeysExit = 42

var errUnsafeDeviceKeys = errors.New("unsafe device keys: verify the original key volume, private key permissions, ownership and file integrity")

//go:embed roles.sql
var roles string

const pgImage = "postgres:17-alpine"
const dbPath = "/var/lib/postgresql/data"
const socket = "/var/run/postgresql"
const dsn = "host=" + socket + " user=nobody dbname=wumode sslmode=disable"
const label = "wumode.install"

var imageID = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

type instance struct {
	Workspace      uuid.UUID
	Storage        uuid.UUID `json:",omitzero"` // Restores keep business IDs but never reuse the source volumes.
	Port           int
	Core, Postgres string
	Files          bool   `json:",omitempty"`
	Memory         bool   `json:",omitempty"`
	PrivateIP      string `json:",omitempty"`
	Messaging      bool   `json:",omitempty"`
	Messenger      string `json:",omitempty"`
	Broker         string `json:",omitempty"`
}

func (i instance) storageID() string {
	if i.Storage != uuid.Nil {
		return i.Storage.String()
	}
	return i.Workspace.String()
}

func (i instance) name(part string) string { return "wumode-" + i.storageID() + "-" + part }

// Keep Docker output private. It may contain absolute paths or host configuration.
func docker(ctx context.Context, input io.Reader, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = input
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func localDocker(ctx context.Context) error {
	host, err := docker(ctx, nil, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil || os.Getenv("DOCKER_HOST") != "" || !(strings.HasPrefix(host, "npipe://") || strings.HasPrefix(host, "unix://")) {
		return errors.New("use a local Docker context with DOCKER_HOST unset")
	}
	if platform, err := docker(ctx, nil, "version", "--format", "{{.Server.Os}}"); err != nil || platform != "linux" {
		return errors.New("check Docker Desktop engine access for this program and start Docker in Linux container mode")
	}
	return nil
}

func resolve(ctx context.Context, tag string) (string, error) {
	id, err := docker(ctx, nil, "image", "inspect", "--format", "{{.Id}}", "--", tag)
	if err != nil || !imageID.MatchString(id) {
		return "", errors.New("load the verified Core and PostgreSQL 17 Alpine images before setup")
	}
	return id, nil
}

func portNumber(raw string) (int, error) {
	if raw == "" {
		return 9443, nil
	}
	p, err := strconv.Atoi(raw)
	if err != nil || p < 1 || p > 65535 || strconv.Itoa(p) != raw {
		return 0, errors.New("set WUMODE_INSTALL_PORT to a decimal port from 1 to 65535")
	}
	return p, nil
}

func checkPort(port int) error {
	return checkBind("127.0.0.1", port)
}

func checkBind(host string, port int) error {
	l, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		if host != "127.0.0.1" {
			return errors.New("private port unavailable: verify server IP, port and conflicting services")
		}
		return errors.New("loopback port unavailable: stop the conflicting service or choose WUMODE_INSTALL_PORT before first setup")
	}
	return l.Close()
}

// Publish only complete, non-secret state. A concurrent installer cannot replace it.
func publish(path string, value any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".setup-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(value)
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

func load(dir string) (instance, bool, error) {
	var i instance
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return i, false, errors.New("select an existing dedicated installation directory with read and write access")
	}
	path := filepath.Join(dir, "instance.json")
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		path = filepath.Join(dir, "initializing.json")
		fi, err = os.Lstat(path)
	}
	if os.IsNotExist(err) {
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 0 {
			return i, false, errors.New("select an empty directory or restore the original instance.json")
		}
		return i, true, nil
	}
	invalid := errors.New("invalid installation record: restore the original instance.json")
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 4096 {
		return i, false, invalid
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &i) != nil || i.Workspace == uuid.Nil || i.Port < 1 || i.Port > 65535 || !imageID.MatchString(i.Core) || !imageID.MatchString(i.Postgres) {
		return i, false, invalid
	}
	if i.PrivateIP != "" && !privateIP(i.PrivateIP) || i.Messaging && (!imageID.MatchString(i.Messenger) || !imageID.MatchString(i.Broker) || i.Broker == i.Messenger) {
		return i, false, invalid
	}
	return i, false, nil
}

func (i instance) volumes(ctx context.Context, dir string) error {
	pending := filepath.Join(dir, "initializing.json")
	final := filepath.Join(dir, "instance.json")
	mode := "existing"
	if _, err := os.Lstat(final); os.IsNotExist(err) {
		if _, e := os.Lstat(pending); e != nil {
			return errors.New("installation record missing: restore the original directory")
		}
		mode = "new"
	} else if err != nil {
		return errors.New("check installation directory permissions")
	} else if _, err := os.Lstat(pending); err == nil {
		if !sameRecord(pending, final) {
			return errors.New("conflicting installation records: recover the matching directory")
		}
		if err := os.Remove(pending); err != nil {
			return errors.New("check installation directory permissions")
		}
	}
	if err := i.prepareStorage(ctx, mode); err != nil {
		return err
	}
	if mode == "new" {
		if err := os.Link(pending, final); err != nil {
			return errors.New("cannot finalize instance.json: check directory permissions and retry")
		}
		if err := os.Remove(pending); err != nil {
			return errors.New("check installation directory permissions and retry")
		}
	}
	return nil
}

func (i instance) prepareStorage(ctx context.Context, mode string) error {
	restoring := mode == "restore"
	if restoring {
		mode = "new"
	}
	parts := []string{"db", "keys", "socket"}
	if i.Files {
		parts = append(parts, "files")
	}
	if i.Memory {
		parts = append(parts, "memory")
	}
	if i.Messaging {
		parts = append(parts, messageParts...)
	}
	for _, part := range parts {
		name := i.name(part)
		if mode == "new" || part == "socket" {
			if _, err := docker(ctx, nil, "volume", "create", "--label", label+"="+i.Workspace.String(), name); err != nil {
				return errors.New("check Docker volume permissions and free space")
			}
		}
		got, err := docker(ctx, nil, "volume", "inspect", "--format", `{{index .Labels "wumode.install"}}`, name)
		if err != nil || got != i.Workspace.String() {
			return errors.New("missing or mismatched " + part + " volume: restore this installation's original volumes")
		}
		used, err := docker(ctx, nil, "ps", "-q", "--filter", "volume="+name)
		if err != nil || used != "" {
			return errors.New("volume busy: stop this instance's containers before offline setup")
		}
	}
	args := []string{"run", "--rm", "-i", "--pull=never", "--network=none",
		"-v", i.name("db") + ":" + dbPath, "-v", i.name("keys") + ":/keys"}
	if i.Files {
		args = append(args, "-v", i.name("files")+":/files")
	}
	if i.Memory {
		args = append(args, "-v", i.name("memory")+":/memory")
	}
	_, err := docker(ctx, strings.NewReader(prepare), append(args, "--entrypoint", "sh", i.Postgres, "-s", "--", i.Workspace.String(), mode, strconv.FormatBool(i.Memory), strconv.FormatBool(i.Files))...)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == unsafeDeviceKeysExit {
			return errUnsafeDeviceKeys
		}
		return errors.New("storage check failed: verify original database, files, Memory and key volumes, free space and permissions")
	}
	if i.Memory && !restoring {
		action := "memory-kit-check"
		if mode == "new" {
			action = "memory-kit-init"
		}
		if err = i.runCore(ctx, nil, action); err != nil {
			return errors.New("Memory unavailable: check free space, UID 65534 write access and original memory volume. Restore matching storage, never replace library")
		}
	}
	if i.Messaging {
		if err = i.prepareMessaging(ctx, mode); err != nil {
			return err
		}
	}
	return nil
}

func sameRecord(a, b string) bool {
	x, e := os.Lstat(a)
	y, f := os.Lstat(b)
	return e == nil && f == nil && os.SameFile(x, y)
}

func (i instance) runCore(ctx context.Context, input io.Reader, action string) error {
	args := []string{"run", "--rm", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--user", "65534:65534",
		"-v", i.name("socket") + ":" + socket + ":ro", "-e", "WUMODE_OWNER_WORKSPACE=" + i.Workspace.String(), "-e", "WUMODE_OWNER_DATABASE=" + dsn}
	if input != nil {
		args = append(args, "-i")
	}
	if i.Memory {
		args = append(args, "-v", i.name("memory")+":/memory", "-e", "WUMODE_MEMORY_DIR=/memory/library", "-e", "WUMODE_MEMORY_KIT=1")
	}
	_, err := docker(ctx, input, append(args, i.Core, action)...)
	return err
}

func (i instance) withDB(ctx context.Context, work func(string) error) (result error) {
	// The socket has no persistent authority. Never publish PostgreSQL on TCP.
	id, err := docker(ctx, nil, "run", "--rm", "--pull=never", "-d", "--network=none", "--name", i.name("setup"),
		"-v", i.name("db")+":"+dbPath, "-v", i.name("socket")+":"+socket, "--user", "postgres", "--entrypoint", "postgres", i.Postgres,
		"-D", dbPath+"/cluster", "-c", "listen_addresses=", "-k", socket)
	if err != nil {
		return errors.New("cannot start isolated PostgreSQL: check Docker and stop any previous setup container for this instance")
	}
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		if _, err := docker(stop, nil, "stop", "--time", "15", id); err != nil {
			result = errors.Join(result, errors.New("check that the setup database has stopped before retrying"))
		}
	}()
	for n := 0; ; n++ {
		if _, err := docker(ctx, nil, "exec", "--user", "postgres", id, "pg_isready", "-U", "postgres"); err == nil {
			break
		}
		if n >= 30 || ctx.Err() != nil {
			return errors.New("database not ready: check storage permissions and Docker resources")
		}
		time.Sleep(time.Second)
	}
	return work(id)
}

func (i instance) setup(ctx context.Context, input io.Reader) error {
	return i.withDB(ctx, func(id string) error { return i.provision(ctx, id, input, nil) })
}

func (i instance) provision(ctx context.Context, id string, input io.Reader, dump []byte) error {
	sql := func(q string) (string, error) {
		return docker(ctx, strings.NewReader(q), "exec", "-i", "--user", "postgres", id, "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-d", "postgres")
	}
	if _, err := sql(roles); err != nil {
		return errors.New("database role check failed: verify this dedicated cluster and restricted role")
	}
	if dump != nil {
		if _, e := docker(ctx, bytes.NewReader(dump), "exec", "-i", "--user", "nobody", id, "pg_restore", "--single-transaction", "--exit-on-error", "--no-owner", "--no-acl", "-d", "wumode"); e != nil {
			return errors.New("cannot restore into empty PostgreSQL 17 database")
		}
		if ok, e := dbQuery(ctx, id, `SELECT max(version_id)<=`+strconv.FormatInt(migrations.LatestVersion(), 10)+` AND NOT EXISTS (SELECT FROM file_versions) AND NOT EXISTS (SELECT FROM attachments) FROM goose_db_version WHERE is_applied`); e != nil || ok != "t" {
			return errors.New("cannot restore newer schemas or external file references with this kit")
		}
	}
	if err := i.runCore(ctx, nil, "migrate"); err != nil {
		return errors.New("migration failed: verify image compatibility, disk space and database permissions before retrying")
	}
	check := func() (string, error) {
		return sql(`\connect wumode
SELECT CASE
 WHEN NOT EXISTS (SELECT FROM workspaces) THEN 'empty'
 WHEN (SELECT count(*) FROM workspaces)=1 AND (SELECT count(*) FROM owner_credentials)=1 AND
 EXISTS (SELECT FROM owner_credentials c JOIN actors a ON a.workspace_id=c.workspace_id AND a.id=c.actor_id
 WHERE c.workspace_id='` + i.Workspace.String() + `' AND a.role='owner' AND NOT a.disabled) THEN 'enrolled'
 ELSE 'mismatch' END;`)
	}
	state, err := check()
	if err == nil && state == "empty" {
		if input == nil {
			return errors.New("supply the initial Owner password through protected stdin (at least 15 characters, up to 1024 bytes), then retry")
		}
		if err = i.runCore(ctx, input, "bootstrap-owner"); err != nil {
			return errors.New("owner enrollment failed: verify password input and retry with the same installation directory")
		}
		state, err = check()
	}
	if err != nil || state != "enrolled" {
		return errors.New("owner or workspace mismatch: restore matching storage before continuing")
	}
	if i.Memory && i.runCore(ctx, nil, "memory-kit-bind") != nil {
		return errors.New("Memory binding failed: check /core memory-status, disk space and matching database and memory volumes. Preserve frozen or divergent data")
	}
	return nil
}

func password(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, 1027))
	if err != nil || len(b) > 1026 {
		clear(b)
		return nil, errors.New("provide a single password line through protected stdin")
	}
	b = bytes.TrimSuffix(bytes.TrimSuffix(b, []byte("\n")), []byte("\r"))
	if len(b) > 1024 || bytes.ContainsAny(b, "\r\n") || (len(b) > 0 && (!utf8.Valid(b) || utf8.RuneCount(b) < 15 || len(bytes.TrimSpace(b)) == 0)) {
		clear(b)
		return nil, errors.New("provide one UTF-8 password line with at least 15 characters and at most 1024 bytes")
	}
	return b, nil
}

func install(ctx context.Context, dir string, input io.Reader) error {
	return installImages(ctx, dir, input, os.Getenv("WUMODE_INSTALL_IMAGE"), pgImage, instance{})
}

func installImages(ctx context.Context, dir string, input io.Reader, tag, postgres string, selected instance) error {
	i, fresh, err := load(dir)
	if err != nil {
		return err
	}
	raw := os.Getenv("WUMODE_INSTALL_PORT")
	port, err := portNumber(raw)
	if err != nil {
		return err
	}
	if !fresh && raw == "" {
		port = i.Port
	}
	if !fresh && port != i.Port {
		return errors.New("port differs from instance.json: retry with the original configuration")
	}
	if !fresh && (i.PrivateIP != selected.PrivateIP || i.Messaging != selected.Messaging || i.Messenger != selected.Messenger || i.Broker != selected.Broker) {
		return errors.New("use the original network address, kit and messaging selection")
	}
	if err = checkBind(selected.host(), port); err != nil {
		return err
	}
	if err = localDocker(ctx); err != nil {
		return err
	}
	if fresh {
		if tag == "" {
			return errors.New("set WUMODE_INSTALL_IMAGE to the verified local Core image")
		}
		i = selected
		i.Workspace, i.Port, i.Memory = uuid.New(), port, postgres != pgImage
		i.Files = true
		if i.Core, err = resolve(ctx, tag); err != nil {
			return err
		}
		if i.Postgres, err = resolve(ctx, postgres); err != nil {
			return err
		}
		if err = publish(filepath.Join(dir, "initializing.json"), i); err != nil {
			return errors.New("cannot save initializing.json: check permissions and hard link support")
		}
	} else {
		if postgres != pgImage && (!i.Memory || i.Postgres != postgres) {
			return errors.New("database image changed: recover with the original kit")
		}
		if tag != "" {
			id, e := resolve(ctx, tag)
			if e != nil || id != i.Core {
				return errors.New("image changed: use the original image for retry, not an upgrade")
			}
		}
		for _, id := range []string{i.Core, i.Postgres} {
			if _, err = resolve(ctx, id); err != nil {
				return err
			}
		}
	}
	if err = i.volumes(ctx, dir); err != nil {
		return err
	}
	var in io.Reader
	if input != nil {
		b, e := password(input)
		if e != nil {
			return e
		}
		defer clear(b)
		if len(b) > 0 {
			in = bytes.NewReader(b)
		}
	}
	return i.setup(ctx, in)
}

func main() {
	if len(os.Args) < 2 || len(os.Args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: wumode-setup [--offline|--up|--check-local|--diagnose|--down|--uninstall-keep-data] <installation-directory>, --verify, --new-backup-key <file>, or --backup|--backup-status|--restore|--restore-private <directory> <archive>")
		os.Exit(2)
	}
	parent, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	var input io.Reader
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice == 0 {
		input = os.Stdin
	}
	if len(os.Args) >= 3 || strings.HasPrefix(os.Args[1], "--") {
		if err := kitCommand(ctx, os.Args[1:], input); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := install(ctx, os.Args[1], input); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(`{"storage":"verified","migrations":"applied","owner":"enrolled","ready":"not_checked","business":"not_checked"}`)
}
