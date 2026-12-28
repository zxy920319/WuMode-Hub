package main

import (
	"github.com/google/uuid"
	"os"
	"testing"
	"time"
)

func TestMobileRecoveryBrowser(t *testing.T) {
	if os.Getenv("WUMODE_TEST_MOBILE_RECOVERY") != "1" {
		t.Skip("requires built PWA, browser and temporary database")
	}
	runWorkspaceSetupBrowser(t)
}
func TestMobileRecoveryLinks(t *testing.T) {
	var l recoveryLinks
	p := uuid.New()
	now := time.Now()
	old, _ := l.issue(p, now)
	code, until := l.issue(p, now)
	if code == old || len(code) != 43 || until.Sub(now) != 5*time.Minute {
		t.Fatal("invalid regenerated code")
	}
	for _, bad := range []string{old, code[1:], code + "x"} {
		if _, ok := l.lookup(bad, now, true); ok {
			t.Fatal("accepted invalid token")
		}
	}
	if _, ok := l.lookup(code, until, true); ok {
		t.Fatal("accepted expired token")
	}
	code, _ = l.issue(p, now)
	if id, ok := l.lookup(code, now, false); !ok || id != p {
		t.Fatal("inspection failed")
	}
	results := make(chan bool, 16)
	for range 16 {
		go func() { id, ok := l.lookup(code, now, true); results <- ok && id == p }()
	}
	wins := 0
	for range 16 {
		if <-results {
			wins++
		}
	}
	if wins != 1 {
		t.Fatal("successful consumptions", wins)
	}
}
