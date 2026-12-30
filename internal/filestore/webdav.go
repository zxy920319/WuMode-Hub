package filestore

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Backend interface {
	Get(Key, string) ([]byte, error)
	Put(Key, []byte, string) error
}

type davConfig struct{ URL, Volume, User, Password, CA string }
type webDAV struct {
	davConfig
	ctx    context.Context
	client *http.Client
}

// A configured but unreadable secret must never select the local backend.
func WebDAV(ctx context.Context, file string) Backend {
	d := &webDAV{ctx: ctx}
	raw, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(raw, &d.davConfig) != nil {
		return d
	}
	u, err := url.Parse(d.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/") || d.Volume == "" || d.User == "" || d.Password == "" {
		return d
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(d.CA)) {
		return d
	}
	d.client = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return d
}

func (d *webDAV) request(method, name string, data []byte, dest string) ([]byte, int, error) {
	if d.client == nil {
		return nil, 0, Offline
	}
	req, err := http.NewRequestWithContext(d.ctx, method, d.URL+name, bytes.NewReader(data))
	if err != nil {
		return nil, 0, Offline
	}
	req.SetBasicAuth(d.User, d.Password)
	if method == "PUT" {
		req.Header.Set("If-None-Match", "*")
	}
	if method == "MOVE" {
		req.Header.Set("Destination", d.URL+dest)
		req.Header.Set("Overwrite", "F")
	}
	res, err := d.client.Do(req)
	if err != nil {
		return nil, 0, Offline
	}
	defer res.Body.Close()
	code := res.StatusCode
	switch code {
	case 200, 201, 204:
	case 405:
		if method != "MKCOL" {
			return nil, code, ReadOnly
		}
	case 403, 401:
		return nil, code, ReadOnly
	case 507:
		return nil, code, Full
	default:
		return nil, code, Offline
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, Limit+1))
	if err != nil || len(b) > Limit || (method == "GET" && code != 200) {
		return nil, code, Offline
	}
	return b, code, nil
}
func (d *webDAV) check(k Key) error {
	if k.Project == uuid.Nil || k.File == uuid.Nil || k.Version == uuid.Nil {
		return Offline
	}
	b, _, err := d.request("GET", ".wumode-volume", nil, "")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(b)) != d.Volume {
		return Offline
	}
	return nil
}
func (d *webDAV) read(name, hash string) ([]byte, error) {
	b, _, err := d.request("GET", name, nil, "")
	if err != nil {
		return nil, err
	}
	if Digest(b) != hash {
		return nil, Corrupt
	}
	return b, nil
}
func (d *webDAV) closeIdle() {
	if d.client != nil {
		d.client.CloseIdleConnections()
	}
}
func (d *webDAV) Get(k Key, hash string) ([]byte, error) {
	defer d.closeIdle()
	if err := d.check(k); err != nil {
		return nil, err
	}
	return d.read(k.Relative(), hash)
}
func (d *webDAV) Put(k Key, data []byte, hash string) error {
	defer d.closeIdle()
	if len(data) > Limit {
		return TooLarge
	}
	if Digest(data) != hash {
		return Corrupt
	}
	if err := d.check(k); err != nil {
		return err
	}
	dest := k.Relative()
	old, status, err := d.request("GET", dest, nil, "")
	if err == nil {
		if Digest(old) != hash {
			return Corrupt
		}
		return nil
	}
	if status != 404 {
		return err
	}
	dir := ""
	for _, part := range strings.Split(strings.TrimSuffix(dest, "/content"), "/") {
		dir += part + "/"
		if _, _, err = d.request("MKCOL", dir, nil, ""); err != nil {
			return err
		}
	}
	tmp := dir + ".pending-" + uuid.NewString()
	if _, _, err = d.request("PUT", tmp, data, ""); err != nil {
		return err
	}
	defer func() {
		if tmp != "" {
			_, _, _ = d.request("DELETE", tmp, nil, "")
		}
	}()
	if _, err = d.read(tmp, hash); err != nil {
		return err
	}
	if err = d.check(k); err != nil {
		return err
	}
	_, status, err = d.request("MOVE", tmp, nil, dest)
	if err != nil && status != 412 {
		return err
	}
	if err == nil {
		tmp = ""
	}
	_, err = d.read(dest, hash)
	return err
}
