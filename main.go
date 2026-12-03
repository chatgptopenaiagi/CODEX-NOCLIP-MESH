package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const usage = `CODEX NOCLIP MESH   /   local coordination

  start [--port 47831] [--stale 30]       Run the loopback broker in the foreground
  session --mission TEXT [--cwd PATH]    Start a genuine Codex App Server thread
          [--model MODEL] [--sandbox read-only|workspace-write] [--notify] [--stdio]
  discover [--socket PATH]               List loaded threads on a running Codex daemon
  inbox                                 Write a private peer-briefing file for this profile
  join --mission TEXT [--cwd PATH] [--follow] [--pid PID] [--thread ID]
  follow | heartbeat | leave             Maintain or close a CLI identity
  agents | status | mirror | conflicts | claims | reservations | messages
  events [--after ID] | watch [--after ID]
  claim TYPE NAME | reserve TYPE NAME SECONDS PURPOSE | release ID
  update FIELD VALUE | ask AGENT QUESTION | answer QUESTION_ID TEXT
  message AGENT TYPE TEXT | handoff AGENT ARTIFACT NEXT [CLAIM_ID] | ack HANDOFF_ID
  review AGENT ARTIFACT QUESTION [CONTEXT] | review-result ID CONCLUSION EVIDENCE LIMITATIONS ACTION
  challenge CLAIM_MESSAGE_ID EXPECTED_SHA256 QUESTION | attest CHALLENGE_ID SHA256 EVIDENCE
  handoffs | reviews | challenges | dashboard | stop | version

Output is JSON for operations. --json uses compact JSON. Use --profile NAME for
multiple manual agents in one directory. NOCLIP_HOME selects the broker state.
Session console: enter a task, /peers for a briefing, /quit to disconnect.`

type options map[string]string

