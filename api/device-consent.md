# P13 · Device consent v1

The owner approves **Codex on one installation** in the existing Hub owner
session. No additional account. Device identity here means possession of a
DPAPI-protected credential, not hardware attestation. The local Windows user
and trusted native application are the security boundary. Do not approve a
link from a message or an unsolicited prompt.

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

## One consent from a native product (legacy)

On Windows run `witchup connect https://<hub-host> <branch>` in an actual
Codex conversation and checkout. Native products may invoke the CLI and
display its public fingerprint, or implement the following exchange in
their protected local broker. Never put secrets in command arguments, a URL,
chat, logs, project data, or model context.

1. Generate 32 cryptographically random bytes. Keep them in memory. Open
   `/owner/#connect=<lowercase SHA256 hex of those bytes>` on the configured
   HTTPS origin. Show the first 12 hex digits locally. Verify that the
   fingerprint matches and the request was started locally. Do not copy codes.
2. On Hub, name the device, select the exact projects and common scopes,
   then approve once. Read is mandatory. Vault pairing and Memory read
   are opt-in. The default lasts until revoked. The 15-minute option applies
   to the whole selected device bundle, across chats. A chat-only lease is
   a separate, narrower Vault policy. No UI action by an Agent can substitute
   for the owner's decision. Closing or cancelling before approval grants nothing.
3. Poll POST `/remote/v1/connect` on that origin for at most five minutes,
   no cookies or redirects. Send Origin, WuMode-Version 1, JSON Content-Type
   and Bearer with lowercase hex of the original random bytes. Body fields
   are Native (Codex thread UUID), Path (checkout), Branch. The initial
   checkout is shared metadata. Each ticket must still verify its own checkout.
   404 means no redeemable decision. The owner session must still be valid.
   The first successful exchange consumes the challenge atomically. An
   interrupted successful exchange cannot be replayed. Check and revoke
   the orphan device in Hub before starting over.
4. The response has Device (UUID), Hub (project UUID to project token),
   Memory (project UUID to read-only product token), and Vault (device
   sync token or empty). The broker must protect and separate these immediately.
   Product clients use only their own credential. Do not return this object
   through the Agent interface. Switch project via `witchup --project <id> status`.
   Inspect unified_device, memory_read, project_scopes and expires_at.
   Use `witchup projects` for deduplicated live project IDs across profiles.
   `witchup projects --access` lists origin, project_id, device_id,
   use_device_flag, unified_device and project_create for each live route.
   Discovery never changes the default. Unreachable profiles are omitted.
   If use_device_flag
   is true, prefix both commands with `witchup --device <device_id>` instead
   of `witchup`. Existing project slots remain intact. The default thread
   and older single-project profiles are never rewritten.

## Local product integration

The Windows CLI stores current-user DPAPI JSON under %APPDATA%/Witchup.
With use_device_flag, use %APPDATA%/Witchup/devices/<device_id>/Witchup.
Product files contain Origin, Native (device UUID in these product files),
Project (Memory only, zero for Vault), Token and Roots. Validate the configured
origin and expected device before use. The CLI must run under the same OS user.

* Vault reads only `products/vault/<device_id>.dpapi`. Call the existing
  `/api/vault/v1/sync` with that device, token and an explicitly selected
  project. Never call pair again. Sync checks device, project, expiry, actor,
  and the consent's original grant at each request. Events must match the
  selected project. A top-level trusted_execution equal to request.id
  indicates this same enrolled Codex device, source grant and live session.
  request.session is the Hub session UUID. A matching session alone is
  insufficient. With no marker require local approval. Enforce local directory,
  action, file and sensitive-content policy even with a marker. The marker is
  valid for that response only. No write permission or external send is implied.
  On disconnect stop using cached trust. Check again before acting. Stop or
  pause active work locally on revocation and report actual state on reconnect.
* Memory reads only `products/memory/<project_id>.dpapi`. Check with POST
  `/remote/v1/memory-check` using the same headers as connect but its own
  product bearer and JSON Device and Project. Only 200 with scope memory:read
  is success. This endpoint checks authorization, it does not serve memories.
* Revoke the device on the Hub owner page to invalidate all associated
  authorizations on the next online check. Revoking the original project
  grant disables that project's product access. Legacy Vault pair revocation
  only disconnects Vault. Other products can open /owner/ for management.
  Do not auto-approve new products, actions or projects. Local conflicts,
  expired decisions, unsupported versions and connection failure fail closed.

## Verification and release

Apply migration 44 after 43. Downgrade refuses to discard redeemed consent
bindings. Back up before migration. Never drop a mapping to recover access.
The isolated TestOwnerSessions suite exercises owner CSRF, one-time redemption,
two projects and multiple chats, denial, Vault sync, Memory and device revocation.
Enable WUMODE_TEST_OWNER_BROWSER=1 for the consent form. TestBundleStorage
checks DPAPI and conflicts on Windows. Set WUMODE_TEST_REMOTE=1 for the
separate Windows CLI TLS journey. These tests do not attest production rollout,
real product integration, or a full interactive Windows connect on a user's device.

## Workspace creation

Owner consent accepts optional `CreateProjects` (default false). It is
independent of project selection and the project permissions toggle.
Each selected grant then carries workspace `project:create`. Revoke every
such grant or the device to remove that capability. Existing grants are
unchanged. Creation does not authorize access to the newly created project.
