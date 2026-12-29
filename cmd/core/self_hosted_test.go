package main

import (
	"testing"
	"time"

	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

func TestMaintenanceMemory(t *testing.T) {
	p := localProgress{GitHead: "a", Head: "a", Writable: true}
	idx := db.MemorySyncStatus{Active: "a", Target: "a", Status: "succeeded"}
	check := func(want string) {
		t.Helper()
		if got := maintenanceMemory(p, idx); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	check("indexed")
	p.Pending = "b"
	check("pending")
	p.Pending = ""
	p.Writable = false
	check("read_only")
	p.GitHead = "b"
	check("pending")
	p.Head = "b"
	check("pending")
	idx.Status = "failed"
	check("unavailable")
}

func TestMaintenanceCertificate(t *testing.T) {
	now := time.Now()
	s := &ownerServer{}
	if m := s.maintenanceBase(now); m.Certificate != "unknown" || m.Expires != nil || m.Backup != "check_on_host" {
		t.Fatal("unobserved state")
	}
	s.certFrom = now.Add(-time.Hour)
	for days, want := range map[int]string{0: "outside_validity", 14: "renew_soon", 15: "within_validity"} {
		s.certUntil = now.Add(time.Duration(days) * 24 * time.Hour)
		if m := s.maintenanceBase(now); m.Certificate != want || m.Expires == nil || !m.Expires.Equal(s.certUntil) {
			t.Fatalf("wrong validity at %d days", days)
		}
	}
}
