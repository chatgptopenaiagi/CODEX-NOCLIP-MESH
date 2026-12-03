package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// A unit of work records the first storage error. The broker only commits when
// both the operation and every journal/projection write have succeeded.
type journal struct {
	tx  *sql.Tx
	err error
}

func (j *journal) fail(e error) {
	if j.err == nil {
		j.err = e
	}
}
func (j *journal) exec(q string, args ...any) {
	if j.err == nil {
		_, e := j.tx.Exec(q, args...)
		j.fail(e)
	}
}
func (j *journal) event(who, kind string, data any) int64 {
	if j.err != nil {
		return 0
	}
	r, e := j.tx.Exec("INSERT INTO events(at,agent,kind,data) VALUES(?,?,?,?)", now(), who, kind, string(pack(data)))
	j.fail(e)
	if e != nil {
		return 0
	}
	i, e := r.LastInsertId()
	j.fail(e)
	return i
}
func (j *journal) put(bucket, key string, v any) {
	j.exec("INSERT INTO records(bucket,id,doc) VALUES(?,?,?) ON CONFLICT(bucket,id) DO UPDATE SET doc=excluded.doc", bucket, key, string(pack(v)))
}
func (j *journal) drop(bucket, key string) {
	j.exec("DELETE FROM records WHERE bucket=? AND id=?", bucket, key)
}
func get[T any](j *journal, bucket, key string) (T, bool) {
	var t T
	var b string
	e := j.tx.QueryRow("SELECT doc FROM records WHERE bucket=? AND id=?", bucket, key).Scan(&b)
	if errors.Is(e, sql.ErrNoRows) {
		return t, false
	}
	if e == nil {
		e = json.Unmarshal([]byte(b), &t)
	}
	j.fail(e)
	return t, e == nil
}
func list[T any](j *journal, bucket string, limit int) []T {
	out := []T{}
	rows, e := j.tx.Query("SELECT doc FROM records WHERE bucket=? ORDER BY rowid DESC LIMIT ?", bucket, limit)
	if e != nil {
		j.fail(e)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		var t T
		e = rows.Scan(&s)
		if e == nil {
			e = json.Unmarshal([]byte(s), &t)
		}
		if e != nil {
			j.fail(e)
			break
		}
		out = append(out, t)
	}
	j.fail(rows.Err())
	return out
}
func (j *journal) deltas(after int64, latest bool) []AgentMirrorDelta {
	order := "ASC"
	if latest {
		order = "DESC"
	}
	rows, e := j.tx.Query("SELECT id,at,agent,kind,data FROM events WHERE id>? ORDER BY id "+order+" LIMIT 100", after)
	out := []AgentMirrorDelta{}
	if e != nil {
		j.fail(e)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var d AgentMirrorDelta
		var b string
		e = rows.Scan(&d.ID, &d.At, &d.Agent, &d.Kind, &b)
		if e != nil {
			j.fail(e)
			break
		}
		d.Data = json.RawMessage(b)
		out = append(out, d)
	}
	j.fail(rows.Err())
	return out
}
func (j *journal) cursor() int64 {
	var n int64
	j.fail(j.tx.QueryRow("SELECT coalesce(max(id),0) FROM events").Scan(&n))
	return n
}
func openDB(path string) (*sql.DB, error) {
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec(`PRAGMA busy_timeout=5000;
 PRAGMA journal_mode=WAL;
 CREATE TABLE IF NOT EXISTS records(bucket TEXT NOT NULL,id TEXT NOT NULL,doc TEXT NOT NULL CHECK(json_valid(doc)),PRIMARY KEY(bucket,id));
 CREATE INDEX IF NOT EXISTS records_bucket ON records(bucket);
 CREATE TABLE IF NOT EXISTS agents_auth(id TEXT PRIMARY KEY, hash TEXT NOT NULL UNIQUE);
 CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT,at INTEGER NOT NULL,agent TEXT NOT NULL,kind TEXT NOT NULL,data TEXT NOT NULL CHECK(json_valid(data)));
 CREATE TRIGGER IF NOT EXISTS keep_events BEFORE UPDATE ON events BEGIN SELECT RAISE(ABORT,'append only'); END;
 CREATE TRIGGER IF NOT EXISTS no_delete_events BEFORE DELETE ON events BEGIN SELECT RAISE(ABORT,'append only'); END;`)
	if e != nil {
		db.Close()
		return nil, e
	}
	return db, nil
}
func (j *journal) message(who, to, kind, body, ref string) AgentMessage {
	m := AgentMessage{id("msg"), who, to, kind, body, ref, now()}
	j.put("messages", m.ID, m)
	j.event(who, "MESSAGE_"+kind, m)
	return m
}
func (j *journal) health(a AgentMirrorSnapshot, state string) {
	a.Health = state
	a.Revision++
	j.put("agents", a.AgentID, a)
	j.event(a.AgentID, "AGENT_"+state, Fields{"health": state})
	for _, c := range list[ResourceClaim](j, "claims", -1) {
		if c.Owner == a.AgentID {
			if state == "ACTIVE" && j.held(c, false) != nil {
				continue // A returning owner must respect leases granted during its absence.
			}
			c.State = state
			c.Changed = now()
			j.put("claims", c.ID, c)
			j.event(c.Owner, "CLAIM_"+state, c)
		}
	}
}
func (j *journal) sweep(stale time.Duration, reset bool) {
	changed := false
	for _, a := range list[AgentMirrorSnapshot](j, "agents", -1) {
		if a.Health == "ACTIVE" && (reset || now()-a.Heartbeat >= stale.Milliseconds()) {
			j.health(a, "STALE")
			changed = true
		}
	}
	for _, l := range list[ResourceReservation](j, "reservations", -1) {
		if now() >= l.Expires {
			j.drop("reservations", l.ID)
			j.event(l.Owner, "RESERVATION_EXPIRED", l)
			changed = true
		}
	}
	if changed {
		j.conflicts()
	}
}
func (j *journal) conflicts() {
	resources := []ResourceClaim{}
	for _, c := range list[ResourceClaim](j, "claims", -1) {
		if c.State == "ACTIVE" {
			resources = append(resources, c)
		}
	}
	sort.Slice(resources, func(i, k int) bool { return resources[i].ID < resources[k].ID })
	old := map[string]ConflictRecord{}
	for _, c := range list[ConflictRecord](j, "conflicts", -1) {
		old[c.ID] = c
	}
	for i, a := range resources {
		for _, b := range resources[i+1:] {
			if a.Owner == b.Owner || !overlap(a, b) {
				continue
			}
			severity := "HIGH"
			if strings.HasPrefix(a.Scope, "source:") && strings.HasPrefix(b.Scope, "source:") {
				severity = "MEDIUM"
			} else if member(a.Type, "github-repository repository") {
				severity = "LOW"
			}
			c := ConflictRecord{"collision-" + digest(a.ID + b.ID)[:24], a.Owner, b.Owner, a.Key, b.Key, severity, "POTENTIAL_COLLISION"}
			if _, ok := old[c.ID]; ok {
				delete(old, c.ID)
				continue
			}
			j.put("conflicts", c.ID, c)
			j.event("mesh", "CONFLICT_OPENED", c)
			for _, to := range []string{a.Owner, b.Owner} {
				j.message("mesh", to, "WARNING", severity+" overlap on "+a.Name, c.ID)
			}
		}
	}
	for _, c := range old {
		c.State = "RESOLVED"
		j.drop("conflicts", c.ID)
		j.event("mesh", "CONFLICT_RESOLVED", c)
	}
}

