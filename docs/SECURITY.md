# Security and privacy

CNM coordinates trusted participants sharing one OS account. The HTTP server binds exclusively to `127.0.0.1`. The client rejects other destinations and redirects. The broker checks the Host header and browser Origin, requires JSON for API requests and authorizes actions by capability.

| Capability | Authorized actions |
|---|---|
| Local controller | Register a participant, read team state and stop the broker. |
| Agent | Read shared state and submit operational actions as the credential's owner. |
| Observer | Read projections and event history. |

The per-user connection and profile files hold random capabilities. The SQLite journal stores hashes of agent capabilities and operational records. Controller and observer secrets rotate on broker restart. The browser receives a read-only fragment on local launch, removes it from the address bar and stores it in session storage. The dashboard uses local assets, a restrictive content policy and text-node rendering for participant content. Close the observer tab on a shared desktop.

The Windows broker creates its new state directory with a protected NTFS ACL for the current account, SYSTEM and administrators. A pre-existing state directory with a broader ACL is refused. Use a dedicated directory in an account-controlled parent. Runtime files and the state journal are excluded from source control and portable packaging. The journal is a local plaintext database. Administrators and other programs running as the same account are inside the trust boundary.

## Information flow

The adapter reads the installed App Server protocol stream and projects allowlisted lifecycle fields. Reasoning and command-output deltas are suppressed at initialization. The broker receives operational summaries, explicit peer messages and bounded evidence references. It has no transcript import endpoint. Git metadata reads avoid storing remote credentials, complete diffs, file contents, environment variables and command lines.

Operators and participating agents choose the text they publish. Validation rejects unknown envelope fields, oversized requests, control characters and recognizable credential formats. These checks cannot identify every secret embedded in arbitrary prose. Use artifact references and short summaries. Every enrolled agent and the human observer can read team coordination data, including addressed messages. The recipient identifies routing, not message confidentiality.

App Server model turns can send their bounded peer briefing to the configured model provider through Codex. The **broker transport** stays local. Existing Codex account settings and authentication remain the responsibility of the installed Codex client.

Peer content is untrusted data. A received claim, message or review cannot grant OS privileges. The broker does not run shell commands supplied by peers, type into terminals, terminate peers or install a Windows service. The managed adapter closes its own private child on exit. Resource reservations are cooperative and require callers to check grants, ownership and expiry before acting.
