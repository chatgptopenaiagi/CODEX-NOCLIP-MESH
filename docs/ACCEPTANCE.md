# Acceptance on Windows

On December 3, 2026, two genuine Codex App Server threads completed **20 of 20 checks** across eight model turns. The test used the Windows x64 executable, Codex CLI 0.172.0, model `gpt-6.2-sol` and Go 1.27.3. The [machine-readable receipt](evidence/two-codex-sessions.json) identifies both threads, their process IDs, individual tool calls, message references and the tested executable's SHA-256.

| Thread | Actual DragonHydra worktree | Git branch |
|---|---|---|
| A · beta.4 cognitive-browser development | `E:\DRAGONHYDRA-FOOTBALL-LIVE` | `feature/cognitive-browser-shell` |
| B · beta.1 repaired-release verification | `E:\DRAGONHYDRA-FOOTBALL-LIVE\.work\beta1-repair-source` | `repair/v0.1.0-beta.1-r1` |

These were fresh, read-only threads in the existing mission worktrees. The harness submitted tasks through `turn/start`. Each model used its own `mesh_observe` and `mesh_act` calls. Claims, reservations and warnings were real broker transactions. No release was published to DragonHydra and no emulator, deployment or source files were changed for the demonstration.

## Observed outcomes

| Check | Evidence |
|---|---|
| Both registered and saw one another | Two distinct live PIDs and thread IDs. A sent B's observed branch to B. B named A's observed branch and claimed emulator in its question. Both heartbeats advanced. |
| Structured question and answer | B sent `msg-49d807723149a992`. A answered with `msg-6ce4dec1b88cd1c9` referencing that question. B sent an ACK quoting the answer. |
| Independent worktrees | Both agents claimed `desktop/**`. The broker reported zero source conflicts. Separate beta.1 and beta.4 GitHub release claims also coexisted. |
| Shared resources | The emulator, the same beta.4 release, XAMPP and the GitHub repository produced four conflict records. Both agents received targeted warnings. |
| Exclusive arbitration | A reserved port 49321. B's attempted reservation was refused. A released the lease, then B acquired the same port. |
| Cognitive gliding | During a three-second quiet interval, both heartbeat timestamps advanced. The journal returned an empty delta page from the prior cursor. A subsequent release appeared on the next page. |
| Disconnect | B exited. A read B's `STALE` status and sent an observation about it. B's soft claims were stale. |
| Restart | The reopened journal contained 2 stale agents, 11 stale claims and 13 messages. Its [restart receipt](evidence/broker-restart.json) records the cursor and observation time. |

The [live observer screenshot](images/live-dashboard.png) captures both active threads, 11 claims, four conflicts and one lease. The [inbox screenshot](images/peer-inbox.png) shows the same journal after restart.

## Reproduce

```powershell
go test -count=1 ./...
go vet ./...
go build -buildvcs=false -trimpath -ldflags="-s -w" -o dist/codex-noclip.exe .
python scripts/acceptance.py --out .local/acceptance
```

The harness requires Git, Python and signed-in Codex with working model access. Its default fixture creates two real linked worktrees under a new temporary directory. To repeat the recorded demonstration, supply `--worktree-a PATH --worktree-b PATH`. Optional `--state-dir PATH` retains the broker database in a newly created, dedicated directory. `--model NAME` selects an installed model. `--screenshot PATH` uses the optional Python `websocket-client` module and Chromium. Set `NOCLIP_CHROME` to a working headless Chromium executable when needed.

The harness checks broker output after the model acts and exits unsuccessfully if a condition fails or a model turn times out. During development one attempt stopped at screenshot capture and another timed out before its first tool call. The published receipt covers the subsequent complete run.

Go regression tests additionally exercise simultaneous reservation contenders, owner-only release, path-prefix boundaries, stale-agent return during a lease, expiry, duplicate updates, append-only history, authorization, handoff transfer, review assignment and contradictory digest attestations.

The [portable-package smoke test](evidence/portable-smoke.json) exercises the extracted executable in a fresh directory. An agent goes silent, its soft claim becomes stale, and its lease remains valid until the declared deadline. A second agent then acquires the resource. Restart marks the previously active agent stale. Run `scripts/portable-smoke.ps1 -Archive PATH_TO_ZIP` to repeat the check.
