package desktop

import (
	"bytes"
	"encoding/json"

	"github.com/google/uuid"
)

const LeaseSeconds int64 = 120

// Delivery is locked per execution by the storage adapter. Only the original
// proposal grant may deliver a job. Newer grants can acknowledge evidence only.
type Delivery struct {
	Current                       *Grant
	LiveUntil                     int64
	Original                      *Request
	AgentGrant                    uuid.UUID
	Withdrawn, Cancel, Declined   bool
	ModelReserved, ChangeReserved bool
	Commitment                    Hash
	History                       []Evidence
	Challenges                    []ID
}
type Evidence struct {
	Seq   int64
	Event string
}

// CanHandoff permits ordinary tickets and undispatched or declined plans.
// A dispatched plan must release the lease and prove a terminal outcome.
// Expiration, revocation and cancellation are not process-exit receipts.
func (d *Delivery) CanHandoff() bool {
	if d.Original == nil || d.Declined {
		return true
	}
	if !d.Withdrawn || len(d.History) == 0 {
		return false
	}
	switch d.History[len(d.History)-1].Event {
	case "stopped":
		return !d.ChangeReserved
	case "verified_change":
		return d.ChangeReserved
	case "exit_ok":
		return !d.ChangeReserved && !d.Cancel
	default:
		return false
	}
}

func (d *Delivery) status(now int64) Status {
	s := Status{Phase: "paired", CancelRequested: d.Cancel}
	if g := d.Current; g != nil {
		s.Epoch = g.Epoch
		s.Available = !d.Withdrawn && now >= g.Issued && now < max(g.Expires, d.LiveUntil)
		s.Phase = "offered"
	}
	if d.Original != nil {
		s.Phase = "dispatched"
	}
	if d.Declined {
		s.Phase = "declined"
		s.Available = false
	}
	if n := len(d.History); n > 0 {
		last := d.History[n-1]
		s.Phase = last.Event
		s.Sequence = last.Seq
	}
	return s
}

