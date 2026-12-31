# Device consent

The owner approves **Codex on one installation** in the existing Hub owner
session. No additional account. Device identity here means possession of a
DPAPI-protected credential, not hardware attestation. The local Windows user
and trusted native application are the security boundary. Do not approve a
link from a message or an unsolicited prompt.

## One consent from a native product

On Windows run `wumode connect https://<hub-host> <branch>` for a checkout, or omit the branch to pair independently. Native products may invoke the CLI and
display its public fingerprint, or implement the following exchange in
their protected local broker. Never put secrets in command arguments, a URL,
chat, logs, project data, or model context.

1. Generate 32 cryptographically random bytes. Protect them in the local user store until completion or cancellation. Open
   `/owner/#connect=<lowercase SHA256 hex of those bytes>` on the configured
   HTTPS origin. Show the first 12 hex digits locally. Verify that the
   fingerprint matches and the request was started locally. Do not copy codes.
2. POST /owner/consent with Challenge, Label and explicit Scope. The browser
   uses workspace for current and future projects. An empty workspace returns
   422. Create or restore a project before retrying. For limited consent use
   projects with Projects and Scopes, optionally MemoryRead, CreateProjects
   and Expires. Existing limits and expiry remain in force.
3. Poll POST /remote/v1/connect over HTTPS without cookies or redirects.
   Send Origin, WuMode-Version 1, JSON Content-Type and Bearer with lowercase
   hex of the same random bytes. Send ReceiptVersion 1 and the same Native
   pairing UUID across retries. Optional Path and Branch describe a checkout.
   On 404 wait for approval. On interruption retry the same exchange. 410
   closes pickup. An approved exchange issues one device and an encrypted
   receipt bound to this proof and pairing identity. An explicit expiry
   and revocation still apply.
4. Save the protected profiles before submitting ReceiptVersion 1, Native
   and Acknowledge set to the returned Receipt on the same endpoint.
   Confirmation removes the encrypted payload and can itself be retried.
   The response to pickup has Receipt, Device (UUID), Hub (project UUID to project token),
   Memory (project UUID to read-only product token), and Vault (device
   sync token or empty). The broker must protect and separate these immediately.
   Product clients use only their own credential. Do not return this object
   through the Agent interface. Switch project via `wumode --project <id> status`.
   Inspect unified_device, memory_read, project_scopes and expires_at.
   Use `wumode projects` for deduplicated live project IDs across profiles.
   `wumode projects --access` lists origin, project_id, device_id,
   use_device_flag, unified_device and project_create for each live route.
   Discovery never changes the default. Unreachable profiles are omitted.
   If use_device_flag
   is true, prefix both commands with `wumode --device <device_id>` instead
   of `wumode`. Existing project slots remain intact. The default thread
   and older single-project profiles are never rewritten.

## Local product integration

The Windows CLI stores current-user DPAPI JSON under %APPDATA%/WuMode.
With use_device_flag, use %APPDATA%/WuMode/devices/<device_id>/WuMode.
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
The isolated TestOwnerSessions suite exercises owner CSRF, resumable delivery,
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