type problem struct {
	code int
	msg  string
}

func (p problem) Error() string { return p.msg }
func invalid(s string) error    { return problem{400, s} }
func collision(c ResourceClaim) error {
	return problem{409, fmt.Sprintf("EXCLUSIVE arbitration required: %s held by %s", c.Key, c.Owner)}
}
func (j *journal) held(c ResourceClaim, includeSoft bool) error {
	for _, r := range list[ResourceReservation](j, "reservations", -1) {
		if r.Owner != c.Owner && overlap(c, r.ResourceClaim) {
			return collision(r.ResourceClaim)
		}
	}
	if includeSoft {
		for _, s := range list[ResourceClaim](j, "claims", -1) {
			if s.Owner != c.Owner && s.State == "ACTIVE" && overlap(c, s) {
				return collision(s)
			}
		}
	}
	return nil
}
func (j *journal) claim(a AgentMirrorSnapshot, r Request) (any, error) {
	c, e := resource(a, r.Type, r.Name)
	if e != nil {
		return nil, invalid(e.Error())
	}
	if e = j.held(c, r.Op == "reserve"); e != nil {
		return nil, e
	}
	if r.Op == "reserve" {
		if r.TTL < 1 || r.TTL > 3600 || r.Text == "" {
			return nil, invalid("supply purpose and TTL between 1 and 3600 seconds")
		}
		l := ResourceReservation{c, r.Text, now() + int64(r.TTL)*1000, now(), now()}
		l.ID = "lease-" + strings.TrimPrefix(c.ID, "claim-")
		if old, ok := get[ResourceReservation](j, "reservations", l.ID); ok {
			l.Created = old.Created
		}
		j.put("reservations", l.ID, l)
		j.event(a.AgentID, "RESERVATION_GRANTED", l)
		return l, nil
	}
	if prev, ok := get[ResourceClaim](j, "claims", c.ID); ok && prev.State == "ACTIVE" {
		return prev, nil
	}
	j.put("claims", c.ID, c)
	j.event(a.AgentID, "RESOURCE_CLAIMED", c)
	j.conflicts()
	return c, nil
}
func (j *journal) release(who, key string) (any, error) {
	if c, ok := get[ResourceClaim](j, "claims", key); ok && c.Owner == who {
		j.drop("claims", key)
		j.event(who, "RESOURCE_RELEASED", c)
		j.conflicts()
		return c, nil
	}
	if l, ok := get[ResourceReservation](j, "reservations", key); ok && l.Owner == who {
		j.drop("reservations", key)
		j.event(who, "RESERVATION_RELEASED", l)
		return l, nil
	}
	return nil, problem{404, "owned claim or reservation not found"}
}

