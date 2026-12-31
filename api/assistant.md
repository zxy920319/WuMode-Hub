# Local Assistant v1
Owner session and CSRF POST /owner/assistant JSON action pair, revoke or list with projectId. Pair and revoke need deviceId and requestId UUIDs. Pair requires the locally verified full fingerprint (SHA256 hex of the 64-character random bearer). Never paste the bearer. List returns devices, model, leaseId and available. Do not select a device implicitly.
Native HTTPS POST /assistant/v1/{reconcile,register,renew,unregister} with matching Origin, JSON, no cookies and the dedicated Bearer. Fields projectId, deviceId, instanceId and requestId are UUIDs. Reconcile returns generation and pending. Register compares generation then increments it. Renew and unregister require current generation and leaseId. Register and renew send version 1, provider local, ready, model and capabilities (ticket.review when ready). Renew every 10 seconds, server expiry 30 seconds. On 409 reconcile first, on 403 stop. Apply migration 52 before use. No automatic pairing or deployment.
Migration 54 adds reviews. POST owner action history with projectId and ticketId to read version and reviews. Action review requires that snapshotId, selected deviceId, leaseId and requestId. Native take and result require a current lease. Persist reviewId before inference. Result includes reviewId and report arrays issues, evidence, impact, suggestions and unverified. Reconcile pending IDs before retry. Review never starts a ticket execution.
Codex opt-in: select Assistant under Project tools or board settings to pair. For provider codex, ready model must be Codex (OpenAI). Each owner review must explicitly pass confirmCodex=true for the current lease and version. Local requests reject this flag. Codex takes receive only the selected ticket title, description, scope and acceptance items. Clients must start a fresh read-only session without tools or prior context.
Windows opens #board?project=PROJECT&assistant=DEVICE.FINGERPRINT on the paired origin. These are public identifiers only. Both sides display the first 12 uppercase hex digits of SHA256(origin|project|device|fingerprint) in groups of four. No permission is granted until the owner compares the codes and confirms. Never share the dedicated bearer.
Owner presence returns non-revoked devices of visible workspace projects. Navigation shows connection state, computed from the server lease independently of model readiness. An unavailable status request means unknown.
Custom model clients use provider api and model API · origin · model. A matching confirmEndpoint is required on each review. The same field minimization applies as for Codex.

## Optional host monitoring

Native register and renew can return hostMonitor with address, topic, username and password. Provision the server once. Set WUMODE_MONITOR_ADDRESS to an mqtts URL on the public Hub hostname, WUMODE_MONITOR_TOPIC to a single non-retained host telemetry topic ending in /state, and WUMODE_MONITOR_SIGNING_KEY to an access-restricted dedicated RSA private key file of at least 2048 bits. Leave unset to disable. Enable only if all paired workspace devices may read these aggregate metrics.

