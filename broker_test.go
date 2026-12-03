package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type rig struct {
	*testing.T
	b              *broker
	a, beta, gamma Profile
}

func newRig(t *testing.T) *rig {
	dir := t.TempDir()
	db, e := openDB(filepath.Join(dir, "mesh.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	r := &rig{T: t, b: &broker{db: db, cfg: Config{"http://127.0.0.1:12345", "admin", "reader"}, stale: time.Minute}}
	for i, p := range []*Profile{&r.a, &r.beta, &r.gamma} {
		cwd := filepath.Join(dir, []string{"left", "right", "left"}[i])
		*p = r.must("admin", Request{Op: "join", Fields: Fields{"mission": "test", "cwd": cwd, "worktree": cwd}}).(Profile)
	}
	return r
}
func (r *rig) must(key string, q Request) any {
	r.Helper()
	v, e := r.b.run(key, q)
	if e != nil {
		r.Fatalf("%s: %v", q.Op, e)
	}
	return v
}
func (r *rig) denied(key string, q Request) {
	r.Helper()
	if _, e := r.b.run(key, q); e == nil {
		r.Fatalf("accepted %s", q.Op)
	}
}
func TestReservationRaceAndOwnership(t *testing.T) {
	r := newRig(t)
	q := Request{Op: "reserve", Type: "port", Name: "12345", TTL: 30, Text: "test"}
	var wg sync.WaitGroup
	winners := make(chan ResourceReservation, 3)
	for _, p := range []Profile{r.a, r.beta, r.gamma} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := r.b.run(p.Token, q)
			if e == nil {
				winners <- v.(ResourceReservation)
			}
		}()
	}
	wg.Wait()
	close(winners)
	if len(winners) != 1 {
		t.Fatal("expected one owner")
	}
	winner := <-winners
	for _, p := range []Profile{r.a, r.beta, r.gamma} {
		if p.Agent != winner.Owner {
			r.denied(p.Token, Request{Op: "release", Ref: winner.ID})
			r.denied(p.Token, Request{Op: "claim", Type: "port", Name: "012345"})
		}
	}
}
func TestScopeAndConflictLifecycle(t *testing.T) {
	r := newRig(t)
	q := Request{Op: "claim", Type: "directory", Name: "desktop/**"}
	r.must(r.a.Token, q)
	r.must(r.beta.Token, q)
	q.Name = "desktop-next"
	r.must(r.gamma.Token, q)
	conflicts := func() []ConflictRecord { return r.must("reader", Request{Op: "conflicts"}).([]ConflictRecord) }
	if len(conflicts()) != 0 {
		t.Fatal(conflicts())
	}
	c := r.must(r.gamma.Token, Request{Op: "claim", Type: "file", Name: "desktop/app.js"}).(ResourceClaim)
	if v := conflicts(); len(v) != 1 || v[0].Severity != "MEDIUM" {
		t.Fatal(v)
	}
	r.must(r.gamma.Token, Request{Op: "release", Ref: c.ID})
	if len(conflicts()) != 0 {
		t.Fatal("unresolved")
	}
	r.denied(r.a.Token, Request{Op: "claim", Type: "file", Name: "../escape"})
}
func TestStaleRecoveryExpiryAndRestart(t *testing.T) {
	r := newRig(t)
	q := Request{Op: "claim", Type: "emulator", Name: "emulator-5554"}
	r.must(r.a.Token, q)
	// Move the heartbeat clock, as would happen after a silent process loss.
	age := func(key string) {
		_, e := r.b.transact(func(j *journal) (any, error) {
			a, _ := get[AgentMirrorSnapshot](j, "agents", key)
			a.Heartbeat = now() - 120000
			j.put("agents", key, a)
			return nil, nil
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	age(r.a.Agent)
	leases := Request{Op: "reserve", Type: q.Type, Name: q.Name, TTL: 1, Text: "test"}
	l := r.must(r.beta.Token, leases).(ResourceReservation)
	r.must(r.a.Token, Request{Op: "heartbeat"})
	r.denied(r.a.Token, q)
	if r.must("reader", Request{Op: "claims"}).([]ResourceClaim)[0].State != "STALE" {
		t.Fatal("stale claim crossed a lease")
	}
	_, e := r.b.transact(func(j *journal) (any, error) { l.Expires = now() - 1; j.put("reservations", l.ID, l); return nil, nil })
	if e != nil {
		t.Fatal(e)
	}
	r.must(r.a.Token, q)
	if len(r.must("reader", Request{Op: "reservations"}).([]ResourceReservation)) != 0 {
		t.Fatal("expired lease remained")
	}
	_, e = r.b.transact(func(j *journal) (any, error) { j.sweep(r.b.stale, true); return nil, nil })
	if e != nil {
		t.Fatal(e)
	}
	for _, a := range r.must("reader", Request{Op: "agents"}).([]AgentMirrorSnapshot) {
		if a.Health != "STALE" {
			t.Fatal(a)
		}
	}
}
func TestDeltaAndAuthentication(t *testing.T) {
	r := newRig(t)
	q := Request{Op: "update", Fields: Fields{"operation": "BUILDING"}}
	r.must(r.a.Token, q)
	s := r.must("reader", Request{Op: "mirror"}).(map[string]any)
	r.must(r.a.Token, q)
	r.must(r.beta.Token, Request{Op: "heartbeat"})
	ds := r.must("reader", Request{Op: "events", After: s["cursor"].(int64)}).([]AgentMirrorDelta)
	if len(ds) != 0 {
		t.Fatal(ds)
	}
	q.Fields = Fields{"operation": "TESTING"}
	r.must(r.a.Token, q)
	ds = r.must("reader", Request{Op: "events", After: s["cursor"].(int64)}).([]AgentMirrorDelta)
	if len(ds) != 1 || string(ds[0].Data) != `{"operation":"TESTING"}` {
		t.Fatal(ds)
	}
	r.denied("reader", q)
	r.denied(r.a.Token, Request{Op: "stop"})
	r.denied("nobody", Request{Op: "status"})
	r.denied(r.a.Token, Request{Op: "update", Fields: Fields{"private_reasoning": "blocked"}})
	r.denied(r.a.Token, Request{Op: "ask", To: r.beta.Agent, Text: "api_key=synthetic-test-value"})
	if _, e := r.b.db.Exec("DELETE FROM events"); e == nil {
		t.Fatal("history mutable")
	}
}
func TestReviewHandoffAndReconciliation(t *testing.T) {
	r := newRig(t)
	q := Request{Op: "review", To: r.beta.Agent, Name: "manifest.json", Text: "Check provenance"}
	v := r.must(r.a.Token, q).(PeerReviewRequest)
	result := Request{Op: "review-result", Ref: v.ID, Text: "matched", Fields: Fields{"evidence": "manifest hash", "limitations": "manifest only", "action": "continue"}}
	r.denied(r.gamma.Token, result)
	r.must(r.beta.Token, result)
	r.denied(r.beta.Token, result)
	c := r.must(r.a.Token, Request{Op: "claim", Type: "emulator", Name: "test"}).(ResourceClaim)
	h := r.must(r.a.Token, Request{Op: "handoff", To: r.beta.Agent, Name: "report", Text: "verify", Ref: c.ID}).(HandoffRecord)
	ack := Request{Op: "ack", Ref: h.ID}
	r.denied(r.gamma.Token, ack)
	r.must(r.beta.Token, ack)
	r.denied(r.beta.Token, ack)
	if r.must("reader", Request{Op: "claims"}).([]ResourceClaim)[0].Owner != r.beta.Agent {
		t.Fatal("claim transfer")
	}
	m := r.must(r.a.Token, Request{Op: "message", To: r.beta.Agent, Type: "CLAIM", Text: "artifact matches"}).(AgentMessage)
	expected := digest("fixture")
	challenge := r.must(r.beta.Token, Request{Op: "challenge", Ref: m.ID, Text: "confirm digest", Name: expected}).(Challenge)
	q = Request{Op: "attest", Ref: challenge.ID, Name: digest("other"), Text: "second build"}
	if r.must(r.beta.Token, q).(Challenge).Status != "REJECTED" {
		t.Fatal("mismatch")
	}
	q.Name = expected
	q.Text = "first build"
	if r.must(r.a.Token, q).(Challenge).Status != "PARTIAL" {
		t.Fatal("lost contrary observation")
	}
}
func TestHTTPBoundary(t *testing.T) {
	r := newRig(t)
	for _, test := range []struct {
		host, origin, body string
		want               int
	}{{"other:12345", "", `{"op":"agents"}`, 403}, {"127.0.0.1:12345", "http://elsewhere", `{"op":"agents"}`, 403}, {"127.0.0.1:12345", "", `{"op":"agents","transcript":"x"}`, 400}, {"127.0.0.1:12345", "", `{"op":"agents"}`, 200}} {
		req := httptest.NewRequest("POST", "/v1", strings.NewReader(test.body))
		req.Host = test.host
		req.Header.Set("Origin", test.origin)
		req.Header.Set("Authorization", "Bearer reader")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.b.ServeHTTP(w, req)
		if w.Code != test.want {
			t.Fatal(w.Code)
		}
		if w.Code == 200 && !json.Valid(w.Body.Bytes()) {
			t.Fatal("invalid JSON")
		}
	}
}
