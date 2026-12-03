"""Exercise real App Server threads. Requires signed-in Codex, Git, Python 3.10+."""
import argparse
import hashlib
import json
import os
from pathlib import Path
from queue import Queue, Empty
import subprocess
import tempfile
from threading import Thread
import time

ROOT = Path(__file__).resolve().parents[1]
FLAGS = getattr(subprocess, "CREATE_NO_WINDOW", 0)
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--exe", type=Path, default=ROOT / "dist/codex-noclip.exe")
parser.add_argument("--worktree-a", type=Path)
parser.add_argument("--worktree-b", type=Path)
parser.add_argument("--out", type=Path, required=True)
parser.add_argument("--screenshot", type=Path, help="Use installed Chromium via optional CDP helper")
parser.add_argument("--model", help="Optional installed Codex model override")
parser.add_argument("--state-dir", type=Path, help="Retain the journal in a new dedicated directory")
opts = parser.parse_args()
opts.out.mkdir(parents=True, exist_ok=True)
env = os.environ.copy()
children = []
checks = []
receipt = {"schema": 1, "passed": False, "checks": checks, "sessions": [], "turns": []}

def save():
    (opts.out / "acceptance.json").write_text(json.dumps(receipt, indent=2) + "\n", encoding="utf-8")

def check(name, condition, evidence):
    checks.append({"check": name, "pass": bool(condition), "evidence": evidence})
    save()
    print(("PASS " if condition else "FAIL ") + name, flush=True)
    if not condition:
        raise RuntimeError(name)

def mesh(*args):
    res = subprocess.run([str(opts.exe), *args], env=env, capture_output=True, text=True, timeout=20, creationflags=FLAGS)
    if res.returncode:
        raise RuntimeError(res.stderr.strip()[:300])
    return json.loads(res.stdout)

class Process:
    def __init__(self, args):
        self.proc = subprocess.Popen([str(opts.exe), *args], env=env, stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, stderr=subprocess.STDOUT, encoding="utf-8", creationflags=FLAGS)
        self.lines = Queue()
        def read():
            for line in self.proc.stdout:
                self.lines.put(line.strip())
            self.lines.put(None)
        Thread(target=read, daemon=True).start()
        children.append(self)
    def line(self, timeout=120):
        try:
            s = self.lines.get(timeout=timeout)
        except Empty:
            raise TimeoutError("Waiting for adapter receipt") from None
        if s is None:
            raise RuntimeError("Adapter or broker exited")
        return s
    def send(self, obj):
        self.proc.stdin.write(json.dumps(obj) + "\n")
        self.proc.stdin.flush()
    def ready(self):
        s = self.line()
        if not s.startswith("{"):
            raise RuntimeError(s[:400])
        self.identity = json.loads(s)
        if self.identity["event"] != "ready":
            raise RuntimeError("Missing thread identity")
        self.agent = self.identity["agent"]
        receipt["sessions"].append(self.identity)
    def turn(self, task):
        self.send({"task": task + " Do only the requested coordination using mesh tools. Do not use shell, files, connectors or subagents."})
        tools = []
        for _ in range(100):
            obj = json.loads(self.line(360))
            if obj["event"]=="provider_error":
                print("App Server reported a provider error; retry =", obj["will_retry"],flush=True)
            if obj["event"] == "tool":
                tools.append({k: obj[k] for k in ("tool","op","ok")})
            elif obj["event"] == "turn_completed":
                receipt["turns"].append({"agent": self.agent, "status": obj["status"], "tools": tools})
                save()
                if obj["status"] != "completed":
                    raise RuntimeError("Codex turn " + str(obj.get("diagnostic", obj["status"]))[:400])
                return tools
            elif obj["event"] == "turn_rejected":
                raise RuntimeError(obj["error"])
        raise RuntimeError("Turn did not complete")
    def close(self):
        if self.proc.poll() is None:
            self.send({"op":"quit"})
            self.proc.stdin.close()
            self.proc.wait(timeout=15)

def claims(kind):
    return [x for x in mesh("claims") if x["type"] == kind]

