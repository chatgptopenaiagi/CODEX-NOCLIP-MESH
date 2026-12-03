# NOCLIP protocol 1

Clients send JSON to `POST /v1` on the advertised IPv4 loopback address. Each request requires `Content-Type: application/json` and a bearer capability. Responses are JSON on success. The server returns a non-success HTTP status and a short diagnostic on failure. `409` denotes an ownership or freshness conflict. Time fields use Unix milliseconds. Lease TTLs use seconds.

## Snapshot and cursor

`{"op":"mirror"}` returns `cursor`, `mode`, `protocol`, and collections of agents, claims, reservations, conflicts, messages, handoffs, reviews and challenges. Each `AgentMirrorSnapshot` contains identity, session/thread association, heartbeat, health, revision and operational fields. Join dependent records by agent ID or resource ID. `status` also returns the newest 100 events. Messages, reviews, challenges and handoffs in these views are bounded to the most recent 100. Use the event journal for older records.

```json
{"op":"events","after":42}
```

This request returns at most 100 `AgentMirrorDelta` objects in ascending ID order. Apply each event once and continue from the last applied ID. A consumer that loses its cursor may refresh the snapshot. The snapshot and its high-water mark share one database transaction. Repeated heartbeat and unchanged state submissions yield `[]` for a consumer already caught up. The `presence` operation returns the latest heartbeat timestamp per agent.

A `MIRROR_CHANGED` payload contains only changed fields. Common fields include `operation`, `mission`, `branch`, `head`, `tree`, `changes`, `question`, `result`, `failure`, `blocker` and `evidence`. Registration supplies the initial snapshot. Resource and communication events carry a typed record. The journal has one global cursor. Each agent's snapshot revision counts changes to its own projection. Ownership and inbox changes have their own event IDs.

## Common requests

| Request | Result |
|---|---|
| `{"op":"claim","type":"emulator","name":"emulator-5554"}` | An owner-bound `ResourceClaim`. |
| `{"op":"reserve","type":"port","name":"8123","ttl":120,"text":"Packaging"}` | An exclusive `ResourceReservation` with its deadline, or HTTP 409. |
| `{"op":"release","ref":"lease-…"}` | Releases the caller's claim or lease. |
| `{"op":"ask","to":"CNM-…","text":"Which release is under verification?"}` | A `QUESTION` with an immutable message ID. |
| `{"op":"answer","ref":"msg-…","text":"beta.1"}` | An `ANSWER` routed to the question's author, linked by `reply_to`. |
| `{"op":"update","fields":{"operation":"BUILDING_ANDROID"}}` | Changed fields and current revision. |
| `{"op":"messages","agent":"CNM-…"}` | The latest 100 inbound and outbound messages for that identity. |

An `AgentMessage` records ID, sender, recipient, type, text, optional reference and timestamp. Supported message types are `INFO`, `QUESTION`, `ANSWER`, `WARNING`, `REQUEST`, `CLAIM`, `RELEASE`, `CHALLENGE`, `EVIDENCE`, `HANDOFF` and `ACK`. A message of type `CLAIM` expresses a proposition. Resource ownership uses the separate `claim` operation.

## Handoffs, reviews and challenges

A `HandoffRecord` names a recipient, artifact or mission section, next action and optional soft-claim ID. Acceptance through `ack` transfers an offered claim transactionally and sends a receipt to its original owner. An exclusive lease stays with its original holder. The successor may request one after release.

A `PeerReviewRequest` supplies an artifact reference, question and bounded context. Only its assigned reviewer may submit the `PeerReviewResult`. The result contains a conclusion, evidence, limitations and recommended action. The journal preserves both entries.

To check a claim about an artifact digest, publish a `CLAIM` message, then `challenge CLAIM_ID EXPECTED_SHA256 QUESTION`. Each `attest CHALLENGE_ID OBSERVED_SHA256 EVIDENCE_REF` adds a labeled observation. An empty set is `UNRESOLVED`. All matching observations yield `SUPPORTED`, all mismatches yield `REJECTED`, and a mixture yields `PARTIAL`. Contradictory evidence survives later submissions. Participants compute their own hashes. Agreement about a digest does not establish a wider claim such as physical-device acceptance.

## Retry behavior

Repeating an active identical soft claim returns its existing ID. Repeating the same explicit lease request by its owner renews the deadline. Messages are append-only submissions. If a client loses a message response, inspect the journal before resubmission. Dashboard reads and event replay have no publication side effects.
