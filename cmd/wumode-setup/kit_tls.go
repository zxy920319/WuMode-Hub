package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

var errTLS = errors.New("check the protected TLS volume, public certificate and expiration before retrying")

// This is an instance-specific leaf. Never install a trust anchor
// or put its private key in an archive, host file, argument or environment.
func newLeaf(now time.Time) ([]byte, []byte, error) {
	return hostLeaf(now, "127.0.0.1")
}
func hostLeaf(now time.Time, host string) ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	cert := &x509.Certificate{SerialNumber: serial, NotBefore: now.Add(-time.Minute), NotAfter: now.AddDate(0, 3, 0),
		IPAddresses: []net.IP{net.ParseIP(host)}, KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	defer clear(raw)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}), nil
}

func (i instance) publicTLS(ctx context.Context) ([]byte, error) {
	name := i.name("tls")
	got, err := docker(ctx, nil, "volume", "inspect", "--format", `{{index .Labels "wumode.install"}}`, name)
	if err != nil || got != i.Workspace.String() {
		return nil, errTLS
	}
	out, err := docker(ctx, nil, "run", "--rm", "--network=none", "--pull=never", "--read-only", "--user", "65534:65534",
		"-v", name+":/tls:ro", "--entrypoint", "sh", i.Postgres, "-ec",
		`[ "$(stat -c '%u:%a:%h:%F' /tls/key.pem)" = '65534:400:1:regular file' ]; cat /tls/cert.pem`)
	if err != nil {
		return nil, errTLS
	}
	block, rest := pem.Decode([]byte(out))
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
		return nil, errTLS
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	now := time.Now()
	if err != nil || cert.IsCA || cert.VerifyHostname(i.host()) != nil || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return nil, errTLS
	}
	return pem.EncodeToMemory(block), nil
}

func (i instance) verifyTLS(ctx context.Context, dir string) error {
	actual, err := i.publicTLS(ctx)
	if err != nil {
		return err
	}
	expected, err := os.ReadFile(filepath.Join(dir, "local-cert.pem"))
	if err != nil || !bytes.Equal(actual, expected) {
		return errTLS
	}
	return nil
}

func (i instance) localTLS(ctx context.Context, dir string) error {
	path := filepath.Join(dir, "local-cert.pem")
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return i.verifyTLS(ctx, dir)
	}
	name := i.name("tls")
	if _, err := docker(ctx, nil, "volume", "create", "--label", label+"="+i.Workspace.String(), name); err != nil {
		return errTLS
	}
	owner, err := docker(ctx, nil, "volume", "inspect", "--format", `{{index .Labels "wumode.install"}}`, name)
	if err != nil || owner != i.Workspace.String() {
		return errTLS
	}
	cert, key, err := hostLeaf(time.Now(), i.host())
	if err != nil {
		return errTLS
	}
	defer clear(key)
	pair := append(cert[:len(cert):len(cert)], key...)
	defer clear(pair)
	// A retry after publication only exports the existing public certificate.
	_, err = docker(ctx, bytes.NewReader(pair), "run", "--rm", "-i", "--network=none", "--pull=never", "-v", name+":/tls", "--entrypoint", "sh", i.Postgres, "-ec",
		`umask 077
 exec 9</tls
 flock -n 9
 if [ -f /tls/new-key ] && [ -f /tls/cert.pem ] && [ ! -e /tls/key.pem ]; then mv /tls/new-key /tls/key.pem; fi
 if [ -e /tls/key.pem ] && [ -e /tls/cert.pem ]; then cat >/dev/null; exit 0; fi
 [ ! -e /tls/key.pem ] && [ ! -e /tls/cert.pem ] || exit 1
 mkdir -p /tls/.new
 chmod 0700 /tls/.new
 cat > /tls/.new/in
 sed -n '1,/END CERTIFICATE/p' /tls/.new/in > /tls/.new/cert.pem
 sed -n '/BEGIN PRIVATE KEY/,$p' /tls/.new/in > /tls/.new/key.pem
 rm /tls/.new/in
 chown nobody /tls/.new/*.pem
 chmod 0400 /tls/.new/*.pem
 mv /tls/.new/key.pem /tls/new-key
 mv /tls/.new/cert.pem /tls/cert.pem
 mv /tls/new-key /tls/key.pem`)
	if err != nil {
		return errTLS
	}
	public, err := i.publicTLS(ctx)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errTLS
	}
	_, err = f.Write(public)
	if e := f.Close(); err != nil || e != nil {
		return errTLS
	}
	return nil
}
