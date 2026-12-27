package main

import (
	"encoding/json"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestMoveNotice(t *testing.T) {
	s := ownerServer{origin: "https://first.example"}
	makeNotice := func(d time.Duration, urls ...string) string {
		b, _ := json.Marshal(moveNotice{Origins: urls, Until: time.Now().Add(d)})
		return string(b)
	}
	for _, raw := range []string{"{}", makeNotice(time.Hour, s.origin), makeNotice(time.Hour, "http://old.test"), makeNotice(time.Hour, "https://a.test/path"), makeNotice(time.Hour, "https://a.test", "https://A.test"), makeNotice(time.Hour, "https://a.test:65536")} {
		if s.configureMove(raw) == nil {
			t.Fatal("invalid address")
		}
	}
	for _, d := range []time.Duration{time.Hour, -time.Hour} {
		if err := s.configureMove(makeNotice(d, "https://new.test", "https://stable.test:9000")); err != nil {
			t.Fatal(err)
		}
		key := uuid.New()
		a := s.candidates(key).(map[string]any)
		if (len(a["origins"].([]string)) == 2) != (d > 0) || a["source"] != s.origin || a["request_id"] != key || s.candidates(uuid.New()).(map[string]any)["request_id"] == key {
			t.Fatal("incorrect notification")
		}
	}
}
