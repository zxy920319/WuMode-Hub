package main

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

type moveNotice struct {
	Origins []string  `json:"origins"`
	Until   time.Time `json:"until"`
}

// Only an authenticated agent that asks for a notice receives addresses.
// Never call the advertised endpoints from the server.
func (s *ownerServer) configureMove(raw string) error {
	s.moveNotice = nil
	if raw == "" {
		return nil
	}
	bad := errors.New("invalid WUMODE_MOVE_NOTICE: set until and one to five distinct HTTPS origins")
	var n moveNotice
	if len(raw) > 4096 || json.Unmarshal([]byte(raw), &n) != nil || n.Until.IsZero() || len(n.Origins) < 1 || len(n.Origins) > 5 {
		return bad
	}
	seen := map[string]bool{strings.ToLower(s.origin): true}
	for _, origin := range n.Origins {
		if len(origin) > 300 || validHubOrigin(origin) != nil || seen[strings.ToLower(origin)] {
			return bad
		}
		seen[strings.ToLower(origin)] = true
	}
	s.moveNotice = &n
	return nil
}
func (s *ownerServer) candidates(key uuid.UUID) any {
	result := map[string]any{"request_id": key, "source": s.origin, "origins": []string{}}
	if n := s.moveNotice; n != nil && time.Now().Before(n.Until) {
		result["origins"] = n.Origins
		result["until"] = n.Until
	}
	return result
}
