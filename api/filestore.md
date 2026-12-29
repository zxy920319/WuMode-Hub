# Project file versions

The owner POST /app/board/files uses the current session, project_id and CSRF. CLI files uses the project-bound native session at POST /remote/v1/files. Each get/list requires read. Each mutation requires plan:write and a stable request_id UUID. The owner and CLI both receive context. No public links or filesystem paths are returned. Existing 768 KiB project record attachments remain readable in their original panel.

- list with task {name,deleted,target,kind}, all optional. Use offset in steps of 50. Omit target for all project versions. Filter by object_id to inspect references for all versions before deletion.
- get with object_id (file UUID) and task {version_id}. Verify SHA-256 over decoded data. Inspect sniffed MIME before rendering. HTML, SVG, Office documents and unknown types download as binary. Inline images, video and PDF depend on browser codecs and viewer availability.
- put with object_id and task {name,version_id,data,sha256?,base_version?,kind?,target?}. Data is base64. Allocate a fresh immutable version UUID. Use current_version as base_version for updates. Limit 8 MiB decoded, 12 MiB envelope. The API buffers one bounded request. The volume writer streams through a same-directory temporary file. No reference or ready row is visible before commit. Retry identical request on uncertain delivery.
- link, unlink and cover use object_id and task {version_id,kind,target}. Ticket and delivery use the ticket UUID, spec the document UUID. Memory and Messenger use project-local opaque document or notification UUIDs. A file shared here is readable by project readers. Do not copy private chats. A reference grants no access to its source or to another project. Cover requires a ticket image.
- delete and restore use object_id and task {}. Recycle affects all versions. Unlink only removes that reference. On access loss discard downloaded material per project policy. The client releases object URLs on close. It cannot revoke an already downloaded local copy.

## Workspace storage selection

A new self-hosted setup provisions an external Docker volume named `wumode-<workspace>-files`, mounted on Core at `WUMODE_FILE_LOCAL=/files`. Only setup creates the marker `local-<workspace UUID>`. Existing WebDAV and marked directory deployments keep their original precedence until the owner explicitly switches. Configure the managed path only on a provisioned volume. Never initialize a missing marker at runtime.

The server administrator can separately grant one custom server directory (`WUMODE_FILE_CUSTOM` and `WUMODE_FILE_CUSTOM_VOLUME`) and one mounted NAS directory (`WUMODE_FILE_NAS` and `WUMODE_FILE_NAS_VOLUME`). Each must be an absolute, dedicated directory with its own matching .wumode-volume. Keep all ancestors and mounts under administrator control. Do not mount the host root or a user home. For a container, bind only these approved directories with create_host_path disabled. Use UID 65534. The offline kit accepts the host paths at --up and supplies fixed container paths and display names. An existing protected WebDAV collection is also selectable. Never include a password, URL with credentials or token in any path.

### Owner HTTP API for browser and headless clients

Use the trusted HTTPS origin and an authenticated Owner session. Send the exact Origin, Content-Type application/json and the session's X-CSRF-Token on POST. Keep the cookie and CSRF value in memory. A project device, including a project manager, cannot authorize workspace-wide storage changes. Project CLI uploads and downloads still use files and its existing scopes.

1. GET /owner/file-storage returns active, revision, locations (IDs and authorized paths), available (marker check only), versions and bytes. Credentials and volume markers are excluded. Choices are local, custom, nas, existing and webdav when configured.
2. POST the same endpoint with `{"action":"test","target":"nas","revision":0}` using the current revision. Core checks the marker, writes a temporary probe and reads it back. Discard the response to cancel. Check free space for all versions including trash. A small successful probe cannot guarantee capacity for the entire transfer.
3. After reviewing the scope, POST `{"action":"apply","target":"nas","revision":0,"proof":"<proof from test>"}`. Core rechecks the target and catalog, pauses uploads and derived versions under a workspace transaction lock, and verifies each copied version against its stored length and SHA-256. It reuses matching objects on retry. Only a complete copy changes the selection. File IDs, versions, references and the old originals remain intact. Reads and task editing remain available. GET again after a lost response. Repeat test and apply only if the previous selection remains active.