const operational = "mission operation result failure blocker evidence question changes status worktree cwd project repository branch head tree"

func (j *journal) update(a AgentMirrorSnapshot, f Fields) (any, error) {
	changed := Fields{}
	for k, v := range f {
		if !member(k, operational) {
			return nil, invalid("unknown operational field")
		}
		if a.State[k] != v {
			changed[k] = v
			a.State[k] = v
		}
	}
	if len(changed) > 0 {
		a.Revision++
		j.put("agents", a.AgentID, a)
		j.event(a.AgentID, "MIRROR_CHANGED", changed)
	}
	return map[string]any{"revision": a.Revision, "changed": changed}, nil
}
func (j *journal) read(op string, r Request) (any, error) {
	switch op {
	case "presence":
		out := map[string]int64{}
		for _, a := range list[AgentMirrorSnapshot](j, "agents", -1) {
			out[a.AgentID] = a.Heartbeat
		}
		return out, nil
	case "agents":
		return list[AgentMirrorSnapshot](j, op, -1), nil
	case "claims":
		return list[ResourceClaim](j, op, -1), nil
	case "reservations":
		return list[ResourceReservation](j, op, -1), nil
	case "conflicts":
		return list[ConflictRecord](j, op, -1), nil
	case "events", "watch":
		return j.deltas(r.After, false), nil
	case "messages":
		if r.Agent == "" {
			return list[AgentMessage](j, op, 100), nil
		}
		rows, e := j.tx.Query("SELECT doc FROM records WHERE bucket='messages' AND (json_extract(doc,'$.to')=? OR json_extract(doc,'$.from')=?) ORDER BY rowid DESC LIMIT 100", r.Agent, r.Agent)
		if e != nil {
			return nil, e
		}
		defer rows.Close()
		out := []AgentMessage{}
		for rows.Next() {
			var s string
			var m AgentMessage
			if e = rows.Scan(&s); e != nil {
				return nil, e
			}
			if e = json.Unmarshal([]byte(s), &m); e != nil {
				return nil, e
			}
			out = append(out, m)
		}
		return out, rows.Err()
	case "reviews":
		return list[PeerReviewRequest](j, op, 100), nil
	case "handoffs":
		return list[HandoffRecord](j, op, 100), nil
	case "challenges":
		return list[Challenge](j, op, 100), nil
	case "status", "mirror":
		out := map[string]any{"cursor": j.cursor(), "mode": "NOCLIP", "protocol": 1}
		for _, bucket := range []string{"agents", "claims", "reservations", "conflicts", "messages", "reviews", "handoffs", "challenges"} {
			v, e := j.read(bucket, r)
			if e != nil {
				return nil, e
			}
			out[bucket] = v
		}
		if op == "status" {
			out["events"] = j.deltas(0, true)
		}
		return out, nil
	}
	return nil, invalid("unknown query")
}
