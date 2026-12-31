package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func sample() Plan {
	return Plan{Target{ID{1}, ID{2}, ID{3}, ID{4}, ID{5}, ID{6}, ID{7}, 11}, "dsh_proposal", ID{8}, ID{9}, Hash{10}, Hash{11}, Hash{12}}
}
func TestDeclineOnlyBeforeReceipts(t *testing.T) {
	p := sample()
	var s Delivery
	agent := uuid.New()
	o := Offer{1, p.Target, ID{15}, json.RawMessage(`"dsh_proposal"`)}
	apply := func(op string, v any, allow bool) any {
		t.Helper()
		out, err := s.Apply(p, op, v, agent, 50, 1000)
		if (err == nil) != allow {
			t.Fatal(op, err)
		}
		return out
	}
	g := apply("offer", &o, true).(*Grant)
	apply("decline", g, false)
	apply("dispatch", &p, true)
	bad := *g
	bad.Lease = ID{65}
	apply("decline", &bad, false)
	before := s
	for range 2 {
		st := apply("decline", g, true).(Status)
		if st.Phase != "declined" || st.Available || st.Sequence != 0 || st.CancelRequested {
			t.Fatal(st)
		}
	}
	apply("poll", g, false)
	apply("dispatch", &p, false)
	apply("cancel", &p.Target, false)
	apply("offer", &o, false)
	s = before
	apply("receipt", &Receipt{p.Target, g.Lease, 1, 1, g.Lease, p.Request, 1, "intent", nil}, true)
	apply("decline", g, false)
}
func TestStrictFrames(t *testing.T) {
	p := sample()
	b, _ := json.Marshal(p)
	if _, _, err := Parse("dispatch", b); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(string(b), "[1,0,", "[1,", 1),
		strings.Replace(string(b), "[1,0,", "[1,0,0,", 1),
		strings.Replace(string(b), "revision", "Revision", 1),
		strings.Replace(string(b), "{\"target\"", "{\"command\":true,\"target\"", 1),
		strings.Replace(string(b), "{\"target\"", "{\"target\":{},\"target\"", 1),
		string(b) + "{}",
	} {
		if _, _, err := Parse("dispatch", []byte(bad)); err == nil {
			t.Fatal("not canonical")
		}
	}
}
func TestCancelNotCompletion(t *testing.T) {
	p := sample()
	var s Delivery
	op := func(action string, body any, allow bool) any {
		t.Helper()
		v, err := s.Apply(p, action, body, uuid.Nil, 50, 1000)
		if (err == nil) != allow {
			t.Fatal(action, err)
		}
		return v
	}
	o := Offer{1, p.Target, ID{15}, json.RawMessage(`"dsh_proposal"`)}
	g := op("offer", &o, true).(*Grant)
	if g.Expires != 170 {
		t.Fatal("ttl")
	}
	if _, err := s.Apply(p, "dispatch", &p, uuid.New(), 50, 1000); err != nil {
		t.Fatal(err)
	}
	op("cancel", &p.Target, true)
	if st := op("poll", g, true).(Status); !st.CancelRequested || st.Phase != "dispatched" {
		t.Fatal(st)
	}
	r := Receipt{p.Target, g.Lease, 1, 1, g.Lease, p.Request, 10, "exit_ok", nil}
	op("receipt", &r, false)
	r.Event = "stopped"
	op("receipt", &r, true)
	op("receipt", &r, true)
	if len(s.History) != 1 || s.status(51).Phase != "stopped" {
		t.Fatal("duplicate")
	}
	r.Seq++
	op("receipt", &r, false)
	if _, err := s.Apply(p, "poll", g, uuid.Nil, 170, 1000); err == nil {
		t.Fatal("expired")
	}
}
func TestNoReissueOrDifferentRecovery(t *testing.T) {
	p := sample()
	var s Delivery
	agent := uuid.New()
	o := Offer{1, p.Target, ID{1}, json.RawMessage(`"dsh_proposal"`)}
	for _, op := range []struct {
		name string
		body any
	}{{"offer", &o}, {"dispatch", &p}, {"dispatch", &p}} {
		if _, err := s.Apply(p, op.name, op.body, agent, 1, 1000); err != nil {
			t.Fatal(err)
		}
	}
	prior := s.Original
	for _, cap := range []json.RawMessage{o.Capability, Recovery(Hash{2}), json.RawMessage(`"codex_proposal"`)} {
		v := Offer{1, p.Target, ID{2}, cap}
		if _, err := s.Apply(p, "offer", &v, uuid.Nil, 122, 1000); err == nil {
			t.Fatal("invalid recovery")
		}
	}
	v := Offer{1, p.Target, ID{2}, Recovery(prior.Digest())}
	g, err := s.Apply(p, "offer", &v, uuid.Nil, 122, 1000)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Apply(p, "poll", g, uuid.Nil, 123, 1000)
	if _, ok := got.(Status); !ok || err != nil || s.Original != prior {
		t.Fatal("redelivered")
	}
}

