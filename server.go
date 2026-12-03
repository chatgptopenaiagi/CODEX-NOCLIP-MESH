package main

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

//go:embed dashboard.html
var dashboard []byte

type Config struct {
	URL    string `json:"url"`
	Admin  string `json:"admin"`
	Reader string `json:"reader"`
}
type Profile struct {
	Agent string `json:"agent"`
	Token string `json:"token"`
}
type broker struct {
	db    *sql.DB
	cfg   Config
	stale time.Duration
	stop  context.CancelFunc
}

const queries = "agents status mirror claims reservations messages conflicts reviews handoffs challenges events watch presence"

func same(a, b string) bool { return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }
func (b *broker) transact(fn func(*journal) (any, error)) (any, error) {
	tx, e := b.db.Begin()
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	j := &journal{tx: tx}
	v, e := fn(j)
	if j.err != nil {
		return nil, j.err
	}
	if e != nil {
		return nil, e
	}
	return v, tx.Commit()
}
func (b *broker) run(token string, r Request) (any, error) {
	if e := validate(r); e != nil {
		return nil, invalid(e.Error())
	}
	return b.transact(func(j *journal) (any, error) {
		admin, reader := same(b.cfg.Admin, token), same(b.cfg.Reader, token)
		var actor string
		if !admin && !reader {
			e := j.tx.QueryRow("SELECT id FROM agents_auth WHERE hash=?", digest(token)).Scan(&actor)
			if errors.Is(e, sql.ErrNoRows) {
				return nil, problem{401, "local authorization required"}
			}
			if e != nil {
				return nil, e
			}
		}
		j.sweep(b.stale, false)
		if member(r.Op, queries) {
			return j.read(r.Op, r)
		}
		if r.Op == "join" && admin {
			for k := range r.Fields {
				if !member(k, operational+" session_id thread_id pid") {
					return nil, invalid("unknown registration field")
				}
			}
			if r.Fields["mission"] == "" || !filepath.IsAbs(r.Fields["cwd"]) || !filepath.IsAbs(r.Fields["worktree"]) {
				return nil, invalid("mission, absolute cwd and worktree required")
			}
			p := Profile{id("CNM"), nonce()}
			s := r.Fields["session_id"]
			if s == "" {
				s = id("session")
			}
			pid := 0
			fmt.Sscan(r.Fields["pid"], &pid)
			a := AgentMirrorSnapshot{p.Agent, s, r.Fields["thread_id"], pid, now(), now(), "ACTIVE", 1, r.Fields}
			delete(a.State, "session_id")
			delete(a.State, "thread_id")
			delete(a.State, "pid")
			j.exec("INSERT INTO agents_auth VALUES(?,?)", p.Agent, digest(p.Token))
			j.put("agents", a.AgentID, a)
			j.event(a.AgentID, "AGENT_JOINED", a)
			return p, nil
		}
		if r.Op == "stop" && admin {
			return Fields{"status": "stopping"}, nil
		}
		if actor == "" {
			return nil, problem{403, "agent credential required for this operation"}
		}
		a, ok := get[AgentMirrorSnapshot](j, "agents", actor)
		if !ok {
			return nil, problem{401, "unknown identity"}
		}
		if r.Op == "heartbeat" {
			a.Heartbeat = now()
			if a.Health != "ACTIVE" {
				j.health(a, "ACTIVE")
				j.conflicts()
			} else {
				j.put("agents", actor, a)
			}
			return Fields{"health": "ACTIVE"}, nil
		}
		if r.Op == "leave" {
			if a.Health != "STALE" {
				j.health(a, "STALE")
				j.conflicts()
			}
			return Fields{"health": "STALE"}, nil
		}
		if a.Health != "ACTIVE" {
			return nil, problem{409, "stale agent: send heartbeat to resume"}
		}
		switch r.Op {
		case "update":
			return j.update(a, r.Fields)
		case "claim", "reserve":
			return j.claim(a, r)
		case "release":
			return j.release(actor, r.Ref)
		}
		return j.communicate(a, r)
	})
}
func (b *broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	if "http://"+r.Host != b.cfg.URL || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != b.cfg.URL) {
		http.Error(w, "invalid local origin", 403)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.Write(dashboard)
		return
	}
	if r.Method != "POST" || r.URL.Path != "/v1" || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "expected POST /v1 application/json", 400)
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	dec.DisallowUnknownFields()
	var q Request
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid request", 400)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		http.Error(w, "authorization required", 401)
		return
	}
	v, e := b.run(token, q)
	if e != nil {
		var p problem
		if errors.As(e, &p) {
			http.Error(w, p.msg, p.code)
		} else {
			fmt.Fprintln(os.Stderr, "mesh storage error")
			http.Error(w, "journal operation failed", 500)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
	if q.Op == "stop" {
		b.stop()
	}
}
func stateDir() string {
	if s := os.Getenv("NOCLIP_HOME"); s != "" {
		a, _ := filepath.Abs(s)
		return a
	}
	exe, _ := os.Executable()
	p := filepath.Dir(exe)
	if strings.EqualFold(filepath.Base(p), "dist") {
		p = filepath.Dir(p)
	}
	return filepath.Join(p, "state")
}
func privateDir() string {
	p, e := os.UserConfigDir()
	if e != nil {
		panic(e)
	}
	return filepath.Join(p, "CodexNoclip", digest(pathkey(stateDir()))[:20])
}
func writeLocal(path string, v any) error {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".new-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(pack(v))
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}
func loadJSON(path string, v any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func serve(port, stale int) error {
	if stale < 3 || stale > 86400 || port < 0 || port > 65535 {
		return invalid("invalid port or heartbeat timeout")
	}
	if e := secureStateDir(stateDir()); e != nil {
		return e
	}
	unlock, e := lockState(filepath.Join(stateDir(), "broker.lock"))
	if e != nil {
		return fmt.Errorf("state directory is already in use or unavailable: %w", e)
	}
	defer unlock()
	ln, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if e != nil {
		return e
	}
	defer ln.Close()
	db, e := openDB(filepath.Join(stateDir(), "noclip.sqlite3"))
	if e != nil {
		return e
	}
	defer db.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	b := &broker{db, Config{"http://" + ln.Addr().String(), nonce(), nonce()}, time.Duration(stale) * time.Second, cancel}
	if _, e = b.transact(func(j *journal) (any, error) { j.sweep(b.stale, true); return nil, nil }); e != nil {
		return e
	}
	cfgpath := filepath.Join(privateDir(), "connection.json")
	if e = writeLocal(cfgpath, b.cfg); e != nil {
		return e
	}
	defer os.Remove(cfgpath)
	srv := http.Server{Handler: b, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				c, stop := context.WithTimeout(context.Background(), 4*time.Second)
				defer stop()
				srv.Shutdown(c)
				return
			case <-t.C:
				_, err := b.transact(func(j *journal) (any, error) { j.sweep(b.stale, false); return nil, nil })
				if err != nil {
					fmt.Fprintln(os.Stderr, "journal maintenance failed")
				}
			}
		}
	}()
	fmt.Printf("CODEX NOCLIP MESH %s listening at %s\n", version, b.cfg.URL)
	e = srv.Serve(ln)
	cancel()
	<-done
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}

var localHTTP = &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func call(c Config, token string, q Request, v any) error {
	host, port, e := net.SplitHostPort(strings.TrimPrefix(c.URL, "http://"))
	if host != "127.0.0.1" || e != nil || port == "" || !strings.HasPrefix(c.URL, "http://") {
		return errors.New("invalid loopback broker address")
	}
	r, e := http.NewRequest("POST", c.URL+"/v1", bytes.NewReader(pack(q)))
	if e != nil {
		return e
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	res, e := localHTTP.Do(r)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("%d %s", res.StatusCode, strings.TrimSpace(string(b)))
	}
	if v == nil {
		_, e = io.Copy(io.Discard, res.Body)
		return e
	}
	return json.NewDecoder(res.Body).Decode(v)
}
