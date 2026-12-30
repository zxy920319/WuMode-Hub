package main

import (
	"crypto/rsa"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Issue a separate, read-only broker credential after admission. The signing
// key is dedicated to telemetry and must never be the Hub's own session key.
type monitorGrant struct {
	Address  string `json:"address"`
	Topic    string `json:"topic"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func monitorForDevice(workspace, device uuid.UUID, host string) *monitorGrant {
	keyPath := os.Getenv("WUMODE_MONITOR_SIGNING_KEY")
	if keyPath == "" || device == uuid.Nil || workspace == uuid.Nil {
		return nil
	}
	address := os.Getenv("WUMODE_MONITOR_ADDRESS")
	topic := os.Getenv("WUMODE_MONITOR_TOPIC")
	u, err := url.Parse(address)
	origin, originErr := url.Parse("https://" + host)
	if err != nil || originErr != nil || u.Scheme != "mqtts" || u.Hostname() == "" || !strings.EqualFold(u.Hostname(), origin.Hostname()) ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil
	}
	if !strings.HasSuffix(topic, "/state") || len(topic) > 512 || strings.ContainsAny(topic, "+#$\x00\r\n") {
		return nil
	}
	raw, err := os.ReadFile(keyPath)
	if err != nil {
		return nil
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM(raw)
	if err != nil || key.N.BitLen() < 2048 {
		return nil
	}
	return signMonitor(workspace, device, address, topic, u.Hostname(), key)
}
func signMonitor(workspace, device uuid.UUID, address, topic, host string, key *rsa.PrivateKey) *monitorGrant {
	name := workspace.String() + "." + device.String()
	// Stable during normal lease renewals. Rotate before expiry.
	start := time.Now().UTC().Truncate(2 * time.Minute)
	claims := jwt.MapClaims{"iss": "wumode-monitor", "aud": host, "sub": name, "username": name,
		"iat": start.Unix(), "exp": start.Add(150 * time.Second).Unix(),
		"acl": map[string][]string{"sub": {"eq " + topic}}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		return nil
	}
	return &monitorGrant{address, topic, name, token}
}
