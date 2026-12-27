package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	db "github.com/zxy920319/WuMode-Hub/internal/adapters/postgres"
)

type relocationFixture struct {
	testKeys
	key ed25519.PrivateKey
}

func (f relocationFixture) InstancePublic(uuid.UUID) ([]byte, error) {
	return f.key.Public().(ed25519.PublicKey), nil
}
func (f relocationFixture) ProveOrigin(_ uuid.UUID, origin string, c []byte) ([]byte, error) {
	return ed25519.Sign(f.key, append([]byte("wumode/origin/v1\x00"+origin+"\x00"), c...)), nil
}
func probeHub(t *testing.T, h *ownerServer, public []byte) {
	t.Helper()
	var nonce [32]byte
	rand.Read(nonce[:])
	probe := func(input any, header string, want int) []byte {
		t.Helper()
		body, _ := json.Marshal(input)
		r := httptest.NewRequest("POST", h.origin+"/remote/v1/origin-proof", bytes.NewReader(body))
		r.URL.Scheme, r.URL.Host = "", ""
		r.Header.Set("Origin", h.origin)
		r.Header.Set("WuMode-Version", "1")
		r.Header.Set("Content-Type", "application/json")
		if header != "" {
			r.Header.Set(header, "unexpected")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("probe status %d want %d", w.Code, want)
		}
		return w.Body.Bytes()
	}
	input := map[string]any{"challenge": nonce[:]}
	probe(input, "Cookie", 400)
	probe(input, "Authorization", 400)
	probe(map[string]any{"challenge": nonce[:31]}, "", 400)
	probe(map[string]any{"challenge": nonce[:], "origin": "https://other.test"}, "", 400)
	if public == nil {
		if !bytes.Contains(probe(input, "", 503), []byte("identity_unavailable")) {
			t.Fatal("missing diagnostic")
		}
		return
	}
	var result struct{ Signature []byte }
	if err := json.Unmarshal(probe(input, "", 200), &result); err != nil || len(public) != 32 || !ed25519.Verify(public, append([]byte("wumode/origin/v1\x00"+h.origin+"\x00"), nonce[:]...), result.Signature) {
		t.Fatal("proof failed")
	}
}
func TestOriginProofBoundary(t *testing.T) {
	h, err := ownerHandler(db.Owners{Workspace: uuid.New()}, "https://target.test:4000", "")
	if err != nil {
		t.Fatal(err)
	}
	probeHub(t, h, nil)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	h.keys = relocationFixture{key: priv}
	probeHub(t, h, pub)
}
