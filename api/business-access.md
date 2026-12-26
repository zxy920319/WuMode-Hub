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
