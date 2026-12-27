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
	Files                          map[string]string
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
		!imageID.MatchString(k.Core) || !imageID.MatchString(k.Postgres) || k.Core == k.Postgres {
		return k, bad
	}
	names := []string{"images.tar", "compose.yaml", "wumode-setup", "wumode-setup.exe", "README.md", "LICENSE", "THIRD_PARTY_NOTICES.md"}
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

func (k kit) loadImages(ctx context.Context, root string) error {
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
	for _, id := range []string{k.Core, k.Postgres} {
		got, e := docker(ctx, nil, "image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", id)
		if e != nil || got != id+" linux/"+k.Arch {
			return errors.New("loaded image identity or architecture mismatch")
		}
	}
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
	if len(args) == 3 && (args[0] == "--backup" || args[0] == "--restore" || args[0] == "--backup-status") {
		return k.recovery(ctx, root, args[0], args[1], args[2], input)
	}
	if len(args) != 2 {
		return errors.New("specify --offline, --up, --check-local, --diagnose, --down or --uninstall-keep-data and the instance directory")
	}
	dir := args[1]
	if args[0] == "--diagnose" {
		return k.diagnose(ctx, dir, os.Stdout)
	}
	if err = localDocker(ctx); err != nil {
		return err
	}
	switch args[0] {
	case "--offline":
		if err = k.loadImages(ctx, root); err != nil {
			return err
		}
		if err = installImages(ctx, dir, input, k.Core, k.Postgres); err != nil {
			return err
		}
		i, fresh, e := load(dir)
		if e != nil || fresh {
			return errors.New("instance record missing")
		}
		if err = i.localTLS(ctx, dir); err != nil {
			return err
		}
		fmt.Println("Offline setup complete. Inspect local-cert.pem before trusting it. HTTPS and business access have not been checked.")
		return nil
	case "--up", "--down", "--check-local", "--uninstall-keep-data":
		i, fresh, e := load(dir)
		if e != nil || fresh || i.Core != k.Core || i.Postgres != k.Postgres {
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
			if err = checkPort(i.Port); err != nil {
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
		for name, value := range map[string]string{"WORKSPACE": i.storageID(), "OWNER_WORKSPACE": i.Workspace.String(), "CORE": i.Core, "POSTGRES": i.Postgres, "PORT": strconv.Itoa(i.Port)} {
			if err := os.Setenv("WUMODE_LOCAL_"+name, value); err != nil {
				return err
			}
		}
		flags := []string{"compose", "--project-directory", root, "-f", filepath.Join(root, "compose.yaml"), "-p", i.name("local")}
		if _, err = docker(ctx, nil, append(flags, action...)...); err != nil {
			return errors.New("Compose failed: check Docker Compose, external volumes, port and certificate status")
		}
		if args[0] == "--up" {
			host := "127.0.0.1:" + strconv.Itoa(i.Port)
			actual, e := docker(ctx, nil, append(flags, "port", "core", "9443")...)
			if e != nil || strings.TrimSpace(actual) != host || i.publication(ctx) != nil {
				stop, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				docker(stop, nil, append(flags, "down")...)
				return errors.New("unexpected host publication: verify the stack is stopped")
			}
			fmt.Println("HTTPS ready at https://" + host + "/owner/ — verify client trust and sign in separately.")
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
