package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestMonitorForDevice(t *testing.T) {
	ws, d := uuid.New(), uuid.New()
	t.Setenv("WUMODE_MONITOR_SIGNING_KEY", "")
	if monitorForDevice(ws, d, "hub.example") != nil {
		t.Fatal("must default off")
	}
	key := configureTestMonitor(t)
	grant := monitorForDevice(ws, d, "hub.example:9443")
	if grant == nil || monitorForDevice(ws, d, "other.example") != nil || monitorForDevice(ws, uuid.Nil, "hub.example") != nil {
		t.Fatal("wrong device or host scope")
	}
	tok, err := jwt.Parse(grant.Password, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer("wumode-monitor"), jwt.WithAudience("hub.example"), jwt.WithSubject(ws.String()+"."+d.String()), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		t.Fatal("invalid grant")
	}
	claims := tok.Claims.(jwt.MapClaims)
	expires, _ := claims.GetExpirationTime()
	if time.Until(expires.Time) > 150*time.Second || claims["username"] != grant.Username || !reflect.DeepEqual(claims["acl"], map[string]any{"sub": []any{"eq host/main/state"}}) {
		t.Fatal("wrong permissions")
	}
	t.Setenv("WUMODE_MONITOR_TOPIC", "host/+/state")
	if monitorForDevice(ws, d, "hub.example") != nil {
		t.Fatal("wildcard accepted")
	}
}

func configureTestMonitor(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "monitor.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WUMODE_MONITOR_SIGNING_KEY", file)
	t.Setenv("WUMODE_MONITOR_ADDRESS", "mqtts://hub.example:8883")
	t.Setenv("WUMODE_MONITOR_TOPIC", "host/main/state")
	return key
}
