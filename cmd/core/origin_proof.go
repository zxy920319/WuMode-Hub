package main

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

type originSigner interface {
	InstancePublic(uuid.UUID) ([]byte, error)
	ProveOrigin(uuid.UUID, string, []byte) ([]byte, error)
}

// A probe is anonymous. Its signature is useful only with an identity
// obtained earlier over the authenticated, trusted connection.
func (s *ownerServer) proveOrigin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge []byte `json:"challenge"`
	}
	if r.Method != "POST" || len(r.Header.Values("Cookie")) != 0 || len(r.Header.Values("Authorization")) != 0 || !readBody(w, r, &in) || len(in.Challenge) != 32 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	signer, ok := s.keys.(originSigner)
	if ok {
		signature, err := signer.ProveOrigin(s.store.Workspace, s.origin, in.Challenge)
		if err == nil {
			_ = json.NewEncoder(w).Encode(map[string]any{"signature": signature})
			return
		}
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]string{"machine_code": "identity_unavailable"})
}
