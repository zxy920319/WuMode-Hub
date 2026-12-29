package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestOwnerAppViews(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("public shell"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &ownerServer{app: &installedCalendar{root: root}}
	for _, old := range []string{"/app/classic/", "/app/classic"} {
		w := httptest.NewRecorder()
		if !s.shell(w, httptest.NewRequest(http.MethodGet, old, nil)) || w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != "/app/" {
			t.Fatalf("bookmark %s did not redirect to the workspace", old)
		}
		if s.shell(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, old, nil)) {
			t.Fatalf("retired route accepted POST %s", old)
		}
	}
	{
		path := "/app/"
		w := httptest.NewRecorder()
		if !s.shell(w, httptest.NewRequest(http.MethodGet, path, nil)) || w.Code != http.StatusOK || w.Body.String() != "public shell" {
			t.Fatalf("GET %s did not return the application shell (status %d)", path, w.Code)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Fatalf("GET %s is missing the shell policy", path)
		}
		if s.shell(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, nil)) {
			t.Fatalf("shell accepted POST %s", path)
		}
	}
	for _, path := range []string{"/app/classic/board", "/app/classic/data", "/app/classic/session"} {
		if s.shell(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil)) {
			t.Fatalf("unexpected public route %s", path)
		}
	}
}
