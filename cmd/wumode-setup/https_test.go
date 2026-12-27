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
	"strconv"
	"testing"
	"time"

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
	tr.CloseIdleConnections()
	run(append(args, "restart", "core")...)
	run(append(args, "up", "--wait", "--wait-timeout", "40", "--pull", "never")...)
	check("/api/v1/health/ready", origin, nil, 200)
	check("/owner/sessions", origin, nil, 200)
	t.Logf("Docker loopback HTTPS %d: Owner accepted, wrong credential and origin rejected, browser cookie cannot authorize agent, database isolated", i.Port)
}