func TestSeparateChangeReservation(t *testing.T) {
	p := sample()
	p.Capability = "codex_filter_change"
	var d Delivery
	agent := uuid.New()
	post := func(op string, v any, who uuid.UUID, ok bool) any {
		t.Helper()
		result, err := d.Apply(p, op, v, who, 2, 1000)
		if (err == nil) != ok {
			t.Fatalf("unexpected %s in %s", op, d.status(2).Phase)
		}
		return result
	}
	g := post("offer", &Offer{1, p.Target, ID{1}, json.RawMessage(`"codex_filter_change"`)}, uuid.Nil, true).(*Grant)
	post("dispatch", &p, agent, true)
	request := *d.Original
	seal := Hash{37}
	proposal := Change{request, seal}
	ack := func(n int64, kind string, ok bool) {
		t.Helper()
		r := Receipt{p.Target, g.Lease, 1, 1, g.Lease, p.Request, n, kind, nil}
		if kind == "apply_intent" || kind == "verified_change" {
			post("receipt", &r, uuid.Nil, false)
			wrong := Hash{39}
			r.Commitment = &wrong
			post("receipt", &r, uuid.Nil, false)
			r.Commitment = &seal
		}
		post("receipt", &r, uuid.Nil, ok)
	}
	ack(1, "intent", true)
	ack(2, "approved", true)
	ack(3, "launch", true)
	ack(4, "result", false)
	post("model-once", &request, uuid.Nil, true)
	post("apply-once", &proposal, uuid.Nil, false)
	ack(4, "result", true)
	ack(5, "exit_ok", true)
	ack(6, "apply_intent", false)
	post("apply-once", &proposal, agent, false)
	post("apply-once", &request, uuid.Nil, false)
	post("apply-once", &Change{request, Hash{}}, uuid.Nil, false)
	raw, _ := json.Marshal(proposal)
	if target, _, err := Parse("apply-once", raw); err != nil || target != p.Target {
		t.Fatal("change scope")
	}
	bad := proposal
	bad.Request.Baseline[0]++
	post("apply-once", &bad, uuid.Nil, false)
	cancelled := d
	cancelled.Cancel = true
	if _, e := cancelled.Apply(p, "apply-once", &proposal, uuid.Nil, 2, 1000); e == nil {
		t.Fatal("cancelled")
	}
	if _, e := d.Apply(p, "apply-once", &proposal, uuid.Nil, g.Expires, 1000); e == nil {
		t.Fatal("expired")
	}
	proof := post("apply-once", &proposal, uuid.Nil, true).(ChangeReservation)
	if proof.Change.Request.Digest() != request.Digest() || proof.Change.Commitment != seal {
		t.Fatal("unbound proof")
	}
	post("apply-once", &proposal, uuid.Nil, false)
	ack(7, "verified_change", false)
	ack(6, "apply_intent", true)
	saved, _ := json.Marshal(d)
	post("cancel", &p.Target, agent, true)
	ack(7, "verified_change", false)
	ack(7, "uncertain", true)
	post("apply-once", &proposal, uuid.Nil, false)
	d = Delivery{}
	if err := json.Unmarshal(saved, &d); err != nil {
		t.Fatal(err)
	}
	post("apply-once", &proposal, uuid.Nil, false)
	ack(7, "verified_change", true)
	post("cancel", &p.Target, agent, false)
	post("apply-once", &proposal, uuid.Nil, false)
	post("model-once", &request, uuid.Nil, false)
}

