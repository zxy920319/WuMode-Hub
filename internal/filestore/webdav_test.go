package filestore

import (
	"encoding/json"
	"encoding/pem"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestWebDAV(t *testing.T) {
	objects := map[string][]byte{"/files/.witchup-volume": []byte("vol")}
	fail := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		if u != "test" || p != "secret" || !strings.HasPrefix(r.URL.Path, "/files/") {
			w.WriteHeader(403)
			return
		}
		name := r.URL.Path
		switch r.Method {
		case "GET":
			if b, ok := objects[name]; ok {
				w.Write(b)
			} else {
				w.WriteHeader(404)
			}
		case "DELETE":
			delete(objects, name)
			w.WriteHeader(204)
		case "MKCOL":
			w.WriteHeader(405)
		case "PUT":
			if fail != 0 {
				w.WriteHeader(fail)
				return
			}
			objects[name], _ = io.ReadAll(r.Body)
			w.WriteHeader(201)
		case "MOVE":
			dest := strings.TrimPrefix(r.Header.Get("Destination"), "https://"+r.Host)
			if _, ok := objects[dest]; ok || r.Header.Get("Overwrite") != "F" {
				w.WriteHeader(412)
				return
			}
			objects[dest] = objects[name]
			delete(objects, name)
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	cert := server.Certificate()

	cfg, _ := json.Marshal(davConfig{server.URL + "/files/", "vol", "test", "secret", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))})
	file := t.TempDir() + "/config"
	if err := os.WriteFile(file, cfg, 0600); err != nil {
		t.Fatal(err)
	}
	s := WebDAV(t.Context(), file)
	k := Key{uuid.New(), uuid.New(), uuid.New()}
	data := []byte("original")
	h := Digest(data)
	for code, want := range map[int]error{507: Full, 403: ReadOnly, 302: Offline} {
		fail = code
		if err := Probe(s, true); err != want {
			t.Fatal("probe", code, err)
		}
		if err := s.Put(k, data, h); err != want {
			t.Fatal(code, err)
		}
	}
	fail = 0
	if err := Probe(s, true); err != nil || len(objects) != 1 {
		t.Fatal("probe cleanup", err)
	}
	for range 2 {
		if err := s.Put(k, data, h); err != nil {
			t.Fatal(err)
		}
	}
	if s.Put(k, nil, Digest(nil)) != Corrupt {
		t.Fatal("overwrite")
	}
	if _, err := s.Get(k, h); err != nil {
		t.Fatal(err)
	}
	objects["/files/.witchup-volume"] = []byte("wrong")
	if s.Put(k, data, h) != Offline {
		t.Fatal("wrong volume")
	}
	if WebDAV(t.Context(), "").Put(k, data, h) != Offline {
		t.Fatal("missing config")
	}
}
