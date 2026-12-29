package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The distributor publishes the archive hash separately. This manifest detects
// missing or changed contents after extraction. It is not a signing authority.
type kit struct {
	Schema                         int
	Revision, Arch, Core, Postgres string
	Messaging                      bool
	Messenger, Broker              string
	Files                          map[string]string
	ImageManifests                 map[string]string // config digest -> OCI manifest digest
}

func readKit(root string) (kit, error) {
	var k kit
	bad := errors.New("invalid offline manifest: re-extract the original verified archive")
	path := filepath.Join(root, "manifest.json")
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 65536 {
		return k, bad
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &k) != nil || k.Schema != 1 ||
		(k.Arch != "amd64" && k.Arch != "arm64") || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(k.Revision) ||
		!k.validImageIDs() {
		return k, bad
	}
	names := []string{"images.tar", "compose.yaml", "memory.yaml", "wumode-setup", "wumode-setup.exe", "README.md", "LICENSE", "THIRD_PARTY_NOTICES.md"}
	if k.Messaging {
		names = append(names, "messages.yaml")
	}
	if len(k.Files) != len(names) {
		return k, bad
	}
	for _, name := range names {
		if err := checkFile(filepath.Join(root, name), k.Files[name]); err != nil {
			return k, fmt.Errorf("offline file missing or damaged: %s", name)
		}
	}
	return k, nil
}

func checkFile(path, want string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("invalid file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("checksum mismatch")
	}
	return nil
}

func (k kit) imageIDs() []string {
	ids := []string{k.Core, k.Postgres}
	if k.Messaging {
		ids = append(ids, k.Messenger, k.Broker)
	}
	return ids
}

func (k kit) validImageIDs() bool {
	ids := k.imageIDs()
	if k.ImageManifests != nil && len(k.ImageManifests) != len(ids) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !imageID.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
		if k.ImageManifests != nil {
			m := k.ImageManifests[id]
			if !imageID.MatchString(m) || seen[m] {
				return false
			}
			seen[m] = true
		}
	}
	return true
}

// Different Docker stores expose different immutable IDs for the same image.
// Select one complete set, never a mixture or a tag. Older kits have only configs.
func (k kit) manifestIDs() kit {
	m := k.ImageManifests
	k.Core, k.Postgres = m[k.Core], m[k.Postgres]
	if k.Messaging {
		k.Messenger, k.Broker = m[k.Messenger], m[k.Broker]
	}
	return k
}

func (k kit) matches(i instance) bool {
	if k.ImageManifests != nil && i.Core == k.ImageManifests[k.Core] {
		k = k.manifestIDs()
	}
	return i.Core == k.Core && i.Postgres == k.Postgres &&
		(!i.Messaging || k.Messaging && i.Messenger == k.Messenger && i.Broker == k.Broker)
}

func (k kit) resolveImages(inspect func(string) (string, error)) (kit, error) {
	options := []kit{k}
	if k.ImageManifests != nil {
		options = append(options, k.manifestIDs())
	}
	for _, candidate := range options {
		valid := true
		for _, id := range candidate.imageIDs() {
			if got, err := inspect(id); err != nil || got != id+" linux/"+k.Arch {
				valid = false
				break
			}
		}
		if valid {
			return candidate, nil
		}
	}
	return kit{}, errors.New("loaded image identity or architecture mismatch: use a verified kit matching the Docker image store")
}

func (k *kit) loadImages(ctx context.Context, root string) error {
	arch, err := docker(ctx, nil, "version", "--format", "{{.Server.Arch}}")
	simulation := arch == "amd64" && k.Arch == "arm64" && os.Getenv("DOCKER_DEFAULT_PLATFORM") == "linux/arm64"
	if err != nil || k.Arch != arch && !simulation {
		return errors.New("wrong kit architecture: select the package matching Docker Server.Arch")
	}
	if simulation {
		fmt.Println("ARM64 emulation requested on AMD64. This is not a native installation.")
	}
	if _, err := docker(ctx, nil, "image", "load", "--input", filepath.Join(root, "images.tar")); err != nil {
		return errors.New("cannot load offline images: check Docker space and archive compatibility")
	}
	resolved, err := k.resolveImages(func(id string) (string, error) {
		return docker(ctx, nil, "image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", id)
	})
	if err != nil {
		return err
	}
	*k = resolved
	return nil
}

