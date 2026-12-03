# Resource claims and reservations

Choose an identity both participants can reproduce. Resource keys combine scope, type family and canonical name. Ownership belongs to a mesh agent. Claims are declarations of intended work. CNM does not scan the workstation for every filesystem write, listening service or emulator user.

| Type | Name supplied by a client | Identity |
|---|---|---|
| `file`, `directory`, `worktree` | `desktop/app.js`, `android/**`, `.` | Existing physical worktree root and normalized local path. A directory overlaps covered descendants at path-component boundaries. |
| `port`, `process` | `8080`, numeric PID | Machine-wide integer. Ports are conservatively shared across protocols and interfaces. |
| `emulator`, `adb` | `emulator-5554`, an ADB server identifier | Machine-wide device or service name. Use the same ADB serial on each client. |
| `xampp`, `deployment`, `archive`, `sqlite`, `isf-registry` | `C:\xampp`, an output path, or an absolute database path | Physical path shared across resource types. |
| `mariadb`, `database`, `apache`, `cache`, `repository` | A shared instance/schema or operator-agreed name | Machine-wide normalized identifier. Use one agreed type and name for the service. |
| `go-cache`, `cargo-cache`, `python-env` | Absolute cache or environment directory | Shared path and descendants. |
| `github-repository` | `owner/repo` | Case-normalized repository identity. |
| `github-release`, `git-tag`, `branch` | `owner/repo#Ref` or a ref in the agent's repository | Repository plus case-sensitive ref. Releases and Git tags have distinct types. |

Existing symlinks are resolved. Windows paths are folded for comparison. Source claims from independent worktrees have distinct scopes. A shared deployment path can still overlap a claimed source path. Different aliases for a named service, separate SMB mappings and hard-linked files may require participants to agree on a canonical name.

## Collision outcomes

- **NONE** means the active conflict collection contains no overlap for the pair.
- **LOW** identifies peers declaring the same repository.
- **MEDIUM** identifies overlapping source paths inside one worktree.
- **HIGH** identifies a shared machine resource, release, tag or deployment overlap.
- **EXCLUSIVE** is a denied ownership request. The caller receives HTTP 409 and the conflicting resource and owner. A denied acquisition performs no mutation.

Soft overlaps warn both owners, even at HIGH severity. For a mutation that requires arbitration, clients must use `reserve`. A grant requires the absence of overlapping active claims and leases owned by other agents. A new soft claim against another owner's active reservation is also refused.

```powershell
.\codex-noclip.exe reserve github-release 'org/repo#v1.0' 180 'Publish prerelease' --profile publisher
# Check the process exit code and JSON grant before acting on the external resource.
.\codex-noclip.exe release 'lease-ID_FROM_GRANT' --profile publisher
```

Leases may last 1–3,600 seconds. Each carries owner, resource ID, purpose, creation time, last explicit renewal time and expiry. Repeat the owner's `reserve` request to renew before expiry. A general agent heartbeat does not extend a lease. After expiry a cooperating caller must acquire a new grant before continuing its critical section. The grant covers broker coordination. Shells, GitHub, Android and database servers do not independently enforce it.
