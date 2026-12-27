package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"github.com/zxy920319/WuMode-Hub/internal/compat"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/zxy920319/WuMode-Hub/migrations"
)

// Migration is an explicit operator step, never a side effect of serving HTTP.
func migrateOwner(ctx context.Context) error {
	store, err := ownerStore(ctx)
	if err != nil {
		return err
	}
	defer store.Pool.Close()
	db := stdlib.OpenDBFromPool(store.Pool)
	defer db.Close()
	provider, err := migrations.Provider(db)
	if err != nil {
		return err
	}
	_, err = provider.Up(ctx)
	return err
}

// Probe the selected TLS listener with the canonical HTTPS Host and SNI. Never
// follow redirects or consult an outbound proxy for an internal health check.
func ready(ctx context.Context) error {
	addr, err := listenerAddress()
	origin := compat.Getenv("WUMODE_OWNER_ORIGIN")
	if err != nil {
		return err
	}
	pem, err := os.ReadFile(compat.Getenv("WUMODE_OWNER_CERT"))
	if err != nil {
		return err
	}
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if !roots.AppendCertsFromPEM(pem) {
		return errors.New("invalid certificate")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", origin+"/api/v1/health/ready", nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.User != nil {
		return errors.New("invalid origin")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("not ready")
	}
	return nil
}
