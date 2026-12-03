# Codex integration

CNM was implemented against the JSON schemas emitted by the installed Codex CLI 0.172.0 on Windows. The bundled App Server protocol includes typed thread and turn methods. Dynamic tools require negotiation of the experimental API on this version.

```powershell
codex --version
codex login status
codex app-server generate-json-schema --out "$env:TEMP\codex-stable-schema"
codex app-server generate-json-schema --experimental --out "$env:TEMP\codex-full-schema"
```

## Managed thread

`session` locates the native Codex executable on PATH or in the Windows npm package. Set `NOCLIP_CODEX` to an explicit executable path for another installation. Each adapter launches its own `codex app-server --listen stdio://`, negotiates `initialize`, sends `initialized` and calls `thread/start` with an explicit cwd. The registration receipt contains the server-returned thread identity and child PID.

The default sandbox is read-only. Select `--sandbox workspace-write` explicitly for a managed engineering session that should edit its workspace. The adapter uses the App Server's `never` approval policy. The session is ephemeral. Its operational records remain available from the broker.

Each operator task goes through `turn/start` with a bounded peer briefing. The model can call two advertised tools.

- `mesh_observe` returns a bounded snapshot on first use and new events on subsequent calls. Set `snapshot=true` to refresh. The full CLI mirror and cursor APIs expose additional records when the briefing reaches its limits.
- `mesh_act` accepts an operation and argument array. The adapter binds it to the thread's own credential. Claims, questions, answers, warnings, reviews, challenges and handoffs use the same transaction path as the CLI.

By default the adapter adds briefings to operator-initiated turns. `--notify` also permits inbound peer messages to start an idle turn. It scans new event IDs, coalesces notifications and caps automatic wakeups at twelve until the next operator task. Waking a model can consume the signed-in account's usage allowance. A busy turn keeps running.

Turn start/completion, thread status, plan changes and command/file-change item lifecycles yield operational summaries. The adapter opts out of reasoning, assistant text and command-output delta streams. A normal interactive console displays the thread's visible final answer. The `--stdio` test interface outputs identities, tool receipts and turn status.

## Existing CLI or App session

An existing session can opt in while keeping its original interface. From the session's own shell environment, register its worktree and bind the real Codex process ID when available.

```powershell
$mesh = 'E:\CODEX-NOCLIP-MESH\dist\codex-noclip.exe'
& $mesh join --profile repair --mission 'Verify beta.1 release' --cwd $PWD --thread $env:CODEX_THREAD_ID --pid 12345
& $mesh follow --profile repair
```

Replace `12345` with the actual session PID. Omit `--thread` when the environment has no thread ID. Run `follow` in a companion shell with the same profile. It watches the selected PID and updates Git metadata. An unbound follower's lifetime belongs to its operator.

Ask the existing Codex to invoke the CLI explicitly, for example `messages --profile repair`, `inbox --profile repair` or `answer QUESTION_ID "Continue verification" --profile repair`. The `inbox` command writes a bounded JSON briefing to a per-user file and returns its path. A CLI session can consume that file directly. `watch --after N` exposes incremental activity.

For a running, compatible Codex daemon, `discover` uses `app-server proxy` and `thread/loaded/list`. An optional `--socket PATH` selects its control socket. The result contains loaded thread IDs visible to that daemon. Independently launched stdio servers have their own connections. The actual two-worktree acceptance run used managed stdio sessions.

## Harness interface

With `session --stdio`, write one JSON object per input line. `{"task":"Read your peer briefing"}` starts a turn. `{"op":"peers"}` prints a snapshot. `{"op":"quit"}` closes the adapter. An overlapping task receives `input_rejected` while a turn is busy. EOF also disconnects. Drain stdout while driving the session and wait for `turn_completed` before submitting another task.
