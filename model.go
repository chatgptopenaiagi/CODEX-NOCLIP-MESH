package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const version = "0.1.0-beta.1"

type Fields map[string]string
type AgentMirrorSnapshot struct {
	AgentID   string `json:"agent_id"`
	SessionID string `json:"session_id"`
	ThreadID  string `json:"thread_id,omitempty"`
	PID       int    `json:"pid,omitempty"`
	Started   int64  `json:"started_at"`
	Heartbeat int64  `json:"heartbeat"`
	Health    string `json:"health"`
	Revision  int64  `json:"revision"`
	State     Fields `json:"state"`
}
type AgentMirrorDelta struct {
	ID    int64           `json:"id"`
	At    int64           `json:"at"`
	Agent string          `json:"agent"`
	Kind  string          `json:"kind"`
	Data  json.RawMessage `json:"data"`
}
type ResourceClaim struct {
	ID      string `json:"id"`
	Owner   string `json:"owner"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Scope   string `json:"scope"`
	Key     string `json:"resource_id"`
	State   string `json:"state"`
	Changed int64  `json:"last_change"`
}
type ResourceReservation struct {
	ResourceClaim
	Purpose   string `json:"purpose"`
	Expires   int64  `json:"expires"`
	Created   int64  `json:"created_at"`
	Heartbeat int64  `json:"heartbeat"`
}
type ConflictRecord struct {
	ID       string `json:"id"`
	A        string `json:"a"`
	B        string `json:"b"`
	Resource string `json:"resource"`
	Other    string `json:"other"`
	Severity string `json:"severity"`
	State    string `json:"state"`
}
type AgentMessage struct {
	ID    string `json:"id"`
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	Reply string `json:"reply_to,omitempty"`
	At    int64  `json:"at"`
}
type PeerReviewRequest struct {
	ID       string            `json:"id"`
	From     string            `json:"from"`
	To       string            `json:"to"`
	Artifact string            `json:"artifact"`
	Question string            `json:"question"`
	Context  string            `json:"context,omitempty"`
	Result   *PeerReviewResult `json:"result,omitempty"`
}
type PeerReviewResult struct {
	Conclusion  string `json:"conclusion"`
	Evidence    string `json:"evidence"`
	Limitations string `json:"limitations"`
	Action      string `json:"recommended_action"`
}
type HandoffRecord struct {
	ID       string `json:"id"`
	From     string `json:"from"`
	To       string `json:"to"`
	Artifact string `json:"artifact"`
	Next     string `json:"next_action"`
	ClaimID  string `json:"claim_id,omitempty"`
	Accepted bool   `json:"accepted"`
}
type Request struct {
	Op     string `json:"op"`
	Agent  string `json:"agent,omitempty"`
	Fields Fields `json:"fields,omitempty"`
	Type   string `json:"type,omitempty"`
	Name   string `json:"name,omitempty"`
	To     string `json:"to,omitempty"`
	Text   string `json:"text,omitempty"`
	Ref    string `json:"ref,omitempty"`
	TTL    int    `json:"ttl,omitempty"`
	After  int64  `json:"after,omitempty"`
}

func now() int64 { return time.Now().UnixMilli() }
func nonce() string {
	var b [24]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func digest(s string) string  { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func id(prefix string) string { return prefix + "-" + nonce()[:16] }
func pack(v any) json.RawMessage {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}
func member(s, list string) bool {
	return s != "" && strings.Contains(" "+list+" ", " "+s+" ") && !strings.Contains(s, " ")
}

var secret = regexp.MustCompile(`(?i)(?:-----BEGIN [A-Z ]*PRIVATE KEY|(?:sk-(?:proj-|svcacct-)?|gh[pousr]_|github_pat_|AKIA|xox[baprs]-)[A-Za-z0-9_-]{12,}|bearer\s+[a-z0-9._~-]{8,}|(?:password|api[_-]?key|access[_-]?token|client[_-]?secret)\s*[:=]\s*\S+|[a-z]+://[^/\s]*@|eyJ[\w-]{8,}\.eyJ[\w-]{8,}\.)`)

func validate(r Request) error {
	if len(r.Fields) > 24 {
		return errors.New("too many fields")
	}
	values := []string{r.Op, r.Agent, r.Name, r.Type, r.To, r.Text, r.Ref}
	for k, v := range r.Fields {
		values = append(values, k, v)
	}
	for _, s := range values {
		if len(s) > 2048 || strings.IndexFunc(s, unicode.IsControl) >= 0 || secret.MatchString(s) {
			return errors.New("coordination fields must be bounded, single-line, and credential-free")
		}
	}
	return nil
}
func physical(p string) string {
	p = filepath.Clean(p)
	if real, e := filepath.EvalSymlinks(p); e == nil {
		return filepath.Clean(real)
	}
	parent := filepath.Dir(p)
	if p == parent {
		return p
	}
	return filepath.Join(physical(parent), filepath.Base(p))
}
func pathkey(p string) string {
	p = filepath.ToSlash(physical(p))
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}
func workspace(p string) (Fields, error) {
	a, e := filepath.Abs(p)
	if e != nil {
		return nil, e
	}
	a = physical(a)
	st, e := os.Stat(a)
	if e != nil || !st.IsDir() {
		return nil, errors.New("workspace must be an existing directory")
	}
	git := func(args ...string) (string, bool) {
		c := exec.Command("git", append([]string{"--no-optional-locks", "-C", a}, args...)...)
		b, e := c.Output()
		return strings.TrimSpace(string(b)), e == nil
	}
	out := Fields{"cwd": a, "worktree": a, "project": filepath.Base(a), "tree": "unknown", "repository": "", "branch": "", "head": ""}
	if root, ok := git("rev-parse", "--show-toplevel"); ok {
		out["worktree"] = physical(root)
		out["project"] = filepath.Base(root)
		out["branch"], _ = git("symbolic-ref", "--short", "-q", "HEAD")
		out["head"], _ = git("rev-parse", "--verify", "HEAD")
		if out["branch"] == "" {
			out["branch"] = "(detached)"
		}
		if dirt, ok := git("status", "--porcelain=v1", "--untracked-files=normal"); ok {
			out["tree"] = "clean"
			if dirt != "" {
				out["tree"] = "dirty"
			}
		}
		common, _ := git("rev-parse", "--path-format=absolute", "--git-common-dir")
		out["repository"] = filepath.ToSlash(physical(common))
		if remote, ok := git("remote", "get-url", "origin"); ok {
			if repo := githubRepo(remote); repo != "" {
				out["repository"] = repo
			}
		}
	}
	return out, nil
}

var ghRepo = regexp.MustCompile(`(?i)^[a-z0-9_.-]+/[a-z0-9_.-]+$`)

func githubRepo(raw string) string {
	if u, e := url.Parse(raw); e == nil && strings.EqualFold(u.Hostname(), "github.com") {
		raw = strings.TrimPrefix(u.Path, "/")
	} else {
		raw = strings.TrimPrefix(raw, "git@github.com:")
	}
	raw = strings.TrimSuffix(raw, ".git")
	if ghRepo.MatchString(raw) {
		return strings.ToLower(raw)
	}
	return ""
}

const resourceTypes = "file directory worktree repository branch port process xampp apache mariadb sqlite emulator adb go-cache cargo-cache python-env github-repository github-release git-tag isf-registry archive deployment cache database"

func resource(a AgentMirrorSnapshot, t, n string) (ResourceClaim, error) {
	c := ResourceClaim{Owner: a.AgentID, Type: t, Name: strings.TrimSpace(n), State: "ACTIVE", Changed: now(), Scope: "machine"}
	n = c.Name
	if !member(t, resourceTypes) || n == "" {
		return c, errors.New("unknown resource type or missing name")
	}
	k := strings.ToLower(n)
	family := t
	switch t {
	case "file", "directory", "worktree":
		n = strings.TrimSuffix(filepath.ToSlash(n), "/**")
		p := filepath.FromSlash(n)
		if !filepath.IsAbs(p) {
			p = filepath.Join(a.State["cwd"], p)
		}
		root := pathkey(a.State["worktree"])
		k = pathkey(p)
		if k != root && !strings.HasPrefix(k, strings.TrimSuffix(root, "/")+"/") {
			return c, errors.New("source path outside worktree; use a shared path type")
		}
		if strings.ContainsAny(k, "*?") {
			return c, errors.New("use a concrete file or directory prefix")
		}
		if t == "file" && strings.HasSuffix(c.Name, "/**") {
			c.Type = "directory"
		}
		c.Scope = "source:" + root
		family = "path"
	case "archive", "deployment", "sqlite", "python-env", "go-cache", "cargo-cache", "xampp", "isf-registry":
		if !filepath.IsAbs(n) {
			return c, errors.New("shared path requires an absolute path")
		}
		k = pathkey(n)
		family = "path"
	case "github-repository":
		k = githubRepo(n)
		if k == "" {
			return c, errors.New("expected owner/repo")
		}
	case "github-release", "git-tag", "branch":
		repo, ref, ok := strings.Cut(n, "#")
		if !ok {
			repo = a.State["repository"]
			ref = n
		}
		if t == "github-release" && githubRepo(repo) == "" {
			return c, errors.New("specify owner/repo#tag")
		}
		if repo == "" || ref == "" {
			return c, errors.New("repository and ref required")
		}
		if gh := githubRepo(repo); gh != "" {
			repo = gh
		}
		c.Scope = "repo:" + repo
		k = ref
	case "port", "process":
		i, e := strconv.Atoi(n)
		if e != nil || i < 1 || (t == "port" && i > 65535) {
			return c, errors.New("invalid numeric resource")
		}
		k = strconv.Itoa(i)
	}
	c.Key = fmt.Sprintf("%s|%s|%s", c.Scope, family, k)
	c.ID = "claim-" + digest(a.AgentID + "\x00" + c.Key)[:24]
	return c, nil
}
func overlap(a, b ResourceClaim) bool {
	if a.Key == b.Key {
		return true
	}
	if !strings.Contains(a.Key, "|path|") || !strings.Contains(b.Key, "|path|") {
		return false
	}
	if a.Scope != b.Scope && a.Scope != "machine" && b.Scope != "machine" {
		return false
	}
	_, ap, _ := strings.Cut(a.Key, "|path|")
	_, bp, _ := strings.Cut(b.Key, "|path|")
	return ap == bp || (dirType(a.Type) && strings.HasPrefix(bp, strings.TrimSuffix(ap, "/")+"/")) || (dirType(b.Type) && strings.HasPrefix(ap, strings.TrimSuffix(bp, "/")+"/"))
}
func dirType(t string) bool {
	return member(t, "directory worktree deployment python-env go-cache cargo-cache xampp isf-registry")
}
