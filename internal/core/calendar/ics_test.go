package calendar

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestICS(t *testing.T) {
	for civil, want := range map[string]string{"2026-03-29T01:30:00": "2026-03-29T01:30:00Z", "2026-10-25T01:30:00": "2026-10-25T00:30:00Z"} {
		got, err := FeedTime(civil, "Europe/Dublin", false)
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	title := strings.Repeat("遛狗", 30) + ",;\r\nBEGIN:VEVENT"
	text := ICS([]AgendaEvent{{UID: "example@wumode", Title: title, Sequence: 4, Start: "2026-12-01", AllDay: true, Status: "skipped"}}, time.Now())
	for _, line := range strings.Split(text, "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) {
			t.Fatal(line)
		}
	}
	if strings.Count(text, "\r\nBEGIN:VEVENT") != 1 || !strings.Contains(text, "STATUS:CANCELLED") || !strings.Contains(strings.ReplaceAll(text, "\r\n ", ""), "\\,\\;\\nBEGIN:VEVENT") {
		t.Fatal(text)
	}
}
