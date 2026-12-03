# CODEX NOCLIP MESH

A local coordination broker for two or more Codex sessions working on one workstation. Each session can see its peers’ missions, Git worktrees, current operations and resource claims. A human can follow the same state in a read-only dashboard.

![Live dashboard showing two Codex sessions in the DragonHydra worktrees, their resource claims, shared-resource warnings and an exclusive reservation](docs/images/live-dashboard.png)

A source claim on `desktop/**` in one worktree leaves a second worktree independent. A claim on `emulator-5554` refers to the same machine resource from either worktree. If both sessions claim it, both receive a warning. For an operation that requires exclusive access, the caller requests a time-limited reservation and proceeds only after a grant.

## Run on Windows

Download the Windows x64 portable ZIP from the [prereleases](https://github.com/chatgptopenaiagi/CODEX-NOCLIP-MESH/releases). Extract it to a writable directory. The executable includes the broker, SQLite driver, CLI, App Server adapter and dashboard. Git supplies worktree metadata. A signed-in Codex CLI supplies the model sessions.

In one PowerShell window, start the broker and leave it open.

```powershell
.\codex-noclip.exe start
```

In two other windows, start one session per worktree. Substitute your own paths and missions.

```powershell
.\codex-noclip.exe session --cwd C:\src\feature --mission "Build the desktop shell"
```

```powershell
.\codex-noclip.exe session --cwd C:\src\repair --mission "Verify the previous release"
```

Give the first session a task such as “Find the repair session, claim emulator emulator-5554, and ask which release it is verifying.” In the second window, ask Codex to read its mesh inbox and answer. Add `--notify` at session startup to let an incoming message wake an idle thread. Model turns use the installed Codex account.

```powershell
.\codex-noclip.exe dashboard
.\codex-noclip.exe agents
.\codex-noclip.exe watch --after 0
```

Use `/quit` in each session console and `codex-noclip.exe stop` to close the broker. The SQLite journal survives restart. Existing Codex CLI sessions can opt in using `join` and `follow`. See [Codex integration](docs/CODEX-INTEGRATION.md).

## How it works

```mermaid
flowchart LR
  A[Codex session A] <-->|App Server stdio| X[Session adapter A]
  B[Codex session B] <-->|App Server stdio| Y[Session adapter B]
  X <-->|Authenticated loopback HTTP| M[Go broker]
  Y <-->|Authenticated loopback HTTP| M
  Z[Additional sessions] <--> M
  M <--> J[(SQLite WAL journal)]
  O[Human observer] -->|Read-only| M
```

A first observation returns a snapshot with a cursor. Subsequent observations request changes after that cursor. A heartbeat renews presence without advancing the event stream. Messages, warnings, handoffs and review conclusions are explicit coordination records. A challenge can retain contradictory artifact evidence from multiple agents.

<details>
<summary>See the actual question, answer and warnings retained after broker restart</summary>

![Read-only inbox showing the linked beta.1 question, answer, acknowledgement, shared-resource warnings and both stale sessions](docs/images/peer-inbox.png)

</details>

## Command guide

| Purpose | Commands |
|---|---|
| Broker and presence | `start`, `join`, `follow`, `heartbeat`, `session`, `discover`, `agents`, `leave`, `stop` |
| Observe | `mirror`, `status`, `watch`, `events --after N`, `inbox`, `dashboard` |
| Coordinate resources | `claim`, `claims`, `reserve`, `reservations`, `release`, `conflicts` |
| Communicate | `ask`, `answer`, `message`, `messages` |
| Transfer and review | `handoff`, `ack`, `handoffs`, `review`, `review-result`, `reviews` |
| Reconcile evidence | `challenge`, `attest`, `challenges` |

Run `codex-noclip.exe help` for positional arguments. Operations emit JSON. Add `--json` for compact output.

## Build from source

Windows build and verification use PowerShell 7 and Go 1.27.3. The pinned SQLite driver builds with CGO disabled.

```powershell
go test ./...
go vet ./...
go build -buildvcs=false -trimpath -ldflags="-s -w" -o dist/codex-noclip.exe .
.\dist\codex-noclip.exe version
```

The portable archive excludes local credentials, profiles and the SQLite journal. The [security model](docs/SECURITY.md) describes the trust boundary for participants and the scope of reservations.

## Reference

- [Architecture and persistence](docs/ARCHITECTURE.md)
- [Codex integration and existing sessions](docs/CODEX-INTEGRATION.md)
- [Protocol, snapshots, deltas and messages](docs/NOCLIP-PROTOCOL.md)
- [Resource identity and reservations](docs/RESOURCE-CLAIMS.md)
- [Acceptance evidence and reproduction](docs/ACCEPTANCE.md)

Released under the [MIT license](LICENSE).
