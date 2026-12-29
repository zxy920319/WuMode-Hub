package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"testing"
	"time"
)

func TestPrivateSelection(t *testing.T) {
	for _, host := range []string{"", "0.0.0.0", "127.0.0.1", "169.254.1.1", "8.8.8.8", "100.128.0.1", "::1", "::ffff:192.168.1.2", "localhost", "10.0.0.1:99"} {
		if privateIP(host) || checkServerIP(host) == nil {
			t.Fatalf("accepted %q", host)
		}
	}
	for _, host := range []string{"10.1.2.3", "172.16.0.1", "192.168.0.1", "100.64.2.3"} {
		if !privateIP(host) {
			t.Fatal(host)
		}
		pub, key, e := hostLeaf(time.Now(), host)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tls.X509KeyPair(pub, key); e != nil {
			t.Fatal(e)
		}
		block, _ := pem.Decode(pub)
		cert, e := x509.ParseCertificate(block.Bytes)
		if e != nil || cert.VerifyHostname(host) != nil || cert.VerifyHostname("127.0.0.1") == nil {
			t.Fatal("unexpected IP SAN")
		}
	}
	t.Setenv("WUMODE_SERVER_IP", "0.0.0.0")
	if _, e := (kit{}).selection("--private"); e == nil {
		t.Fatal("public bind allowed")
	}
	if _, e := (kit{}).selection("--offline-messaging"); e == nil {
		t.Fatal("missing add-on accepted")
	}
	k := kit{Messaging: true, Messenger: "m", Broker: "b"}
	local, e := k.selection("--offline")
	if e != nil || local.host() != "127.0.0.1" || local.Messaging {
		t.Fatal("local defaults changed")
	}
	selected, e := k.selection("--offline-messaging")
	if e != nil || !selected.Messaging || selected.Messenger != "m" || selected.Broker != "b" {
		t.Fatal("selection lost")
	}
	ports := portBindings{"9443/tcp": {{HostIP: "192.168.1.7", HostPort: "9443"}}}
	if !ports.only("192.168.1.7", 9443) || ports.loopbackOnly(9443) || ports.only("192.168.1.8", 9443) {
		t.Fatal("binding mismatch")
	}
}
