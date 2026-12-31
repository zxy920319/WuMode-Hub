# Headless v2 · Agent business access

This opt-in extension uses the challenge and credential transport in [device consent](device-consent.md).
Existing project registrations retain their grant ceiling until an owner explicitly converts the registration.

## Workspace business access (migration 93)

An owner may submit `Scope: "workspace"` with the device challenge and label,
omitting explicit scope, project, product and expiry fields. A fresh registration
receives access to all active projects in the workspace, project creation,
Memory and Vault integration. Existing registrations remain unchanged on
upgrade. For a live project registration, POST `/owner/agent-access` with
`{Device, Session, Revision, Business: true}` using the owner session and
CSRF protection. Use the actual device and its consent session, never a
management alias. The revision is the current device settings revision.
A stale revision, a revoked registration and mixed old/new choices fail.
An active registration exposes `business_access` and `actor_id` in settings.
A revoked decision is marked `business_revoked` on remaining sessions. A true decision is durable across conversations. It never authorizes other
agents, owner decisions, or unattended execution.

An authenticated remote status reports `business_access` independently
of `unified_device` and legacy scopes. If `access_pending` is true use
`sync-access` from the same authorized device and project to pick up new
projects and product credentials. Re-read status after pickup. Keep
disconnected Vault devices disconnected. Business access is not inferred
from old grants, even if all scopes are present.

Submit the same owner edit with a fresh revision and `Business: false`
to revoke. Existing sessions and product keys lose access. A fresh explicit
enrollment with fresh credentials is required to reconnect. Completed
effects remain recorded. Back up before upgrading. Migration 93 refuses
to discard decisions on downgrade, including revoked registrations.

## Deck project browser

Deck uses the same workspace registration for project discovery and
`business assistant.project-summary`. Verify the live project, session,
device and operation capability before accepting the response. A newly
delivered project needs no additional receiver permission. A rejected
workspace request must not be retried under a legacy receiver or another
registration. The receiver's `summary_read` switch applies only to the
legacy device endpoint. Task delivery, local repository changes and model
calls keep their separate consent requirements.

## Session reuse and recoverable pickup (migration 94)

Use `wumode projects --access` to match the Hub, workspace and project UUIDs.
Keep the selected device and project prefix on `status` and `capabilities`.
Each chat supplies its own native session. Hub records the resolved session
on authorization and on versioned pickup. Use the existing continuation
protocol only for an eligible `continuable_execution_id`. An occupied ticket
does not justify pairing again or changing identity.

With business access, `manage` / `create_project` is followed by project pickup
in a compatible CLI. Confirm `project_access.status` is `verified`, select
the new project UUID and read back its capabilities before writing.
The checkout remains bound to its original target. After an interruption,
reconcile creation with its original request ID and check the original
project's status. Do not create a replacement project.

The C2 client retries a lost creation reply once with the unchanged request
and project UUID after confirming the original device, session and workspace.
It checks the source status before each pickup. With no pending delivery,
explicit sync returns zero counts locally. Read-only callers can inspect
`projects --access-read-only` without receiving any credentials. They must
treat an empty result as inconclusive until they check diagnostics.
For versioned delivery the target must match the workspace, device and
capability actor and grant `board.overview` before local publication.
After a lost ACK reply the client checks pending state on the original route
and verifies the installed target again. TestBusinessSessionCLI covers both
lost replies, counts committed projects and restarts Hub before retrying an
interrupted pickup with the same registration.

For either project or workspace access, when live status reports pending access and
`access_receipt_version: 1`, POST to `/remote/v1/sync-access` on the same
credential with `Device`, `Project`, `Native` (canonical session UUID) and
`ReceiptVersion: 1`. A nonempty delivery includes a `Receipt` UUID. Persist
credentials in protected local storage, verify the project routes, then
send the same fields with `Acknowledge` set to that UUID. A matching ACK
deletes the receipt. Repeating an ACK is safe. An interrupted delivery keeps
`access_pending` true on its original anchor. Repeat the request from a
live session on that anchor, including after a client or service restart.

The issuance transaction saves only an authenticated ciphertext per anchor.
Its key is derived in memory from the presented random credential with HKDF.
Workspace, device, grant and receipt bind the AES-GCM envelope. Replays
recheck current access, including disconnected products. Owner revocation
invalidates sessions and clears outstanding deliveries. Finish pickup or
revoke before downgrading. The server rejects requests without receipt version 1. Scoped decisions retain their original project, actions and deadline.

For a disposable integration run set `WUMODE_TEST_POSTGRES` to the test
database and `WUMODE_TEST_BUSINESS_EXE` to an absolute path to the built
Windows client. Run `go test ./cmd/core -run TestBusinessSessionCLI -count=1 -v`.
The fixture uses isolated profile and skill directories and a local TLS
listener. It drops responses after commit and checks recovery and revocation.

## Owner management and interrupted requests

Use the same authenticated owner session for management through the web
or the HTTP interface. GET `/owner/devices` returns
`revision` and one device record per session. Group by `id` and `actor_id`.
Use a live shared `unified_device` grant and its matching `session_id`
for the decision. An optional `previous_access` of `expired` or `revoked`
describes the session's last grant. Never infer current workspace access
from that field or from another session's permissions.

POST requests require the matching origin and `X-CSRF-Token` from
`/owner/sessions`. An agent bearer cannot approve these requests. After
a timeout or stale edit, read the current device state before any new
decision. To reconcile a lost first-approval response, POST
`/owner/consent/status` with only the original `Challenge` and `Label`.
The boolean `recorded` is a historical receipt for a matching business
decision. It does not prove that the CLI connected or retains access.
Check current access on the initiating device. Canceling before approval
does not send an edit. A revoked or expired registration needs a fresh
connection with a new fingerprint.
