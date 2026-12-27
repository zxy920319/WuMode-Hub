package secretfiles

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/google/uuid"
)

func TestOriginContinuity(t *testing.T) {
	var current Runtime
	rand.Read(current.signing[:])
	rand.Read(current.verifier[:])
	w := uuid.New()
	pin, err := current.InstancePublic(w)
	if err != nil {
		t.Fatal(err)
	}
	var challenge [32]byte
	rand.Read(challenge[:])
	origin := "https://new.test:1234"
	sig, err := current.ProveOrigin(w, origin, challenge[:])
	if err != nil {
		t.Fatal(err)
	}
	verify := func(k []byte, url string) bool {
		return ed25519.Verify(k, append([]byte("wumode/origin/v1\x00"+url+"\x00"), challenge[:]...), sig)
	}
	if !verify(pin, origin) || verify(pin, "https://old.test") {
		t.Fatal("origin binding")
	}
	other, _ := current.InstancePublic(uuid.New())
	if verify(other, origin) {
		t.Fatal("workspace binding")
	}
	for _, replace := range []bool{false, true} {
		clone := current
		if replace {
			rand.Read(clone.signing[:])
		} else {
			rand.Read(clone.verifier[:])
		}
		key, _ := clone.InstancePublic(w)
		if verify(key, origin) {
			t.Fatal("fresh generation verified")
		}
	}
	challenge[0] ^= 1
	if verify(pin, origin) {
		t.Fatal("replayed challenge")
	}
	if _, err := new(Runtime).ProveOrigin(w, origin, challenge[:]); err == nil {
		t.Fatal("missing keys")
	}
}
