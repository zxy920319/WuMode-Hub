# Vault v1

## Find your device first

The board works without Vault. For local analysis, use the same Windows account as the installed CLI. Run `wumode projects --access`, then match the private Hub HTTPS origin and exact project UUID. If the list is incomplete, check connectivity, the CLI version and known devices before requesting consent. An offline profile can disappear from this list.

### Current Vault on Windows

1. Check `vault hub_status` and **执行与权限** on the device. Preserve existing project and directory settings. If the local service is offline, start it and check again.
2. Run `wumode [--device DEVICE_UUID] --project PROJECT_UUID status`. Include the device flag when `use_device_flag` is true. Use the same selection for the commands below. Verify live business access, the project and the device. A project grant alone is insufficient. New devices require [owner consent](device-consent.md) once. A denied or revoked registration must stop.
3. Check `wumode … vault status`. With an existing unified business registration, use `wumode … vault prepare` only if Vault 0.0.8 needs the previous product path. This creates missing folders and a hard link to the same DPAPI-protected Vault product file under the current user’s WuMode profile. The link survives deletion of the other filename. This requires system-trusted HTTPS. Existing conflicting files are preserved. No Hub credential is copied, no local directory is selected and no grant is created.
4. Only for a locally unbound installation, choose a trusted checkout with its own Git directory. Supply the actual origin, project UUID, device UUID and approved root in a real Codex session with a checked-out branch. Use the matching installed CLI and the local Vault client.

   ```powershell
   vault hub_connect '{"origin":"https://your-hub","project":"PROJECT_UUID","device":"DEVICE_UUID","root":"D:/repo"}'
   ```

5. Check `vault hub_status` and **Menu → Settings → Device management**. Verify the heartbeat, project and Codex availability. Select the permitted directory locally in Vault. Do not pair again when switching chats. A ready device still checks each requested file.

### Legacy connections and migration

The current client can inspect, recover or disconnect an existing legacy connection. It does not create independent pairings or accept codes. Only historical clients and compatible owner interfaces used a five-minute, single-use code for the legacy device UUID. For migration, verify the intended Hub project and preserve the original configuration until the owner chooses to disconnect it. Use the current flow above after disconnecting. Verify sync before revoking any obsolete pairing. Never copy a token or local credential file between devices. Local `vault hub_disconnect` does not revoke the Hub device.

Revoking a legacy pairing disconnects Vault only. Revoking a unified device affects all its grants. Revoking a project grant disables its product access. After revocation verify the next sync is denied and check any running process locally. A disconnected device cannot confirm termination.

## Run a local analysis

Choose a trusted independent Git repository and enable Codex locally. For a task in todo or in progress, send a relative UTF-8 text file path (64 KiB maximum) and a prompt with `wumode … vault dispatch`. For example, replace the placeholders below and pass the JSON on stdin.

```json
{"request_id":"REQUEST_UUID","object_id":"RUN_UUID","ticket_id":"TICKET_UUID","task":{"Device":"DEVICE_UUID","File":"notes/guide.md","Prompt":"Summarize","Action":"read"}}
```

The Hub rejects unsupported actions, traversal, hidden files, suspicious names and sensitive prompts. The device enforces actual file identity, size, content and [local approval rules](device-consent.md#local-product-integration). A file outside the selected directory cannot reuse its approval. The prompt and file may go to the configured model service. Read the answer locally in Vault. A finished process does not complete the ticket.

Use `wumode … vault history TICKET_UUID [RUN_UUID]` or the task’s **Vault execution history** to distinguish Hub acceptance, a delivery awaiting acknowledgement and device events. Use `wumode … vault control` with `{"request_id":"NEW_UUID","object_id":"RUN_UUID","source":"stop"}` on stdin for a stop request. Wait for device confirmation. After uncertain delivery check history first, then retry with the same session, request UUID, run UUID and payload.

## Agent protocol

Use `manage` with `kind=vault_status` to check live access. `not_connected` means the local binding needs attention, `device_offline` means a stale heartbeat, `resource_unavailable` means an incompatible project, Codex setting or file, and `disconnected` indicates a revoked Vault connection. Check the service and directory before considering new credentials. Authorization failure is separate. Disconnecting just Vault blocks further sync and dispatch without switching off other Agent access.

The capability `vault.history` maps to `kind=vault_history` with `ticket_id` and optional run `object_id`. It returns up to 50 matching runs without prompts or file contents. A live business registration can follow its own runs across sessions of the same device, project and grant. Dispatch and control use `vault_dispatch` and `vault_control` with the CLI fields above. The existing `vault_status` preserves session-scoped visibility for legacy callers. Business registrations skip legacy pairing.

## Protocol

The authenticated owner uses GET/POST /app/board/vault (list, pair, revoke), POST /app/board/vault/dispatch, POST /app/board/vault/control and GET /app/board/vault/history/{task}. Owner mutations require same-origin JSON and the session CSRF header. The task UUID identifies the card, the execution UUID identifies a single request. A device accepts one active run. Reuse an identical request ID after ambiguous delivery. Names, file paths and prompts are stored privately in the Hub database. Never include secrets.

Only legacy enrollment uses HTTPS POST /api/vault/v1/pair with device and code. Both paths use POST /api/vault/v1/sync with device Bearer, project, agents and at most 50 events. Pairing secrets are stored as digests. Native calls do not use browser cookies. A heartbeat older than 15 seconds is offline. A queued request expires after 30 minutes. Events carry event, execution, task, project, state, Unix time and a strictly increasing positive device sequence per execution. ACK order follows send order and event IDs deduplicate retries. Only device events confirm actual run state. Stop, pause and resume target one execution. A local pause requires a local resume. Revocation rejects the next sync and cannot confirm offline termination. Always check Vault locally after loss of contact.

Deploy migrations 27–29 after the existing project migrations. Preserve these tables on binary rollback. Only the authenticated private HTTPS endpoint should be reachable.

## Isolated verification

On Windows set `WUMODE_TEST_POSTGRES` to a disposable database, `WUMODE_TEST_VAULT_CLI` to the absolute path of a built CLI and `WUMODE_TEST_VAULT_PYTHON` to the Python interpreter with Vault 0.0.8 installed. Run `go test ./cmd/core -run '^TestVaultBusinessJourney$' -count=1 -v`. The test uses an isolated profile, local TLS and the installed Connector. It substitutes a local child for the external model and simulates device events for the separate stop-control case. It does not inspect a real user’s files or run a model provider.
