package postgres

import (
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestTicketSnapshotBoundaries(t *testing.T) {
	var p ticketPool
	s := ticketSnapshot{rows: map[uuid.UUID]ticketStamp{uuid.New(): {}}}
	token := p.save(s)
	if _, ok := p.load(token, [32]byte{1}); ok {
		t.Fatal("different identity")
	}
	if _, ok := p.load(token, s.scope); !ok {
		t.Fatal("lost entry")
	}
	expired := s
	expired.expires = time.Now().Add(-time.Second)
	p.entries[token] = expired
	if _, ok := p.load(token, s.scope); ok {
		t.Fatal("expired")
	}
	for range 130 {
		p.save(s)
	}
	if len(p.entries) != 128 || p.size != 128 {
		t.Fatal("unbounded entries")
	}
	if _, ok := p.entries[token]; ok {
		t.Fatal("oldest entry retained")
	}
	p.size = rowBudget
	p.save(s)
	if len(p.entries) != 128 || p.size > rowBudget {
		t.Fatal("row cap exceeded")
	}
}