func parse(args []string) ([]string, options, error) {
	o := options{}
	p := []string{}
	for i := 0; i < len(args); i++ {
		s := args[i]
		if !strings.HasPrefix(s, "--") {
			p = append(p, s)
			continue
		}
		k := strings.TrimPrefix(s, "--")
		if member(k, "json follow notify stdio") {
			o[k] = "true"
			continue
		}
		if !member(k, "port stale mission cwd pid thread profile after model sandbox socket") {
			return nil, o, fmt.Errorf("unknown option %s", s)
		}
		i++
		if i == len(args) {
			return nil, o, fmt.Errorf("missing value for %s", s)
		}
		o[k] = args[i]
	}
	return p, o, nil
}
func number(s string, d int) (int, error) {
	if s == "" {
		return d, nil
	}
	return strconv.Atoi(s)
}
func request(p []string) (Request, error) {
	r := Request{Op: p[0]}
	args := p[1:]
	n := len(args)
	switch r.Op {
	case "claim", "ask", "answer", "update":
		if n != 2 {
			break
		}
		switch r.Op {
		case "claim":
			r.Type, r.Name = args[0], args[1]
		case "ask":
			r.To, r.Text = args[0], args[1]
		case "answer":
			r.Ref, r.Text = args[0], args[1]
		case "update":
			r.Fields = Fields{args[0]: args[1]}
		}
		return r, nil
	case "reserve":
		if n == 4 {
			ttl, e := strconv.Atoi(args[2])
			if e != nil {
				return r, e
			}
			r.Type, r.Name, r.TTL, r.Text = args[0], args[1], ttl, args[3]
			return r, nil
		}
	case "release", "ack":
		if n == 1 {
			r.Ref = args[0]
			return r, nil
		}
	case "message":
		if n == 3 {
			r.To, r.Type, r.Text = args[0], args[1], args[2]
			return r, nil
		}
	case "challenge", "attest":
		if n == 3 {
			r.Ref, r.Name, r.Text = args[0], args[1], args[2]
			return r, nil
		}
	case "handoff", "review":
		if n == 3 || n == 4 {
			r.To, r.Name, r.Text = args[0], args[1], args[2]
			if n == 4 {
				if r.Op == "handoff" {
					r.Ref = args[3]
				} else {
					r.Fields = Fields{"context": args[3]}
				}
			}
			return r, nil
		}
	case "review-result":
		if n == 5 {
			r.Ref, r.Text = args[0], args[1]
			r.Fields = Fields{"evidence": args[2], "limitations": args[3], "action": args[4]}
			return r, nil
		}
	default:
		if n == 0 && member(r.Op, queries+" heartbeat leave stop") {
			return r, nil
		}
	}
	return r, errors.New("unknown command or wrong number of arguments; see help")
}
func profilePath(o options) string {
	name := o["profile"]
	if name == "" {
		cwd, _ := os.Getwd()
		name = pathkey(cwd) + "|" + os.Getenv("CODEX_THREAD_ID")
	}
	return filepath.Join(privateDir(), "profiles", digest(name)[:24]+".json")
}
func join(c Config, f Fields) (Profile, error) {
	var p Profile
	e := call(c, c.Admin, Request{Op: "join", Fields: f}, &p)
	return p, e
}
func printJSON(v any, compact bool) {
	e := json.NewEncoder(os.Stdout)
	if !compact {
		e.SetIndent("", "  ")
	}
	e.Encode(v)
}
func maintain(ctx context.Context, c Config, p Profile, cwd string, pid int) error {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var previous Fields
	var next time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if pid > 0 && !alive(pid) {
				return nil
			}
			if e := call(c, p.Token, Request{Op: "heartbeat"}, nil); e != nil {
				return e
			}
			if time.Now().After(next) {
				f, e := workspace(cwd)
				if e != nil {
					return e
				}
				d := Fields{}
				for k, v := range f {
					if previous == nil || previous[k] != v {
						d[k] = v
					}
				}
				if len(d) > 0 {
					if e = call(c, p.Token, Request{Op: "update", Fields: d}, nil); e != nil {
						return e
					}
				}
				previous = f
				next = time.Now().Add(10 * time.Second)
			}
		}
	}
}
func cli() error {
	if len(os.Args) < 2 || member(os.Args[1], "help -h --help") {
		fmt.Println(usage)
		return nil
	}
	p, o, e := parse(os.Args[1:])
	if e != nil {
		return e
	}
	if len(p) == 0 {
		return errors.New("command required")
	}
	op := p[0]
	if op == "version" {
		fmt.Println(version)
		return nil
	}
	if op == "start" {
		port, e := number(o["port"], 47831)
		if e != nil {
			return e
		}
		st, e := number(o["stale"], 30)
		if e != nil {
			return e
		}
		return serve(port, st)
	}
	if op == "discover" {
		return discover(o)
	}
	var c Config
	if e = loadJSON(filepath.Join(privateDir(), "connection.json"), &c); e != nil {
		return errors.New("no local broker connection; run start with the same NOCLIP_HOME")
	}
	if op == "dashboard" {
		u := c.URL + "/#" + c.Reader
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "windows":
			cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", u)
		case "darwin":
			cmd = exec.Command("open", u)
		default:
			cmd = exec.Command("xdg-open", u)
		}
		return cmd.Run()
	}
	if op == "session" {
		return session(c, o)
	}
	ctx, end := signal.NotifyContext(context.Background(), os.Interrupt)
	defer end()
	cwd := o["cwd"]
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	var profile Profile
	profErr := loadJSON(profilePath(o), &profile)
	if op == "inbox" {
		if profErr != nil {
			return errors.New("join a profile first")
		}
		brief := briefReader{}
		v, e := brief.read(c, profile, true)
		if e != nil {
			return e
		}
		path := filepath.Join(privateDir(), "inbox", profile.Agent+".json")
		if e = writeLocal(path, v); e != nil {
			return e
		}
		printJSON(Fields{"path": path}, true)
		return nil
	}
	pid, e := number(o["pid"], 0)
	if e != nil || pid < 0 {
		return errors.New("invalid PID")
	}
	if op == "join" {
		if profErr == nil {
			var old []AgentMirrorSnapshot
			if call(c, profile.Token, Request{Op: "agents"}, &old) == nil {
				for _, a := range old {
					if a.AgentID == profile.Agent && a.Health == "ACTIVE" {
						return errors.New("profile already active; use follow or select another --profile")
					}
				}
			}
		}
		f, e := workspace(cwd)
		if e != nil {
			return e
		}
		f["mission"] = o["mission"]
		f["thread_id"] = o["thread"]
		if f["thread_id"] == "" {
			f["thread_id"] = os.Getenv("CODEX_THREAD_ID")
		}
		f["pid"] = strconv.Itoa(pid)
		profile, e = join(c, f)
		if e != nil {
			return e
		}
		if e = writeLocal(profilePath(o), profile); e != nil {
			call(c, profile.Token, Request{Op: "leave"}, nil)
			return e
		}
		printJSON(Fields{"agent_id": profile.Agent}, true)
		if o["follow"] == "" {
			return nil
		}
		op = "follow"
		profErr = nil
	}
	if op == "follow" {
		if profErr != nil {
			return errors.New("join a profile first")
		}
		var agents []AgentMirrorSnapshot
		if e = call(c, profile.Token, Request{Op: "agents"}, &agents); e != nil {
			return e
		}
		for _, a := range agents {
			if a.AgentID == profile.Agent {
				cwd = a.State["cwd"]
				pid = a.PID
			}
		}
		defer call(c, profile.Token, Request{Op: "leave"}, nil)
		return maintain(ctx, c, profile, cwd, pid)
	}
	r, e := request(p)
	if e != nil {
		return e
	}
	if o["after"] != "" {
		r.After, e = strconv.ParseInt(o["after"], 10, 64)
		if e != nil || r.After < 0 {
			return errors.New("invalid cursor")
		}
	}
	token := profile.Token
	if member(op, queries) {
		token = c.Reader
	}
	if op == "stop" {
		token = c.Admin
	}
	if token == "" {
		return errors.New("join a profile first")
	}
	if op == "messages" {
		r.Agent = profile.Agent
	}
	if op == "watch" {
		for {
			var ds []AgentMirrorDelta
			if e = call(c, token, r, &ds); e != nil {
				return e
			}
			for _, d := range ds {
				printJSON(d, true)
				r.After = d.ID
			}
			if len(ds) == 100 {
				continue
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
			}
		}
	}
	var v json.RawMessage
	if e = call(c, token, r, &v); e != nil {
		return e
	}
	printJSON(v, o["json"] != "")
	return nil
}
func main() {
	if e := cli(); e != nil {
		fmt.Fprintln(os.Stderr, "noclip:", e)
		os.Exit(1)
	}
}