The broker must enforce TLS and verify RS256 with the dedicated public key. Require issuer wumode-monitor, audience equal to the broker hostname, username equal to the username claim and expiry disconnect. Enforce an exact subscription-only JWT ACL and deny all other reads and writes. See [ACL format](https://docs.emqx.com/en/emqx/latest/access-control/authn/acl.html) and [expiry settings](https://docs.emqx.com/en/emqx/latest/access-control/authn/jwt.html). Restrict upstream publication separately. Verify rejection of publishes and other subscriptions before enabling. The existing private Smart Home broker needs a compatible gateway or broker configuration for this mode.

A token is scoped to the workspace and device and expires within 150 seconds. The client discards access on loss of its 30-second registration or unbinding. Revoking a device stops renewal. An already issued token can remain valid until expiry. Never log response bodies or persist the grant in assistant_events.

### Local Messenger adapter

A private deployment may instead mount a dedicated host-monitor.json under /run/messenger, readable only by Core. Set Topic to the exact state topic, Username and Password to a dedicated read-only broker account, and CA to the PEM trust anchor for the Messenger TLS listener on loopback port 8883. Keep this file and backups outside Git. Restart Core after rotating the credential or trust anchor. No second broker is needed.

This mode binds port 9444 only to tailscale0, applies the same owner check and TLS certificate as the Hub and signs device grants with an ephemeral monitor-only key. Restarting invalidates those grants. Clients re-register or renew for a new grant. The adapter forwards only a single exact clean-session subscription, acknowledgements and pings. No publication or arbitrary upstream destination is allowed. Removing this optional config and restarting Core disables the adapter.

## Background prompt processing

See [automation](automation.md) for the revision grant, optional local
automation.prompt capability, lease and recovery protocol. Desktop negotiates
this independently of review and development. Only an available loopback
Ollama model may advertise it. An explicit Owner grant is still required.
The device persists a protected result before attempting submit. It queries
the receipt before resending and never switches to another provider.

For an isolated Windows test, build the Deck wumode-core library tests with
`cargo test --locked -p wumode-core --lib --no-run`. Set WUMODE_TEST_DECK_EXE
to that test executable, WUMODE_FIXTURE_MODEL to an installed local Ollama
model and WUMODE_TEST_POSTGRES to a disposable database. Run
`go test -count=1 -v ./cmd/core -run '^TestAutomationAssistantLive$'`.
The fixture uses a temporary pairing, a test-only loopback TLS trust anchor
and a synthetic ticket. It drops a submit before dispatch and the next
response after commit. Expect two reconciliations, a single inference and a
single append. The normal CI suite does not require the desktop or a model.

## Context Mode v1 (migration 107)

Reconcile advertises `context_protocol: 1`. A compatible Deck echoes it on
register, renew, reserve, take, progress and result. Registration and renewal
replace `context_modes` with a map of `purpose.tool.mode` to adapter version.
An expired lease advertises no modes. Owner and business list and history
use the same projection. Review and development require an explicit `context_mode`.
Missing, empty, null and unknown values fail. Never retry by changing mode.

| Request | Supported keys | Model input |
| --- | --- | --- |
| review | review.local.clean, review.codex.clean | Required `clean_brief`, 1–6000 UTF-8 bytes. Supply a neutral goal, objects, constraints and observable criteria separately. No ticket, tools, attachments or history. Text review only. |
| review | review.local.normal, review.codex.normal | Compiler output limited to the approved ticket fields. No publications or self-audience preview. |
| review | review.local.native, review.codex.native | Title, then fields chosen by the model from Description, Scope, out_of_scope and Acceptance. |
| develop | develop.codex.normal | Compile a fresh snapshot projection including task, parent requirements, dependency results, instruction and specs. |
| develop | develop.codex.native | Goal and read locators. The coordinator can supply selected snapshot fields on request. |

Use `snapshot` for a direct ticket snapshot subject to provider field limits, including transferable development. It does not request compiled material or a mode receipt. Only clean review accepts
`clean_brief`. Existing provider confirmations, grants and task prerequisites
still apply. Mode does not authorize GUI access, code changes or publication.
A 409 `context_unavailable` means the capability or required material could
not be verified. Recheck before making a new attempt.

Adapter modes bind `context_binding` (key, version, mode, category, compiled,
SHA-256 digest of UTF-8 material) to the lease, ticket snapshot and request ID.
Deck verifies the material and echoes the binding as `context_receipt` only
after a model turn. `context_reads` names the fields supplied on demand.
History exposes requested binding and nullable `effective_mode`. Neither
is a task acceptance or an independent isolation attestation. Do not retry
an unknown launch. Compare saved checkpoints before resuming on the same
computer. Mode-bound work cannot be transferred. Start a separate request
to change modes after reconciling the old attempt.

Deploy Hub with migration 107 before upgrading Deck. Downgrade refuses to
discard bound requests. Preserve their receipts before restoring a prior
database version. CLI uses the unchanged business envelope.
