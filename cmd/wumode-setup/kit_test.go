package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShareableDiagnosis(t *testing.T) {
	k := kit{Arch: "amd64", Revision: strings.Repeat("a", 40)}
	private := filepath.Join(t.TempDir(), "private-name")
	var out strings.Builder
	if err := k.diagnose(t.Context(), private, &out, io.Discard); err == nil || strings.Contains(err.Error(), private) || !strings.Contains(err.Error(), "original kit") {
		t.Fatal("diagnosis missing or disclosed local data")
	}
	if strings.TrimSpace(out.String()) != `{"arch":"amd64","build":"aaaaaaaaaaaa","stage":"instance"}` {
		t.Fatal("unexpected report content")
	}
}

func TestDiagnosticAdvice(t *testing.T) {
	for _, stage := range []string{"instance", "docker", "volumes", "services_or_ports", "certificate", "https_or_protocol"} {
		if (diagnosis{Stage: stage}).advice() == "" {
			t.Errorf("no guidance for %s", stage)
		}
	}
	trusted := false
	d := diagnosis{Stage: "ready", SystemTrust: &trusted}
	if !strings.Contains(d.advice(), "fingerprint") {
		t.Fatal("untrusted certificate must not look ready for a client")
	}
	trusted = true
	if d.advice() != "" || (diagnosis{Stage: "unknown-private-text"}).advice() != "" {
		t.Fatal("unexpected warning or disclosure")
	}
}

func TestLocalPublication(t *testing.T) {
	for _, tc := range []struct {
		raw string
		ok  bool
	}{
		{`{"9443/tcp":[{"HostIp":"127.0.0.1","HostPort":"19443"}]}`, true},
		{`{"9443/tcp":[{"HostIp":"0.0.0.0","HostPort":"19443"}]}`, false},
		{`{"9443/tcp":[{"HostIp":"127.0.0.1","HostPort":"19443"},{"HostIp":"::","HostPort":"19443"}]}`, false},
		{`{"9443/tcp":[{"HostIp":"127.0.0.1","HostPort":"19443"}],"80/tcp":[]}`, false},
		{`{"9443/tcp":[{"HostIp":"127.0.0.1","HostPort":"9443"}]}`, false},
		{`null`, false},
	} {
		var ports portBindings
		if err := json.Unmarshal([]byte(tc.raw), &ports); err != nil || ports.loopbackOnly(19443) != tc.ok {
			t.Fatal(tc.raw, err)
		}
	}
}

func TestKitIntegrity(t *testing.T) {
	dir := t.TempDir()
	k := kit{Schema: 1, Arch: "amd64", Revision: strings.Repeat("a", 40), Core: "sha256:" + strings.Repeat("1", 64), Postgres: "sha256:" + strings.Repeat("2", 64), Files: map[string]string{}}
	k.ImageManifests = map[string]string{k.Core: "sha256:" + strings.Repeat("a", 64), k.Postgres: "sha256:" + strings.Repeat("b", 64)}
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"images.tar", "compose.yaml", "memory.yaml", "wumode-setup", "wumode-setup.exe", "README.md", "LICENSE", "THIRD_PARTY_NOTICES.md"} {
		write(name, []byte(name))
		k.Files[name] = fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
	}
	manifest := func() {
		b, err := json.Marshal(k)
		if err != nil {
			t.Fatal(err)
		}
		write("manifest.json", b)
	}
	manifest()
	if _, err := readKit(dir); err != nil {
		t.Fatal(err)
	}
	k.Arch = "unknown"
	manifest()
	if _, err := readKit(dir); err == nil {
		t.Fatal("accepted unknown architecture")
	}
	k.Arch = "arm64"
	manifest()
	write("images.tar", []byte("altered"))
	if _, err := readKit(dir); err == nil {
		t.Fatal("accepted changed payload")
	}
	write("images.tar", []byte("images.tar"))
	if err := os.Remove(filepath.Join(dir, "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	if _, err := readKit(dir); err == nil {
		t.Fatal("accepted missing compose file")
	}
}

func TestLoopbackCertificate(t *testing.T) {
	now := time.Now()
	cert, key, err := newLeaf(now)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if leaf.IsCA || leaf.VerifyHostname("127.0.0.1") != nil || leaf.VerifyHostname("192.168.1.1") == nil || leaf.NotAfter.After(now.AddDate(0, 3, 0)) {
		t.Fatal("expected scoped loopback leaf")
	}
}

func TestPrivateRestartPolicy(t *testing.T) {
	for _, name := range []string{"CUSTOM", "NAS"} {
		t.Setenv("WUMODE_FILE_"+name, "")
		t.Setenv("WUMODE_FILE_"+name+"_VOLUME", "")
	}
	for _, private := range []bool{false, true} {
		for _, mounted := range []bool{false, true} {
			path, volume := "", ""
			if mounted {
				path, volume = t.TempDir(), "fixture"
			}
			t.Setenv("WUMODE_FILE_CUSTOM", path)
			t.Setenv("WUMODE_FILE_CUSTOM_VOLUME", volume)
			r, err := composeOverrides(private)
			if err != nil {
				t.Fatal(err)
			}
			if !mounted && !private {
				if r != nil {
					t.Fatal("unexpected local overrides")
				}
				continue
			}
			var cfg struct {
				Services map[string]struct {
					Restart string
					Volumes []json.RawMessage
				}
			}
			if r == nil || json.NewDecoder(r).Decode(&cfg) != nil {
				t.Fatal("invalid compose overrides")
			}
			if (len(cfg.Services["core"].Volumes) == 1) != mounted || len(cfg.Services["db"].Volumes) != 0 {
				t.Fatal("mounts changed")
			}
			for _, name := range []string{"core", "db"} {
				want := ""
				if private {
					want = "unless-stopped"
				}
				if cfg.Services[name].Restart != want {
					t.Fatalf("private=%t: wrong %s restart policy", private, name)
				}
			}
		}
	}
}

func TestFileMounts(t *testing.T) {
	for _, key := range []string{"CUSTOM", "NAS"} {
		t.Setenv("WUMODE_FILE_"+key, "")
		t.Setenv("WUMODE_FILE_"+key+"_VOLUME", "")
	}
	if r, e := composeOverrides(false); r != nil || e != nil {
		t.Fatal("unexpected default bind")
	}
	root := t.TempDir()
	t.Setenv("WUMODE_FILE_CUSTOM", root)
	if _, e := composeOverrides(false); e == nil {
		t.Fatal("missing volume identifier")
	}
	t.Setenv("WUMODE_FILE_CUSTOM_VOLUME", "fixture")
	r, e := composeOverrides(false)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := io.ReadAll(r)
	var config struct {
		Services struct {
			Core struct {
				Environment map[string]string
				Volumes     []struct {
					Source, Target string
					Bind           map[string]bool
				}
			}
		}
	}
	if json.Unmarshal(b, &config) != nil {
		t.Fatal("invalid compose overlay")
	}
	core := config.Services.Core
	if len(core.Volumes) != 1 || core.Volumes[0].Source != root || core.Volumes[0].Target != "/mnt/custom" || core.Environment["WUMODE_FILE_CUSTOM"] != "/mnt/custom" {
		t.Fatal("invalid host bind")
	}
	if v, ok := core.Volumes[0].Bind["create_host_path"]; !ok || v {
		t.Fatal("silent bind creation")
	}
	t.Setenv("WUMODE_FILE_NAS", "../outside")
	t.Setenv("WUMODE_FILE_NAS_VOLUME", "network")
	if _, e := composeOverrides(false); e == nil {
		t.Fatal("unapproved mount")
	}
}
