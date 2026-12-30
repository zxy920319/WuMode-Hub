package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoteVersion(t *testing.T) {
	for _, header := range []string{"WuMode-Version", "Witchup-Version"} {
		for _, v := range []string{"", "0", "2"} {
			req := httptest.NewRequest("POST", "https://core.test/remote/v1/status", nil)
			req.Header.Set(header, v)
			w := httptest.NewRecorder()
			new(ownerServer).remote(w, req)
			if w.Code != 426 || w.Header().Get("WuMode-Version") != "1" || w.Header().Get("Witchup-Version") != "" {
				t.Fatal("client version was not rejected")
			}
		}
	}
}

func TestRemoteVersionRequiresSingleCurrentHeader(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []string
		reject bool
	}{
		{"WuMode-Version", []string{"1"}, false},
		{"Witchup-Version", []string{"1"}, true},
		{"WuMode-Version", []string{"1", "1"}, true},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://core.test/remote/v1/status", nil)
		req.Header.Set("Content-Type", "application/json")
		for _, v := range tc.values {
			req.Header.Add(tc.name, v)
		}
		w := httptest.NewRecorder()
		new(ownerServer).remote(w, req)
		if (w.Code == http.StatusUpgradeRequired) != tc.reject {
			t.Fatalf("incorrect protocol response for %s: %d", tc.name, w.Code)
		}
	}
}
