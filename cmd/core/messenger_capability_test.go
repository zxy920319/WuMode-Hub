package main

import (
	"net/http/httptest"
	"testing"
)

func TestExplicitMessengerDisable(t *testing.T) {
	t.Setenv("WUMODE_MESSENGER_ENABLED", "false")
	for _, path := range []string{"active", "unknown"} {
		w := httptest.NewRecorder()
		serveMessenger(w, httptest.NewRequest("GET", messengerPath+path, nil))
		if (w.Header().Get("X-WuMode-Messenger") == "disabled") != (path == "active") ||
			(path == "active" && w.Code != 503) {
			t.Fatal(path, w.Code, w.Header())
		}
	}
}
