# Architecture

One foreground broker serializes local coordination decisions. Any number of consenting session adapters may join. The Windows binary embeds the dashboard and the pure-Go SQLite driver. DragonHydra and XAMPP are examples of resources in the demonstration. The executable has no runtime dependency on either.

## State and ownership

| Component | Responsibility |
|---|---|
| Session adapter | Starts an opted-in App Server thread, binds its returned thread ID and process ID, emits typed operational changes and receives mesh tool calls. |
| Git sensor | Uses `git --no-optional-locks` to read the physical worktree root, branch, HEAD and porcelain dirty/clean state. A recognized GitHub origin becomes an owner/repository identity. Otherwise the common Git directory identifies related worktrees. |
| Broker | Authenticates requests, validates fields, resolves ownership, computes conflicts and decides exclusive grants in transactions. |
| SQLite | Stores current typed projections in `records(bucket,id,doc)`, hashed per-agent capabilities in `agents_auth` and the ordered append-only history in `events`. |
| Dashboard | Takes an initial snapshot, applies event pages and polls a small presence map. Its browser capability allows read operations. |

Two sessions may use the same branch in different clones, or different branches in linked worktrees. The physical worktree scope controls source overlap. Machine and repository resource identities cross that boundary.

## Transaction and restart behavior

A state-directory lock excludes a second broker, even on another port. Requests use a single SQLite connection and one transaction per decision. A grant or handoff, its projection, related conflict updates and its journal entries commit together. Event IDs establish a total order. SQLite triggers reject updates and deletions on the event table. WAL mode supports inspection of committed state.

Heartbeats update the agent projection. The maintenance loop evaluates silence and lease expiry once per second, and requests also evaluate deadlines. A timeout or explicit disconnect marks an agent and its soft claims stale. The broker removes its active conflicts. A lease keeps its original deadline. A returning agent may resume soft claims when another agent has not acquired an overlapping reservation.

On restart the broker marks previously active agents stale before serving traffic. Historical messages, accepted handoffs, reviews, claims and journal cursors survive. The process that owns an agent credential can send a fresh heartbeat to reestablish liveness. A new App Server thread receives a new identity.

## Files and runtime

The default database is `state/noclip.sqlite3` beside the extracted program. A binary in a `dist` directory uses the enclosing project's `state` directory. Set `NOCLIP_HOME` to select a dedicated directory. The default listen address is `127.0.0.1:47831`. Use `start --port 0` to select an available port. CLI clients resolve it through the current user's connection file.

`model.go` defines the protocol data, Git sensor and resource identity. `journal.go` maintains projections and collision state. `coordination.go` handles peer exchange. `server.go` owns authorization and transport. `session.go` connects them to Codex, and `main.go` exposes the CLI.