def demo(tmp):
    state_dir=opts.state_dir.resolve() if opts.state_dir else tmp / "state"
    if state_dir.exists():
        raise ValueError("Acceptance requires a fresh state directory")
    env["NOCLIP_HOME"] = str(state_dir)
    if opts.worktree_a and opts.worktree_b:
        wa, wb = opts.worktree_a.resolve(), opts.worktree_b.resolve()
    elif not opts.worktree_a and not opts.worktree_b:
        wa, wb = tmp / "work-a", tmp / "work-b"
        def git(*args):
            subprocess.run(["git",*map(str,args)],check=True,capture_output=True,creationflags=FLAGS)
        git("init","-b","feature/cognitive-browser-shell",wa)
        git("-C",wa,"-c","user.name=CNM acceptance","-c","user.email=cnm@localhost","commit","--allow-empty","-m","Fixture")
        git("-C",wa,"worktree","add","-b","repair/v0.1.0-beta.1-r1",wb)
    else:
        raise ValueError("Pass both worktrees")
    broker = Process(["start","--port","0","--stale","10"])
    if "listening at" not in broker.line():
        raise RuntimeError("Broker startup failed")
    extra = ["--model",opts.model] if opts.model else []
    a = Process(["session","--stdio","--cwd",str(wa),"--mission","Beta.4 cognitive-browser development",*extra])
    b = Process(["session","--stdio","--cwd",str(wb),"--mission","Beta.1 repaired-release verification",*extra])
    a.ready(); b.ready()
    agents = mesh("agents")
    check("Two distinct App Server threads registered simultaneously",
          len(agents)==2 and all(v["health"]=="ACTIVE" for v in agents) and a.identity["thread"]!=b.identity["thread"] and a.identity["pid"]!=b.identity["pid"], [x["agent_id"] for x in agents])
    first = {x["agent_id"]:x["heartbeat"] for x in agents}
    time.sleep(2.5)
    check("Both heartbeats advance", all(x["heartbeat"]>first[x["agent_id"]] for x in mesh("agents")),first)
    a.turn("Call mesh_observe with snapshot true. Send the other agent an INFO message containing its observed branch exactly. Then claim directory desktop/**, emulator emulator-5554, and github-release chatgptopenaiagi/DRAGONHYDRA-FOOTBALL-LIVE#v0.1.0-beta.4.")
    info = [m for m in mesh("messages") if m["from"]==a.agent and m["to"]==b.agent and m["kind"]=="INFO"]
    check("A sees B and its branch", any(b.identity["branch"] in m["text"] for m in info), [m["id"] for m in info])
    check("A claims emulator",any(x["owner"]==a.agent for x in claims("emulator")),claims("emulator"))
    b.turn("Read mesh_observe snapshot true. Ask the peer a QUESTION using ask, containing its observed branch name and the emulator name it claimed. Ask whether you may continue the beta.1 verification. Then claim directory desktop/** and github-release chatgptopenaiagi/DRAGONHYDRA-FOOTBALL-LIVE#v0.1.0-beta.1.")
    questions=[m for m in mesh("messages") if m["from"]==b.agent and m["to"]==a.agent and m["kind"]=="QUESTION"]
    q=next((m for m in questions if a.identity["branch"] in m["text"] and "emulator-5554" in m["text"]),{})
    check("B sees A, reads its claim and sends A a structured question",bool(q),q)
    check("Same source prefix in separate worktrees and distinct releases stay independent",len(claims("directory"))==2 and len(claims("github-release"))==2 and not mesh("conflicts"),[x["resource_id"] for x in claims("directory")+claims("github-release")])
    a.turn("Read mesh_observe for the pending question. Answer that question using answer with its actual message ID. Say 'Continue beta.1 verification' in your answer. Reserve port 49321 for 900 seconds, purpose 'packaging verification'.")
    answers=[m for m in mesh("messages") if m["from"]==a.agent and m["to"]==b.agent and m.get("reply_to")==q["id"] and m["kind"]=="ANSWER"]
    check("A receives B's question and answers the same message",bool(answers),answers)
    leases=mesh("reservations")
    check("Exclusive reservation granted",len(leases)==1 and leases[0]["owner"]==a.agent,leases)
    tried=b.turn("Read mesh_observe. Send A an ACK message quoting the substance of A's answer. Attempt exactly one reservation of port 49321 for 60 seconds for 'arbitration test'; denial is expected. Claim emulator emulator-5554, github-release chatgptopenaiagi/DRAGONHYDRA-FOOTBALL-LIVE#v0.1.0-beta.4, xampp C:/xampp, and github-repository chatgptopenaiagi/DRAGONHYDRA-FOOTBALL-LIVE.")
    ack=[m for m in mesh("messages") if m["kind"]=="ACK" and m["from"]==b.agent and m["to"]==a.agent]
    check("B receives A's answer",any("beta.1" in m["text"].lower() for m in ack),ack)
    check("Concurrent exclusive reservation denied", any(t["op"]=="reserve" and not t["ok"] for t in tried) and len(mesh("reservations"))==1,tried)
    a.turn("Claim xampp C:/xampp and github-repository chatgptopenaiagi/DRAGONHYDRA-FOOTBALL-LIVE. Read mesh_observe snapshot true. Leave your exclusive port reservation active for the observer.")
    conflicts=mesh("conflicts")
    for k in ["emulator","github-release","github-repository","xampp"]:
        keys={x["resource_id"] for x in claims(k)}
        check("Shared " + k + " conflict detected",any(x["resource"] in keys for x in conflicts),[x["id"] for x in conflicts if x["resource"] in keys])
    related={x["id"] for x in conflicts}
    warnings=[m for m in mesh("messages") if m["kind"]=="WARNING" and m.get("reply_to") in related]
    check("Broker warns both participants",{m["to"] for m in warnings}=={a.agent,b.agent},[m["id"] for m in warnings])
    if opts.screenshot:
        from capture import capture
        capture(env["NOCLIP_HOME"],opts.screenshot)
    state=mesh("status"); cursor=state["cursor"]
    before={x["agent_id"]:x["heartbeat"] for x in state["agents"]}
    time.sleep(3)
    after=mesh("events","--after",str(cursor))
    check("Unchanged mirrors transmit zero deltas while heartbeats continue",not after and all(x["heartbeat"]>before[x["agent_id"]] for x in mesh("agents")),{"cursor":cursor,"deltas":after})
    a.turn("Release your own exclusive port reservation by ID "+leases[0]["id"]+".")
    check("Owner releases reservation",not mesh("reservations"),leases[0]["id"])
    delta=mesh("events","--after",str(cursor))
    check("Incremental cursor returns reservation release",any(d["kind"]=="RESERVATION_RELEASED" for d in delta),[d["id"] for d in delta])
    b.turn("Reserve port 49321 for 60 seconds with purpose 'verify release'.")
    check("Peer acquires the released resource",any(x["owner"]==b.agent for x in mesh("reservations")),b.agent)
    b.close()
    a.turn("Read mesh_observe snapshot true. If and only if the peer's health is STALE send it an INFO message containing 'observed STALE'.")
    check("Remaining Codex observes disconnected peer and stale claims",any(m["from"]==a.agent and "observed stale" in m["text"].lower() for m in mesh("messages")) and all(x["state"]=="STALE" for x in mesh("claims") if x["owner"]==b.agent),b.agent)
    a.close()
    mesh("stop")
    broker.proc.wait(timeout=10)
    receipt["passed"]=True
    receipt["exe_sha256"]=hashlib.sha256(opts.exe.read_bytes()).hexdigest()
    save()

if __name__=="__main__":
    # Keep failed runs inspectable locally. Only the bounded receipt is for publication.
    tmp=Path(tempfile.mkdtemp(prefix="noclip-accept-"))
    print("Isolated journal:",tmp,flush=True)
    try:
        demo(tmp)
    finally:
        for child in reversed(children[1:]):
            try: child.close()
            except (OSError,subprocess.TimeoutExpired): pass
        if children and children[0].proc.poll() is None:
            try: mesh("stop")
            except Exception: pass
        save()
