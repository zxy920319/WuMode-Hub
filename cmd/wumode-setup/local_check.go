package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

func (i instance) retainedVolumes(ctx context.Context) error {
	parts := []string{"db", "keys", "tls", "socket"}
	if i.Memory {
		parts = append(parts, "memory")
	}
	if i.Files {
		parts = append(parts, "files")
	}
	if i.Messaging {
		parts = append(parts, messageParts...)
	}
	for _, part := range parts {
		got, err := docker(ctx, nil, "volume", "inspect", "--format", `{{index .Labels "wumode.install"}}`, i.name(part))
		if err != nil || got != i.Workspace.String() {
			return errors.New("missing or mismatched " + part + " volume: keep the original directory and recover the matching storage")
		}
	}
	return nil
}

type portBindings map[string][]struct{ HostIP, HostPort string }

func (p portBindings) loopbackOnly(port int) bool {
	return p.only("127.0.0.1", port)
}
func (p portBindings) only(host string, port int) bool {
	bindings := p["9443/tcp"]
	return len(p) == 1 && len(bindings) == 1 && bindings[0].HostIP == host && bindings[0].HostPort == strconv.Itoa(port)
}

func (i instance) publication(ctx context.Context) error {
	// Read only image and networking metadata. Do not copy container environments.
	bad := errors.New("check Docker: expected exactly the local Core port and an isolated database")
	ids, err := docker(ctx, nil, "ps", "-q", "--filter", "label=com.docker.compose.project="+i.name("local"))
	expected := 2
	var network string
	if i.Messaging {
		expected += 2
		core, e := docker(ctx, nil, "ps", "--no-trunc", "-q", "--filter", "label=com.docker.compose.project="+i.name("local"), "--filter", "label=com.docker.compose.service=core")
		if e != nil || len(core) != 64 {
			return bad
		}
		network = "container:" + core
	}
	if err != nil || len(strings.Fields(ids)) != expected {
		return bad
	}
	seen := map[string]bool{}
	for _, id := range strings.Fields(ids) {
		actual, err := docker(ctx, nil, "inspect", "--type", "container", "--format", `{{.Image}} {{.HostConfig.NetworkMode}} {{json .NetworkSettings.Ports}}`, id)
		parts := strings.SplitN(actual, " ", 3)
		var ports portBindings
		if err != nil || len(parts) != 3 || seen[parts[0]] || json.Unmarshal([]byte(parts[2]), &ports) != nil {
			return bad
		}
		seen[parts[0]] = true
		switch parts[0] {
		case i.Core:
			if parts[1] == "host" || !ports.only(i.host(), i.Port) {
				return bad
			}
		case i.Messenger, i.Broker:
			if !i.Messaging || parts[1] != network || len(ports) != 0 {
				return bad
			}
		case i.Postgres:
			if parts[1] != "none" || len(ports) != 0 {
				return bad
			}
		default:
			return bad
		}
	}
	return nil
}