func kitCommand(ctx context.Context, args []string, input io.Reader) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	root := filepath.Dir(exe)
	k, err := readKit(root)
	if err != nil {
		return err
	}
	if len(args) == 1 && args[0] == "--verify" {
		fmt.Printf("Verified offline files for linux/%s, revision %s\n", k.Arch, k.Revision)
		return nil
	}
	if len(args) == 2 && args[0] == "--new-backup-key" {
		return createRecoveryKey(args[1])
	}
	if target := os.Getenv("DOCKER_DEFAULT_PLATFORM"); target != "" && target != "linux/"+k.Arch {
		return errors.New("DOCKER_DEFAULT_PLATFORM differs from kit architecture")
	}
	if len(args) == 3 && (args[0] == "--backup" || args[0] == "--restore" || args[0] == "--restore-private" || args[0] == "--backup-status") {
		return k.recovery(ctx, root, args[0], args[1], args[2], input)
	}
	if len(args) != 2 {
		return errors.New("specify --offline, --up, --check-local, --diagnose, --down or --uninstall-keep-data and the instance directory")
	}
	dir := args[1]
	if args[0] == "--diagnose" {
		return k.diagnose(ctx, dir, os.Stdout, os.Stderr)
	}
	if err = localDocker(ctx); err != nil {
		return err
	}
	switch args[0] {
	case "--offline", "--offline-messaging", "--private", "--private-messaging":
		selected, e := k.selection(args[0])
		if e != nil {
			return e
		}
		if selected.PrivateIP != "" {
			previous, fresh, e := load(dir)
			if e != nil {
				return e
			}
			if !fresh {
				if !k.matches(previous) || previous.PrivateIP != selected.PrivateIP ||
					previous.Messaging != selected.Messaging {
					return errors.New("keep the original kit, private address and messaging selection")
				}
				running, e := docker(ctx, nil, "ps", "-q", "--filter", "label=com.docker.compose.project="+previous.name("local"))
				if e != nil {
					return errors.New("cannot inspect this Docker project")
				}
				if running != "" {
					return previous.checkLocal(ctx, dir, k.Revision, nil)
				}
			}
		}
		if err = k.loadImages(ctx, root); err != nil {
			return err
		}
		if selected.Messaging {
			selected.Messenger, selected.Broker = k.Messenger, k.Broker
		}
		if err = installImages(ctx, dir, input, k.Core, k.Postgres, selected); err != nil {
			return err
		}
		i, fresh, e := load(dir)
		if e != nil || fresh {
			return errors.New("instance record missing")
		}
		if err = i.localTLS(ctx, dir); err != nil {
			return err
		}
		if selected.PrivateIP != "" {
			if err = kitCommand(ctx, []string{"--up", dir}, nil); err != nil {
				return err
			}
			return i.checkLocal(ctx, dir, k.Revision, nil)
		}
		fmt.Println("Offline setup complete. Inspect local-cert.pem before trusting it. HTTPS and business access have not been checked.")
		return nil
	case "--up", "--down", "--check-local", "--uninstall-keep-data":
		i, fresh, e := load(dir)
		if e != nil || fresh || !i.Memory || !k.matches(i) {
			return errors.New("select the matching instance directory and original kit")
		}
		if _, e = os.Lstat(filepath.Join(dir, "instance.json")); e != nil {
			return errors.New("finish offline setup before starting Compose")
		}
		if args[0] == "--check-local" {
			return i.checkLocal(ctx, dir, k.Revision, nil)
		}
		if args[0] == "--uninstall-keep-data" {
			if err = i.retainedVolumes(ctx); err != nil {
				return err
			}
		}
		action := []string{"down"}
		if args[0] == "--up" {
			if i.PrivateIP != "" {
				if err = checkServerIP(i.PrivateIP); err != nil {
					return err
				}
			}
			if err = checkBind(i.host(), i.Port); err != nil {
				return err
			}
			if err = i.volumes(ctx, dir); err != nil {
				return err
			}
			if err = i.verifyTLS(ctx, dir); err != nil {
				return err
			}
			action = []string{"up", "--wait", "--wait-timeout", "90", "--pull", "never"}
		}
		for name, value := range map[string]string{"WORKSPACE": i.storageID(), "OWNER_WORKSPACE": i.Workspace.String(), "CORE": i.Core, "POSTGRES": i.Postgres, "PORT": strconv.Itoa(i.Port), "PRIVATE": i.PrivateIP, "IP": i.host(), "BROKER": i.Broker, "MESSENGER": i.Messenger} {
			if err := os.Setenv("WUMODE_LOCAL_"+name, value); err != nil {
				return err
			}
		}
		flags := []string{"compose", "--project-directory", root, "-f", filepath.Join(root, "compose.yaml"), "-f", filepath.Join(root, "memory.yaml"), "-p", i.name("local")}
		if i.Messaging {
			flags = append(flags, "-f", filepath.Join(root, "messages.yaml"))
		}
		var mounts *strings.Reader
		if args[0] == "--up" {
			mounts, err = composeOverrides(i.PrivateIP != "")
			if err != nil {
				return err
			}
		}
		compose := func(ctx context.Context, args ...string) (string, error) {
			if mounts == nil {
				return docker(ctx, nil, append(flags, args...)...)
			}
			if _, err := mounts.Seek(0, io.SeekStart); err != nil {
				return "", err
			}
			return docker(ctx, mounts, append(append(flags, "-f", "-"), args...)...)
		}
		if _, err = compose(ctx, action...); err != nil {
			if args[0] == "--up" {
				if e := i.serviceCheck(ctx, false); e != nil {
					return e
				}
			}
			if i.Messaging {
				return errors.New("Compose failed: inspect db, core, broker and messenger with docker compose ps. Check the original volumes, TLS and service health")
			}
			return errors.New("Compose failed: check Docker Compose, external volumes, port and certificate status")
		}
		if args[0] == "--up" {
			host := i.host() + ":" + strconv.Itoa(i.Port)
			actual, e := compose(ctx, "port", "core", "9443")
			if e != nil || strings.TrimSpace(actual) != host || i.publication(ctx) != nil {
				stop, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				compose(stop, "down")
				return errors.New("unexpected host publication: verify the stack is stopped")
			}
			if i.PrivateIP == "" {
				fmt.Println("HTTPS ready at https://" + host + "/owner/ — verify client trust and sign in separately.")
			}
		} else if args[0] == "--uninstall-keep-data" {
			remaining, e := docker(ctx, nil, "ps", "-aq", "--filter", "label=com.docker.compose.project="+i.name("local"))
			if e != nil || remaining != "" {
				return errors.New("check for remaining instance containers before reinstalling")
			}
			if err = i.retainedVolumes(ctx); err != nil {
				return err
			}
			fmt.Println("Services removed. Data and keys retained. Keep this instance directory and the original kit. Device grants and system trust are unchanged.")
		}
		return nil
	default:
		return errors.New("unknown offline command")
	}
}

