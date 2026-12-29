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
func (i instance) checkLocal(ctx context.Context, dir, revision string) error {
	if err := i.retainedVolumes(ctx); err != nil {
		return err
	}
	if err := i.serviceCheck(ctx, true); err != nil {
		return err
	}
	if err := i.publication(ctx); err != nil {
		return err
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
	digest := sha256.Sum256(cert.Raw)
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"revision": revision, "origin": origin, "docker_loopback_only": i.PrivateIP == "", "database_network": "none", "messaging": i.Messaging, "memory_writable_and_indexed": true,
		"ready": true, "anonymous_owner_denied": true, "anonymous_agent_denied": true,
		"certificate_sha256": hex.EncodeToString(digest[:]), "certificate_expires": cert.NotAfter.UTC(),
		"system_trust": trustErr == nil, "agent_pairing": "not_checked",
	})
}