// Probe only the installation's exact endpoint. No session, device identity,
// cookies, proxy, redirects, pairing challenge or changes to OS trust.
func (i instance) checkLocal(ctx context.Context, dir, revision string, report *diagnosis) error {
	if report != nil {
		report.Stage = "volumes"
	}
	if err := i.retainedVolumes(ctx); err != nil {
		return err
	}
	if report != nil {
		report.Stage = "services_or_ports"
	}
	if err := i.serviceCheck(ctx, true); err != nil {
		return err
	}
	if err := i.publication(ctx); err != nil {
		return err
	}
	if report != nil {
		report.Stage = "certificate"
	}
	pub, err := i.publicTLS(ctx)
	if err != nil {
		return err
	}
	saved, err := os.ReadFile(filepath.Join(dir, "local-cert.pem"))
	if err != nil || !bytes.Equal(saved, pub) {
		return errTLS
	}
	block, _ := pem.Decode(pub)
	if block == nil {
		return errTLS
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return errTLS
	}
	roots := x509.NewCertPool()
	if report != nil {
		report.Stage = "https_or_protocol"
	}
	roots.AddCert(cert)
	origin := "https://" + i.host() + ":" + strconv.Itoa(i.Port)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/v1/health/ready", 200}, {"GET", "/owner/sessions", 401}, {"POST", remote.Prefix + "status", 401},
	} {
		r, err := http.NewRequestWithContext(ctx, test.method, origin+test.path, nil)
		if err != nil {
			return err
		}
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("WuMode-Version", remote.Version)
		res, err := client.Do(r)
		if err != nil {
			return errors.New("cannot verify loopback HTTPS: check the service, port, clock and certificate")
		}
		res.Body.Close()
		if res.TLS == nil || len(res.TLS.PeerCertificates) == 0 || !cert.Equal(res.TLS.PeerCertificates[0]) || res.StatusCode != test.status {
			return errors.New("unexpected certificate or response at " + test.path)
		}
		if test.method == "POST" && res.Header.Get("WuMode-Version") != remote.Version {
			return errors.New("check the Hub and CLI protocol versions")
		}
	}
	_, trustErr := cert.Verify(x509.VerifyOptions{DNSName: i.host()})
	if report != nil {
		report.Stage = "ready"
		trusted := trustErr == nil
		renew := time.Until(cert.NotAfter) <= 14*24*time.Hour
		report.SystemTrust = &trusted
		report.RenewSoon = &renew
		return nil
	}
	digest := sha256.Sum256(cert.Raw)
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"revision": revision, "origin": origin, "docker_loopback_only": i.PrivateIP == "", "database_network": "none", "messaging": i.Messaging, "memory_writable_and_indexed": true,
		"ready": true, "anonymous_owner_denied": true, "anonymous_agent_denied": true,
		"certificate_sha256": hex.EncodeToString(digest[:]), "certificate_expires": cert.NotAfter.UTC(),
		"system_trust": trustErr == nil, "agent_pairing": "not_checked",
	})
}

// Keep the shareable report separate from the local inventory. Never serialize
// provider errors, certificate identities, paths, environment or Docker output.
type diagnosis struct {
	Arch        string `json:"arch"`
	Build       string `json:"build"`
	Stage       string `json:"stage"`
	SystemTrust *bool  `json:"system_trust,omitempty"`
	RenewSoon   *bool  `json:"renew_within_14_days,omitempty"`
}

// Keep human guidance off stdout. Only fixed text may cross this boundary.
func (d diagnosis) advice() string {
	switch d.Stage {
	case "instance":
		return "Check the original kit and instance directory. Keep the installation records."
	case "docker":
		return "Start the local Linux Docker engine. Check docker context and unset DOCKER_HOST."
	case "volumes":
		return "Check the data mount and original volumes. Do not initialize a replacement."
	case "services_or_ports":
		return "Check service health and the configured port for conflicts. If stopped, use --up with the original instance."
	case "certificate":
		return "Check the clock, certificate expiry and the original TLS volume. Keep TLS verification enabled."
	case "https_or_protocol":
		return "Check the kit version and HTTPS service. Keep the original data and verify access controls."
	case "ready":
		if d.SystemTrust != nil && !*d.SystemTrust {
			return "Service ready, but this system does not trust the certificate. Verify its fingerprint with the owner before changing trust on each client."
		}
	}
	return ""
}

func (k kit) diagnose(ctx context.Context, dir string, out, guidance io.Writer) error {
	report := diagnosis{Arch: k.Arch, Build: k.Revision[:12], Stage: "instance"}
	ready := false
	i, fresh, err := load(dir)
	if err == nil && !fresh && i.Memory && k.matches(i) {
		if _, err = os.Lstat(filepath.Join(dir, "instance.json")); err == nil {
			report.Stage = "docker"
			if localDocker(ctx) == nil {
				ready = i.checkLocal(ctx, dir, k.Revision, &report) == nil
			}
		}
	}
	if json.NewEncoder(out).Encode(report) != nil {
		return errors.New("cannot write diagnostic report")
	}
	if !ready {
		return errors.New("local checks incomplete. " + report.advice())
	}
	if hint := report.advice(); hint != "" {
		if _, err := io.WriteString(guidance, hint+"\n"); err != nil {
			return errors.New("cannot write diagnostic guidance")
		}
	}
	return nil
}
