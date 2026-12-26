# Headless v2 · Agent business access

This opt-in extension uses the challenge and credential transport in [P13](device-consent.md).
Existing P13 clients retain the v1 grant ceiling until an owner explicitly converts the registration.

## Workspace business access (migration 93)

An owner may submit `Business: true` with the device challenge and label,
omitting legacy scope, project, product and expiry fields. A fresh registration
receives access to all active projects in the workspace, project creation,
Memory and Vault integration. Existing registrations remain unchanged on
upgrade. For a live P13 registration, POST `/owner/agent-access` with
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

## Owner management and interrupted requests

Use the same authenticated owner session for management through the web
or the HTTP interface. GET `/owner/devices` returns `business_supported`,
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
