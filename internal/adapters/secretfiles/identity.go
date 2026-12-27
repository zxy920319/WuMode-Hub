package secretfiles

import (
	"crypto/ed25519"
	"github.com/google/uuid"
)

// Address changes retain the live generation. A fresh setup, a rotation
// of either key, or a different workspace must yield a different identity.
func (r *Runtime) instanceKey(workspace uuid.UUID) (ed25519.PrivateKey, error) {
	if r == nil || workspace == uuid.Nil || r.signing == (key{}) || r.verifier == (key{}) || r.signing == r.verifier {
		return nil, ErrKey
	}
	binding := mac(r.verifier, "wumode/instance/binding/v1\x00", workspace[:])
	seed := mac(r.signing, "wumode/instance/ed25519/v1\x00", binding[:])
	defer clear(seed[:])
	return ed25519.NewKeyFromSeed(seed[:]), nil
}

func (r *Runtime) InstancePublic(workspace uuid.UUID) ([]byte, error) {
	k, err := r.instanceKey(workspace)
	if err != nil {
		return nil, err
	}
	defer clear(k)
	return k.Public().(ed25519.PublicKey), nil
}

func (r *Runtime) ProveOrigin(workspace uuid.UUID, origin string, challenge []byte) ([]byte, error) {
	if len(challenge) != 32 || origin == "" {
		return nil, ErrKey
	}
	k, err := r.instanceKey(workspace)
	if err != nil {
		return nil, err
	}
	defer clear(k)
	return ed25519.Sign(k, append([]byte("wumode/origin/v1\x00"+origin+"\x00"), challenge...)), nil
}