func TestModelSlotBoundToSingleLiveLaunch(t *testing.T) {
	p := sample()
	var state Delivery
	o := Offer{1, p.Target, ID{1}, json.RawMessage(`"dsh_proposal"`)}
	agent := uuid.New()
	post := func(op string, input any, who uuid.UUID) any {
		t.Helper()
		v, err := state.Apply(p, op, input, who, 2, 1000)
		if err != nil {
			t.Fatal(op, err)
		}
		return v
	}
	g := post("offer", &o, uuid.Nil).(*Grant)
	post("dispatch", &p, agent)
	request := *state.Original
	reject := func(d Delivery, v Request, who uuid.UUID, now int64) {
		t.Helper()
		before, _ := json.Marshal(d)
		if _, err := d.Apply(p, "model-once", &v, who, now, 1000); err == nil {
			t.Fatal("unbound reservation")
		}
		after, _ := json.Marshal(d)
		if string(before) != string(after) {
			t.Fatal("rejection changed state")
		}
	}
	for i, phase := range []string{"intent", "approved", "launch"} {
		reject(state, request, uuid.Nil, 2)
		post("receipt", &Receipt{p.Target, g.Lease, 1, 1, g.Lease, p.Request, int64(i + 1), phase, nil}, uuid.Nil)
	}
	for _, change := range []func(*Request){
		func(v *Request) { v.Input[0]++ }, func(v *Request) { v.Approval[0]++ }, func(v *Request) { v.Request[0]++ },
		func(v *Request) { v.Grant.Epoch++ }, func(v *Request) { v.Baseline[0]++ }, func(v *Request) { v.Worktree[0]++ },
	} {
		v := request
		change(&v)
		reject(state, v, uuid.Nil, 2)
	}
	reject(state, request, agent, 2)
	reject(state, request, uuid.Nil, g.Expires)
	stopped := state
	stopped.Cancel = true
	reject(stopped, request, uuid.Nil, 2)
	stopped = state
	stopped.Withdrawn = true
	reject(stopped, request, uuid.Nil, 2)
	raw, _ := json.Marshal(request)
	target, _, err := Parse("model-once", raw)
	if err != nil || target != p.Target {
		t.Fatal("framing")
	}
	if _, _, err := Parse("model-once", append([]byte(`{"url":"no",`), raw[1:]...)); err == nil {
		t.Fatal("endpoint accepted")
	}
	result := post("model-once", &request, uuid.Nil).(Reservation)
	if result.Reserved.Digest() != request.Digest() || state.status(2).Phase != "launch" {
		t.Fatal("wrong reservation or premature result")
	}
	persisted, _ := json.Marshal(state)
	var reopened Delivery
	if json.Unmarshal(persisted, &reopened) != nil {
		t.Fatal("round trip")
	}
	reject(reopened, request, uuid.Nil, 3)
	post("cancel", &p.Target, agent)
	post("receipt", &Receipt{p.Target, g.Lease, 1, 1, g.Lease, p.Request, 4, "stopped", nil}, uuid.Nil)
	reject(state, request, uuid.Nil, 3)
}

func TestTaskScopeCannotMoveAcrossPlans(t *testing.T) {
	plan := sample()
	var state Delivery
	o := Offer{1, plan.Target, ID{1}, json.RawMessage(`"dsh_proposal"`)}
	agent := uuid.New()
	value, err := state.Apply(plan, "offer", &o, uuid.Nil, 2, 1000)
	if err != nil {
		t.Fatal(err)
	}
	g := value.(*Grant)
	changed := plan
	changed.Capability = "codex_filter_change"
	copyState := state
	if _, err = copyState.Apply(changed, "dispatch", &changed, agent, 3, 1000); err == nil {
		t.Fatal("different purpose accepted")
	}
	if _, err = state.Apply(plan, "dispatch", &plan, agent, 3, 1000); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Plan){
		func(p *Plan) { p.Target.Device[0]++ }, func(p *Plan) { p.Target.Execution[0]++ },
		func(p *Plan) { p.Target.Snapshot[0]++ }, func(p *Plan) { p.Worktree[0]++ },
		func(p *Plan) { p.Input[0]++ }, func(p *Plan) { p.Approval[0]++ },
		func(p *Plan) { p.Capability = "codex_filter_change" },
	} {
		next := plan
		mutate(&next)
		if _, err = state.Apply(next, "poll", g, uuid.Nil, 4, 1000); err == nil {
			t.Fatal("changed plan retained access")
		}
	}
	if _, err = state.Apply(plan, "poll", g, uuid.Nil, 4, 1000); err != nil {
		t.Fatal(err)
	}
	if _, err = state.Apply(plan, "poll", g, uuid.Nil, g.Expires, 1000); err == nil {
		t.Fatal("task consent extended lease")
	}
}

func TestConsentSurvivesLeaseRotationAndActivePolls(t *testing.T) {
	p := sample()
	var s Delivery
	const limit int64 = 200000
	o := Offer{1, p.Target, ID{1}, json.RawMessage(`"dsh_proposal"`)}
	var g *Grant
	for i := 1; i <= 40; i++ {
		o.Challenge = ID{byte(i)}
		v, err := s.Apply(p, "offer", &o, uuid.Nil, int64(i)*2000, limit)
		if err != nil {
			t.Fatal(i, err)
		}
		g = v.(*Grant)
	}
	now := int64(80000)
	if _, err := s.Apply(p, "dispatch", &p, uuid.New(), now, limit); err != nil {
		t.Fatal(err)
	}
	original := s.Original.Digest()
	for step := int64(0); step <= 86400; step += 50 {
		v, err := s.Apply(p, "poll", g, uuid.Nil, now+step, limit)
		if err != nil || v.(*Request).Digest() != original {
			t.Fatal(step, err)
		}
	}
	if _, err := s.Apply(p, "poll", g, uuid.Nil, now+86521, limit); err == nil {
		t.Fatal("expired lease revived")
	}
	recovery := Offer{1, p.Target, ID{99}, Recovery(original)}
	v, err := s.Apply(p, "offer", &recovery, uuid.Nil, now+86522, limit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(p, "poll", v, uuid.Nil, now+86523, limit); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(p, "poll", g, uuid.Nil, now+86523, limit); err == nil {
		t.Fatal("old generation")
	}
	if _, err = s.Apply(p, "poll", v, uuid.Nil, limit, limit); err == nil {
		t.Fatal("explicit end ignored")
	}
}
