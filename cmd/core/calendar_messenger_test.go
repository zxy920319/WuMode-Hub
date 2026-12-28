package main

import (
	"testing"
	"time"
)

func TestWasteClock(t *testing.T) {
	t.Setenv("WUMODE_COLLECTION_TIMEZONE", "Europe/Dublin")
	zone, err := collectionZone()
	if err != nil {
		t.Fatal(err)
	}
	for day, stamp := range map[string]string{"2026-03-30": "2026-03-29T18:00:00Z", "2026-10-26": "2026-10-25T19:00:00Z"} {
		due, end, err := wasteTimes(day, zone)
		if err != nil || due.Format(time.RFC3339) != stamp || end.Sub(due) != 5*time.Hour {
			t.Fatal(day, due, end, err)
		}
	}
}

func TestCollectionZone(t *testing.T) {
	t.Setenv("WITCHUP_COLLECTION_TIMEZONE", "Europe/Dublin")
	for _, invalid := range []string{"", "Local", "Not/AZone"} {
		t.Setenv("WUMODE_COLLECTION_TIMEZONE", invalid)
		if _, err := collectionZone(); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	for _, tc := range []struct{ zone, day, due, end string }{
		{"Asia/Kathmandu", "2027-01-01", "2026-12-31T13:15:00Z", "2026-12-31T18:15:00Z"},
		{"America/New_York", "2026-03-09", "2026-03-08T23:00:00Z", "2026-03-09T04:00:00Z"},
		{"America/Santiago", "2026-04-05", "2026-04-04T22:00:00Z", "2026-04-05T04:00:00Z"},
	} {
		t.Setenv("WUMODE_COLLECTION_TIMEZONE", tc.zone)
		zone, err := collectionZone()
		if err != nil {
			t.Fatal(err)
		}
		due, end, err := wasteTimes(tc.day, zone)
		if err != nil || due.Format(time.RFC3339) != tc.due || end.Format(time.RFC3339) != tc.end {
			t.Fatal(tc, due, end, err)
		}
	}
	zone, err := time.LoadLocation("Pacific/Apia")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := wasteTimes("2011-12-30", zone); err == nil {
		t.Fatal("skipped civil date")
	}
}
