package main

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDockerLocalNetwork(t *testing.T) {
	for _, tc := range []struct {
		ips []string
		ok  bool
	}{
		{[]string{"127.0.0.1/8"}, false},
		{[]string{"127.0.0.1/8", "172.23.0.2/16", "::1/128"}, true},
		{[]string{"203.0.113.1/24"}, false},
		{[]string{"172.23.0.2/16", "10.0.0.2/24"}, false},
		{[]string{"fd00::1/64"}, false},
	} {
		var addrs []net.Addr
		for _, s := range tc.ips {
			ip, n, err := net.ParseCIDR(s)
			if err != nil {
				t.Fatal(err)
			}
			n.IP = ip
			addrs = append(addrs, n)
		}
		got, err := bridgeAddress(addrs)
		if tc.ok != (err == nil) || tc.ok && got != "172.23.0.2:9443" {
			t.Fatal(tc, got, err)
		}
	}
	t.Setenv("WUMODE_DOCKER_LOCAL", "")
	t.Setenv("WUMODE_CORE_ADDR", "0.0.0.0:9443")
	if _, err := listenerAddress(); err == nil {
		t.Fatal("relaxed default address policy")
	}
	t.Setenv("WUMODE_CORE_ADDR", "")
	t.Setenv("WUMODE_DOCKER_LOCAL", "1")
	t.Setenv("WUMODE_OWNER_ORIGIN", "https://127.0.0.1:9443")
	t.Setenv("WUMODE_OWNER_DATABASE", "fixture")
	t.Setenv("WUMODE_OWNER_WORKSPACE", "fixture")
	t.Setenv("WUMODE_OWNER_TAILSCALE_ID", "123")
	if _, err := listenerAddress(); err == nil || !strings.Contains(err.Error(), "Tailscale") {
		t.Fatal("mixed authentication accepted")
	}
}

func TestLocalCertificateWindow(t *testing.T) {
	s := httptest.NewTLSServer(nil)
	defer s.Close()
	cert := s.Certificate()
	pair := s.TLS.Certificates[0]
	if err := localCertificate(pair, cert.NotBefore); err != nil {
		t.Fatal(err)
	}
	if err := localCertificate(pair, cert.NotAfter); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatal(err)
	}
	if err := localCertificate(pair, cert.NotBefore.Add(-time.Hour)); err == nil || !strings.Contains(err.Error(), "not yet valid") {
		t.Fatal(err)
	}
	if err := localCertificate(tls.Certificate{}, time.Now()); err == nil {
		t.Fatal("missing certificate accepted")
	}
}

func TestLocalHealthHints(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{x509.CertificateInvalidError{Reason: x509.Expired}, "renew"},
		{x509.HostnameError{}, "127.0.0.1"},
		{x509.UnknownAuthorityError{}, "untrusted"},
		{fmt.Errorf("private"), "database"},
	} {
		hint := localHealthHint(fmt.Errorf("private: %w", tc.err))
		if !strings.Contains(hint, tc.want) || strings.Contains(hint, "private") {
			t.Fatal(hint)
		}
	}
}
