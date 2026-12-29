package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"time"

	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"github.com/zxy920319/WuMode-Hub/internal/core"
)

// Docker forwards host loopback publications to the container bridge IP.
// Keep the default core.Address policy separate.
func listenerAddress() (string, error) {
	mode := compat.Getenv("WUMODE_DOCKER_LOCAL")
	if mode == "" {
		return core.Address(compat.Getenv("WUMODE_CORE_ADDR"))
	}
	_, tail := compat.LookupEnv("WUMODE_OWNER_TAILSCALE_ID")
	origin, err := url.Parse(compat.Getenv("WUMODE_OWNER_ORIGIN"))
	host := "127.0.0.1"
	if private := compat.Getenv("WUMODE_DOCKER_PRIVATE"); private != "" {
		ip, e := netip.ParseAddr(private)
		if !kitStorage() || e != nil || !ip.Is4() || (!ip.IsPrivate() && !netip.MustParsePrefix("100.64.0.0/10").Contains(ip)) {
			return "", errors.New("invalid private kit address")
		}
		host = private
	}
	if mode != "1" || tail || compat.Getenv("WUMODE_CORE_ADDR") != "" || compat.Getenv("WUMODE_OWNER_PROXY") != "" ||
		compat.Getenv("WUMODE_OWNER_DATABASE") == "" || compat.Getenv("WUMODE_OWNER_WORKSPACE") == "" ||
		err != nil || origin.Scheme != "https" || origin.Hostname() != host || origin.Port() == "" || origin.String() != "https://"+origin.Host {
		return "", errors.New("Docker local requires a dedicated HTTPS 127.0.0.1 origin with port, workspace and database, without a proxy or Tailscale")
	}
	if _, err := os.Stat("/.dockerenv"); err != nil {
		return "", errors.New("Docker local requires a dedicated container")
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return "", errors.New("cannot inspect Docker network")
	}
	return bridgeAddress(addrs)
}

func bridgeAddress(addrs []net.Addr) (string, error) {
	var selected netip.Addr
	for _, a := range addrs {
		prefix, err := netip.ParsePrefix(a.String())
		if err != nil {
			return "", errors.New("invalid container interface")
		}
		ip := prefix.Addr()
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		if selected.IsValid() || !ip.Is4() || !ip.IsPrivate() {
			return "", errors.New("attach only the dedicated private IPv4 bridge")
		}
		selected = ip
	}
	if !selected.IsValid() {
		return "", errors.New("missing private Docker bridge")
	}
	return net.JoinHostPort(selected.String(), "9443"), nil
}

func localCertificate(pair tls.Certificate, now time.Time) error {
	if len(pair.Certificate) == 0 {
		return errors.New("provide a local HTTPS certificate")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return errors.New("invalid local HTTPS certificate")
	}
	if now.Before(leaf.NotBefore) {
		return errors.New("certificate not yet valid: check the clock and start date")
	}
	if !now.Before(leaf.NotAfter) {
		return errors.New("certificate expired: renew the local certificate and restart Core")
	}
	host := compat.Getenv("WUMODE_DOCKER_PRIVATE")
	if host == "" {
		host = "127.0.0.1"
	}
	if leaf.VerifyHostname(host) != nil {
		return errors.New("certificate requires the selected IP subject alternative name")
	}
	return nil
}

// Keep certificate paths, raw errors and connection settings out of logs.
func localHealthHint(err error) string {
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	var unknown x509.UnknownAuthorityError
	switch {
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "local certificate outside validity window: check clock and renew certificate"
	case errors.As(err, &host):
		return "local certificate name mismatch: check the 127.0.0.1 IP subject alternative name"
	case errors.As(err, &unknown):
		return "local certificate untrusted: verify certificate chain and restart after replacement"
	default:
		return "local HTTPS not ready: check certificate mount, listener and database"
	}
}