// Only private installations follow the server's Docker lifecycle. Optional
// operator mounts come from the local launcher, never from browser input.
func composeOverrides(privateServer bool) (*strings.Reader, error) {
	env := map[string]string{}
	var mounts []map[string]any
	for _, name := range []string{"CUSTOM", "NAS"} {
		key := "WUMODE_FILE_" + name
		path, volume := os.Getenv(key), os.Getenv(key+"_VOLUME")
		if path == "" && volume == "" {
			continue
		}
		info, err := os.Lstat(path)
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Dir(path) == path || strings.ContainsAny(path, "$\r\n") || volume == "" || strings.ContainsAny(volume, "$\r\n") || err != nil || !info.IsDir() {
			return nil, errors.New("check " + key + " dedicated directory, mount and expected volume ID")
		}
		target := "/mnt/" + strings.ToLower(name)
		env[key], env[key+"_VOLUME"], env[key+"_HOST"] = target, volume, path
		mounts = append(mounts, map[string]any{"type": "bind", "source": path, "target": target, "bind": map[string]bool{"create_host_path": false}})
	}
	if !privateServer && len(mounts) == 0 {
		return nil, nil
	}
	core := map[string]any{}
	services := map[string]any{"core": core}
	if privateServer {
		// The engine can start Core before PostgreSQL after an interruption.
		// Keep retrying without overriding an operator's explicit stop.
		core["restart"] = "unless-stopped"
		services["db"] = map[string]string{"restart": "unless-stopped"}
	}
	if len(mounts) != 0 {
		core["environment"], core["volumes"] = env, mounts
	}
	raw, err := json.Marshal(map[string]any{"services": services})
	return strings.NewReader(string(raw)), err
}