func (d *Delivery) Apply(p Plan, op string, body any, agent uuid.UUID, now, until int64) (any, error) {
	s := d.status(now)
	change := p.Capability == "codex_filter_change"
	if now >= until || !p.Valid() {
		return nil, Denied
	}
	// Task consent is bound to the exact approved plan. A recovery lease
	// can report the original outcome but cannot change that scope.
	if op != "cancel" && op != "withdraw" && op != "status" {
		capability, _ := json.Marshal(p.Capability)
		if r := d.Original; r != nil {
			if r.Grant.Offer.Target != p.Target || !bytes.Equal(r.Grant.Offer.Capability, capability) ||
				r.Request != p.Request || r.Approval != p.Approval || r.Worktree != p.Worktree ||
				r.Baseline != p.Baseline || r.Input != p.Input {
				return nil, Denied
			}
		} else if g := d.Current; g != nil && (g.Offer.Target != p.Target || !bytes.Equal(g.Offer.Capability, capability)) {
			return nil, Denied
		}
	}
	if d.Declined && op != "status" {
		if op == "decline" && equalGrant(body.(*Grant), d.Current) {
			return s, nil
		}
		return nil, Denied
	}
	switch op {
	case "status":
		return s, nil
	case "cancel":
		if d.Original == nil || (s.Phase == "exit_ok" && !change) || s.Phase == "verified_change" || s.Phase == "uncertain" {
			return nil, Denied
		}
		d.Cancel = true
		return d.status(now), nil
	case "offer":
		v := body.(*Offer)
		if v.Version != 1 || v.Challenge == (ID{}) || v.Target != p.Target {
			return nil, Denied
		}
		expected, _ := json.Marshal(p.Capability)
		if d.Original != nil {
			expected = Recovery(d.Original.Digest())
		}
		if !bytes.Equal(v.Capability, expected) {
			return nil, Denied
		}
		if s.Available {
			if v.Challenge == d.Current.Offer.Challenge {
				return d.Current, nil
			}
			return nil, Denied
		}
		for _, old := range d.Challenges {
			if old == v.Challenge {
				return nil, Denied
			}
		}
		d.Challenges = append(d.Challenges, v.Challenge)
		d.Current = &Grant{*v, uuid.New(), s.Epoch + 1, now, min(now+LeaseSeconds, until)}
		d.LiveUntil = d.Current.Expires
		d.Withdrawn = false
		return d.Current, nil
	case "dispatch":
		if agent == uuid.Nil || d.Cancel || !s.Available || *body.(*Plan) != p {
			return nil, Denied
		}
		if d.Original == nil {
			d.AgentGrant = agent
			d.Original = &Request{*d.Current, p.Request, p.Approval, p.Worktree, p.Baseline, p.Input}
		}
		return d.status(now), nil
	case "model-once", "apply-once":
		// Refuse ambiguous replays even with the original lease. A lost
		// response must be reconciled, never used to issue a second call.
		v, plain := body.(*Request)
		var proposed *Change
		if op == "apply-once" {
			proposed, _ = body.(*Change)
			if proposed == nil || proposed.Commitment == (Hash{}) {
				return nil, Denied
			}
			v = &proposed.Request
		} else if !plain || v == nil {
			return nil, Denied
		}
		if agent != uuid.Nil || d.AgentGrant == uuid.Nil || !s.Available || d.Cancel || d.Original == nil ||
			!equalGrant(&v.Grant, d.Current) || v.Digest() != d.Original.Digest() ||
			v.Request != p.Request || v.Approval != p.Approval || v.Input != p.Input ||
			v.Baseline != p.Baseline || v.Worktree != p.Worktree || v.Grant.Offer.Target != p.Target {
			return nil, Denied
		}
		if op == "apply-once" {
			if !change || !d.ModelReserved || d.ChangeReserved || s.Phase != "exit_ok" {
				return nil, Denied
			}
			d.ChangeReserved = true
			d.Commitment = proposed.Commitment
			return ChangeReservation{*proposed}, nil
		}
		if d.ModelReserved || s.Phase != "launch" || (!change && !p.NativeCheck() && p.Capability != "dsh_proposal") {
			return nil, Denied
		}
		d.ModelReserved = true
		return Reservation{*v}, nil
	case "decline":
		if !s.Available || d.Cancel || d.Original == nil || d.Original.Grant.Epoch != s.Epoch || len(d.History) != 0 || !equalGrant(body.(*Grant), d.Current) {
			return nil, Denied
		}
		d.Declined = true
		d.Withdrawn = true
		return d.status(now), nil
	case "poll", "withdraw":
		if !s.Available || !equalGrant(body.(*Grant), d.Current) {
			return nil, Denied
		}
		if op == "withdraw" {
			d.Withdrawn = true
			return d.status(now), nil
		}
		// A matching authenticated poll is a heartbeat. Keep the grant
		// bytes immutable: the request digest and receipts refer to them.
		// Never revive an expired generation or allow recovery to run work.
		if !d.Cancel && (d.Original == nil || d.Original.Grant.Epoch == s.Epoch) &&
			max(d.LiveUntil, d.Current.Expires)-now <= LeaseSeconds/2 {
			d.LiveUntil = min(now+LeaseSeconds, until)
		}
		if d.Cancel || d.Original == nil || d.Original.Grant.Epoch != s.Epoch || (s.Phase == "exit_ok" && !change) || s.Phase == "verified_change" || s.Phase == "uncertain" || s.Phase == "stopped" {
			return s, nil
		}
		return d.Original, nil
	case "receipt":
		r := body.(*Receipt)
		if !s.Available || d.Original == nil || r.Target != p.Target || r.Lease != d.Current.Lease || r.Epoch != s.Epoch || r.SourceLease != d.Original.Grant.Lease || r.SourceEpoch != d.Original.Grant.Epoch || r.Request != p.Request || r.Seq <= 0 {
			return nil, Denied
		}
		if r.Event == "apply_intent" || r.Event == "verified_change" {
			if !change || !d.ChangeReserved || d.Commitment == (Hash{}) || r.Commitment == nil || *r.Commitment != d.Commitment {
				return nil, Denied
			}
		} else if r.Commitment != nil {
			return nil, Denied
		}
		for _, old := range d.History {
			if old.Seq == r.Seq && old.Event == r.Event {
				return r, nil
			}
		}
		valid := transition(s.Phase, r.Event, d.Cancel)
		if p.NativeCheck() && r.Event == "result" && !d.ModelReserved {
			return nil, Denied
		}
		if change {
			if r.Event == "result" && !d.ModelReserved {
				return nil, Denied
			}
			if d.ChangeReserved {
				// A crash or cancellation after a write intent must remain
				// reconcilable without claiming success or reopening a slot.
				valid = (s.Phase == "exit_ok" && r.Event == "apply_intent") ||
					(s.Phase == "apply_intent" && (r.Event == "uncertain" || (!d.Cancel && r.Event == "verified_change")))
			}
		}
		if r.Seq <= s.Sequence || !valid {
			return nil, Denied
		}
		d.History = append(d.History, Evidence{r.Seq, r.Event})
		return r, nil
	}
	return nil, Denied
}
func equalGrant(a, b *Grant) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}
func transition(phase, event string, cancelled bool) bool {
	switch phase {
	case "dispatched", "intent", "approved", "launch", "result":
	default:
		return false
	}
	if event == "stopped" || event == "uncertain" {
		return true
	}
	if cancelled {
		return false
	}
	switch phase {
	case "dispatched":
		return event == "intent"
	case "intent":
		return event == "approved"
	case "approved":
		return event == "launch"
	case "launch":
		return event == "result"
	case "result":
		return event == "exit_ok"
	}
	return false
}