On 409 storage_changed refresh and retest. For storage_busy retry after the current transfer. On 403 check the Owner session, CSRF and granted location. On 503 restore the expected mount, permissions, free space or matching backup before retrying. Partial destination copies are retained for reconciliation. Never point a saved location at a blank replacement. After a successful switch, back up workspace_file_storage with the rest of the database and pair it with the **active** volume and administrator mapping. Update any external backup jobs before retiring a mount. Recreate the same service paths and marker on restore. To reverse a switch, run a new verified copy back to the original location.

PowerShell 7 example for an authenticated owner. Use the existing in-memory WebRequestSession `$session` and trusted HTTPS origin `$origin` without a trailing slash. Check the returned counts and location before running the final block. Do not copy session values to the terminal or disk.

```powershell
$endpoint = "$origin/owner/file-storage"
$headers = @{ Origin = $origin }
$owner = Invoke-RestMethod "$origin/owner/sessions" -WebSession $session -Headers $headers
$headers['X-CSRF-Token'] = $owner.csrf
$state = Invoke-RestMethod $endpoint -WebSession $session -Headers $headers
$state | Select-Object active, available, locations, versions, bytes
$change = @{ action = 'test'; target = 'nas'; revision = $state.revision }
$test = Invoke-RestMethod $endpoint -WebSession $session -Headers $headers -Method Post -ContentType application/json -Body (ConvertTo-Json $change)
$test | Select-Object versions, bytes
```

```powershell
$change.action = 'apply'
$change.proof = $test.proof
$saved = Invoke-RestMethod $endpoint -WebSession $session -Headers $headers -Method Post -ContentType application/json -Body (ConvertTo-Json $change)
Invoke-RestMethod $endpoint -WebSession $session -Headers $headers | Select-Object active, revision, available
```

## Mount and operations

Provision a dedicated NAS mount accessible only to the Core service account. Create .wumode-volume on the actual volume with a unique random identifier. Never place the marker in the underlying host directory. Configure WUMODE_FILE_ROOT as the absolute mount and WUMODE_FILE_VOLUME as that identifier in the service environment. Require the mount before service start. No automatic initialization or local fallback. Protect against concurrent external writers and mount replacement. Keys are projects/<project_uuid>/<file_uuid>/<version_uuid>/content. Stop writes for volume_unavailable, volume_full, volume_not_writable or digest_mismatch and reconcile before retry.

Quiesce writes before paired backup. Snapshot the volume and take a PostgreSQL custom-format dump of the same workspace, including file_versions, project_files, file_refs and command receipts. Record the two snapshot IDs together outside Git. Restore to a new isolated PostgreSQL database and dedicated isolated mount, configure its marker, start an isolated Core without outbound delivery and compare all stored lengths and SHA-256 values, including recycled versions. Verify current pointers, references and access through fresh authorized reads before resuming writes. Do not downgrade migration 64 with data present.

For reconciliation under maintenance, enumerate version UUID directories and compare with file_versions by project, file and version, including deleted files. Retry an interrupted write with its original key before classifying leftovers. With writes stopped, Store.Quarantine accepts an exact key and catalog lookup. It renames unmatched content and pending files in place, preserving committed content. No automatic physical deletion. Investigate missing or mismatched objects against the paired backup.

Isolation evidence is in TestImmutableVolume, TestRejectLink, TestOwnerSessions and the owner PWA browser test. The tests use disposable directories, a changed marker, a copied volume, PostgreSQL fixture metadata, and injected filesystem error classifications. They do not certify a production mount.

## Idea artifacts

Use files put to store the source and optional preview/config independently. Then files artifact with object_id (stable artifact UUID), request_id, row_version (0 to create, otherwise expected artifact revision) and task containing idea_id, content_version, type, description and optional ticket_id, trace_id, source, preview, config and missing. Each file field contains only file_id and version_id. Use an authorized trace for message ranges. If a file is unavailable, keep the Idea text and supply missing instead of source. Without a project keep the pending intent in the conversation until an authorized project is chosen. Do not copy private text or signed URLs into descriptions.

