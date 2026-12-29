package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/zxy920319/WuMode-Hub/internal/remote"
)

// Trust this single, short-lived test leaf in this process only.
func localFixture(t *testing.T) ([]byte, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(10 * time.Minute),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	p := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(p) {
		t.Fatal("invalid fixture certificate")
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(private)
	return append(p, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})...), roots
}

func checkLocalHTTPS(t *testing.T, ctx context.Context, i instance, secret []byte) {
	t.Helper()
	run := func(args ...string) string {
		t.Helper()
		out, err := docker(ctx, nil, args...)
		if err != nil {
			t.Fatalf("docker %s failed", args[0])
		}
		return out
	}
	cleanup := func(args ...string) {
		t.Helper()
		if _, err := docker(ctx, nil, args...); err != nil {
			t.Errorf("test cleanup failed: docker %s", args[0])
		}
	}
	cert := i.name("tls")
	run("volume", "create", "--label", label+"="+i.Workspace.String(), cert)
	defer cleanup("volume", "rm", cert)
	pair, roots := localFixture(t)
	defer clear(pair)
	if _, err := docker(ctx, bytes.NewReader(pair), "run", "--rm", "-i", "--pull=never", "--network=none", "-v", cert+":/tls", "--entrypoint", "sh", i.Postgres,
		"-ec", "umask 077; cat > /tls/key.pem; sed -n 1,/END.CERTIFICATE/p /tls/key.pem > /tls/cert.pem; chown nobody /tls/*.pem; chmod 0400 /tls/*.pem"); err != nil {
		t.Fatal("cannot create temporary TLS fixture")
	}
	t.Setenv("WUMODE_LOCAL_WORKSPACE", i.Workspace.String())
	t.Setenv("WUMODE_LOCAL_POSTGRES", i.Postgres)
	t.Setenv("WUMODE_LOCAL_CORE", i.Core)
	t.Setenv("WUMODE_LOCAL_PORT", strconv.Itoa(i.Port))
	args := []string{"compose", "-f", "../../deploy/local/compose.yaml", "-p", i.name("test")}
	defer cleanup(append(args, "down")...)
	run(append(args, "up", "--wait", "--wait-timeout", "40", "--pull", "never")...)
	db := run(append(args, "ps", "-q", "db")...)
	app := run(append(args, "ps", "-q", "core")...)
	if run("inspect", "--format", "{{.HostConfig.NetworkMode}}", db) != "none" || run("port", db) != "" {
		t.Fatal("database network must be disabled")
	}
	host := "127.0.0.1:" + strconv.Itoa(i.Port)
	origin := "https://" + host
	if run("port", app, "9443/tcp") != host {
		t.Fatal("expected only loopback publication")
	}
	// A client that hasn't established trust must fail before sending credentials.
	dialer := tls.Dialer{Config: &tls.Config{RootCAs: x509.NewCertPool(), MinVersion: tls.VersionTLS12}}
	conn, err := dialer.DialContext(ctx, "tcp", host)
	if err == nil {
		conn.Close()
		t.Fatal("accepted an untrusted local certificate")
	}
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Fatal("unexpected TLS rejection", err)
	}
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	defer tr.CloseIdleConnections()
	c := &http.Client{Jar: jar, Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	check := func(path, source string, payload []byte, want int) {
		t.Helper()
		method := "GET"
		if payload != nil {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", source)
		req.Header.Set("WuMode-Version", remote.Version)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		io.Copy(io.Discard, res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s: got %d want %d", path, res.StatusCode, want)
		}
	}
	check("/api/v1/health/ready", origin, nil, 200)
	check("/owner/sessions", origin, nil, 401)
	check("/owner/login", "https://wrong.invalid", []byte("{}"), 403)
	check("/owner/login", origin, []byte(`{"password":"wrong-credential"}`), 401)
	body, err := json.Marshal(map[string]string{"password": string(secret)})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(body)
	check("/owner/login", origin, body, 204)
	check("/owner/sessions", origin, nil, 200)
	check("/app/", origin, nil, 200)
	check(remote.Prefix+"status", origin, []byte("{}"), 401)
	project, ticket, file, version := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var csrf string
	request := func(path string, data any, expected ...int) []byte {
		t.Helper()
		method := "GET"
		var raw []byte
		if data != nil {
			method = "POST"
			raw, _ = json.Marshal(data)
		}
		req, e := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		res, e := c.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if (len(expected) == 0 && res.StatusCode/100 != 2) || (len(expected) > 0 && res.StatusCode != expected[0]) {
			t.Fatalf("%s returned %d", path, res.StatusCode)
		}
		b, e := io.ReadAll(res.Body)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	var session struct{ CSRF string }
	if json.Unmarshal(request("/owner/sessions", nil), &session) != nil || session.CSRF == "" {
		t.Fatal("missing CSRF")
	}
	csrf = session.CSRF
	request("/app/board/workspace", map[string]any{"Action": "project", "Project": project, "Name": "File test", "Key": "FILES", "Kind": "general"})
	request("/app/board", map[string]any{"Project": project, "ID": ticket, "Title": "File persistence"})
	files := func(kind string, task any) []byte {
		return request("/app/board/files", map[string]any{"kind": kind, "task": task, "request_id": uuid.New(), "project_id": project, "object_id": file})
	}
	original := []byte("persistent local attachment")
	files("put", map[string]any{"kind": "ticket", "target": ticket, "version_id": version, "data": original, "name": "proof.txt"})
	verify := func() {
		t.Helper()
		var got struct{ Context struct{ Data []byte } }
		if !bytes.Contains(files("list", map[string]any{"kind": "ticket", "target": ticket}), []byte(version.String())) || json.Unmarshal(files("get", map[string]any{"version_id": version}), &got) != nil || !bytes.Equal(got.Context.Data, original) {
			t.Fatal("lost file or task reference")
		}
	}
	verify()
	tr.CloseIdleConnections()
	run(append(args, "restart", "core")...)
	run(append(args, "up", "--wait", "--wait-timeout", "40", "--pull", "never")...)
	check("/api/v1/health/ready", origin, nil, 200)
	check("/owner/sessions", origin, nil, 200)
	verify()
	tr.CloseIdleConnections()
	run(append(args, "up", "--force-recreate", "--no-deps", "--wait", "--wait-timeout", "40", "--pull", "never", "core")...)
	if run(append(args, "ps", "-q", "core")...) == app {
		t.Fatal("Core not replaced")
	}
	verify()
	t.Log("Task attachment and bytes verified across restart and Core replacement")
	dirs := map[string]string{}
	for _, name := range []string{"CUSTOM", "NAS"} {
		dir := t.TempDir()
		dirs[name] = dir
		if e := os.Chmod(dir, 0777); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(filepath.Join(dir, ".wumode-volume"), []byte(name), 0644); e != nil {
			t.Fatal(e)
		}
		t.Setenv("WUMODE_FILE_"+name, dir)
		t.Setenv("WUMODE_FILE_"+name+"_VOLUME", name)
	}
	mounts, e := composeOverrides(false)
	if e != nil {
		t.Fatal(e)
	}
	tr.CloseIdleConnections()
	if _, e = docker(ctx, mounts, append(args, "-f", "-", "up", "--no-deps", "--wait", "--wait-timeout", "40", "--pull", "never", "core")...); e != nil {
		t.Fatal("mounts", e)
	}
	const settings = "/owner/file-storage"
	change := func(target string, n int) {
		t.Helper()
		var state struct {
			Proof, Active string
			Revision      int
		}
		m := map[string]any{"action": "test", "target": target, "revision": n}
		if json.Unmarshal(request(settings, m), &state) != nil || state.Proof == "" {
			t.Fatal("test failed")
		}
		m["action"], m["proof"] = "apply", state.Proof
		request(settings, m)
		if json.Unmarshal(request(settings, nil), &state) != nil || state.Active != target || state.Revision != n+1 {
			t.Fatal("save failed")
		}
		verify()
	}
	change("custom", 0)
	content := func(name string) string {
		return filepath.Join(dirs[name], "projects", project.String(), file.String(), version.String(), "content")
	}
	if b, e := os.ReadFile(content("CUSTOM")); e != nil || !bytes.Equal(b, original) {
		t.Fatal("custom directory missing copy")
	}
	file, version = uuid.New(), uuid.New()
	files("put", map[string]any{"kind": "ticket", "target": ticket, "version_id": version, "data": original, "name": "custom.txt"})
	if b, e := os.ReadFile(content("CUSTOM")); e != nil || !bytes.Equal(b, original) {
		t.Fatal("custom directory missing upload")
	}
	change("nas", 1)
	marker := filepath.Join(dirs["NAS"], ".wumode-volume")
	if e := os.Rename(marker, marker+".offline"); e != nil {
		t.Fatal(e)
	}
	file, version = uuid.New(), uuid.New()
	put := map[string]any{"kind": "put", "request_id": uuid.New(), "project_id": project, "object_id": file, "task": map[string]any{"kind": "ticket", "target": ticket, "version_id": version, "data": original, "name": "retry.txt"}}
	request("/app/board/files", put, 503)
	request("/app/board/edit", map[string]any{"Project": project, "ID": ticket, "Version": 1, "Request": uuid.New(), "Tags": []string{}, "Title": "File persistence", "Description": "Edited during outage"})
	if !bytes.Contains(request("/app/board/"+project.String(), nil), []byte("Edited during outage")) {
		t.Fatal("task edit lost during outage")
	}
	if _, e := os.Stat(content("CUSTOM")); !os.IsNotExist(e) {
		t.Fatal("silent fallback")
	}
	if e := os.Rename(marker+".offline", marker); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		request("/app/board/files", put)
	}
	if b, e := os.ReadFile(content("NAS")); e != nil || !bytes.Equal(b, original) {
		t.Fatal("NAS directory missing upload")
	}
	change("local", 2)
	t.Log("Server mounts, interrupted upload, retry and return to managed storage verified")
	t.Logf("Docker loopback HTTPS %d: Owner accepted, wrong credential and origin rejected, browser cookie cannot authorize agent, database isolated", i.Port)
}