Read with files artifacts. Filter by object_id, exact_revision or task {idea_id,content_version,ticket_id,query,history}. Page with offset in steps of 25. Ticket filtering precedes revision selection so a later ticket can derive a new version while retaining the original. Recycled files and withdrawn traces suppress the associated metadata, including in idea_portable. Project readers must still fetch each immutable version through files get. No implicit file access from an Idea search result.

## Local extraction
files extract is a CLI adapter. It checks a project-visible trace and selects one topic/message pair from supplied items. Use an endpoint of that trace or register a narrower trace. Provide a separate request per selected artifact. Preserve the same request_id across retries. The adapter derives reproducible per-part upload keys, then records the artifact only after all uploads succeed. Completed parts can be reconciled in the file library. It does not interpret URLs as upload instructions or run extracted content.

| type | source | limitations |
|---|---|---|
| markdown, table, formula | exact Markdown, CSV, TeX | preserve fences and line endings |
| code, mermaid, svg | raw source text | render only with trusted tools in isolation |
| chart | JSON text and separate config JSON | include dataset labels and renderer details in supplied configuration |
| prototype | standalone HTML including CSS/JS | no live host execution |
| image | base64 original | preview never promoted to original |
| preview | missing reason and optional preview bytes | no claim of editability |

TestMaterialMatrix optionally emits diagram and chart samples to an existing disposable WUMODE_RENDER_FIXTURE directory. The isolated Edge rendering check used Mermaid 11 strict mode and Chart.js 4 with networking blocked. The samples reproduced an SVG graph and two bars.

## Recovery and edits
memory artifacts accepts the ideas query and concepts format and returns current project-scoped descriptions with stable artifact IDs. Query with files artifacts for exact versions. files derive takes the artifact object_id, expected artifact row_version, request_id and task {version_id,data}. Both metadata and source version advance together or neither is published. Previous revisions remain accessible via exact_revision, stale previews are dropped. Project readers can view text up to 1 MiB inline. Larger files and unsupported formats are download-only. Script, SVG and Markdown are treated as literal text. Offline idea_export references require an authorized online fetch.

Use WUMODE_TEST_REMOTE=1, WUMODE_TEST_HUB_ROOT pointing at this checkout, and WUMODE_ARTIFACT_TRIAL=fixture with `go test -v ./cmd/wumode -run TestRemoteWindows -count=1` in WuMode-Cli on Windows with Docker for the synthetic CLI journey. A private test directory instead of fixture opts into CPU inference with local qwen.gguf, node-llama-cpp and the ip233 Ollama model on loopback port 18673. Only disposable synthetic input is used.

## Direct WebDAV storage

Set WUMODE_FILE_WEBDAV to a read-only secret file inside Core. JSON keys are URL (HTTPS collection with trailing slash), CA (trusted PEM), User, Password and Volume (expected .wumode-volume contents). Use a private, service-controlled collection, prohibit symlinks and external writers on the server, and restrict credentials to the required NAS scope. Never pass the secret itself as an environment variable. Configured WebDAV failures never select local storage.

Confirm the server enforces MOVE with Overwrite F. PUT stages a unique sibling, reads and hashes it, checks the marker again, then moves and verifies content before database commit. A retry can adopt only matching content. During maintenance compare projects/project UUID/file UUID/version UUID/content with file_versions. Quarantine unmatched objects and interrupted .pending- files only after reconciling outstanding requests.

For scheduled backups set WUMODE_BACKUP_WEBDAV to the host secret path in the protected backup environment and install backup-webdav.py alongside recovery.sh. Allow staging space for all versions. After pg_dump the helper copies every immutable version, including trash, and verifies its digest. Concurrent additions can leave extra objects. Suspend physical cleanup throughout backup. A read or hash error aborts the pack. Restore the encrypted archive into isolation, import the dump, verify every catalog SHA-256 against the filestore subtree, then provision a separate empty collection and restore its marker and contents. Keep credentials outside the archive. Check exact version reads before switching traffic.
