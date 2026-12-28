# Private ARM64 package (WU-057)

From the repository root on a build machine with Go 1.26.8, Node 24, npm and Docker, run `IMAGE=wumode:$(git rev-parse --short HEAD) sh deploy/pi/build.sh`. During upgrade, `witchup:` tags are still accepted. Record the commit and image ID. This default command only builds and smoke-tests. For authorized delivery include the transfer and verification command as described below. Never build on the Pi. The isolated build context includes the static Go binary, timezone data, Hub PWA with board and calendar. The Owner login page links to the installable board at /app/#board and calendar at /app/#calendar. The legacy desktop app and preview credentials are excluded.

The base image needs no household feed. Before upgrading a host that mounts
`/run/messenger/collections.json`, set `WUMODE_COLLECTION_TIMEZONE` to the
feed's IANA zone (for the original Irish installation, `Europe/Dublin`).
Keep the same zone as existing entries. An absent or invalid zone pauses
imports without changing scheduled entries or disabling other reminders.
See the [distribution audit](../../docs/distribution-audit.zh-CN.md) before packaging.

## Local image lifecycle

Use a local Docker context and Buildx. The dedicated wumode-hub-builds builder uses periodic BuildKit garbage collection with a 4 GB target. If only the legacy witchup-hub-builds builder exists, the build reuses it. Shared Docker caches stay untouched. Use a unique wumode: tag. Save the build command, Git revision, image ID, tag and run ID with the delivery record. Stream the image with docker save over the existing SSH transfer to avoid a second copy.

For an authorized release run `IMAGE=wumode:$(git rev-parse --short HEAD) sh deploy/pi/build.sh ./your-delivery-command`. The command runs from the repository root with IMAGE, EXPECTED_ID, REVISION and RUN_ID exported. It must synchronously transfer the image, activate it and verify service health before returning. Without a command the build never deploys.

The build automatically removes its local smoke container and release tag on success, failure and cancellation. The next build retries interrupted runs using local records in ~/.wumode/hub-builds, and still reads leftover ~/.witchup/hub-builds records, skipping live processes and referenced images. It never cleans up the Pi. No manual Docker removal or scheduled job is needed. Rebuild an older application from a clean checkout of its recorded commit using the matching build instructions. Restore database backups separately.

## Select optional integrations

The base compose.yaml needs no GitHub files. Public repository reads remain available. Periodic PR imports default to off. Copy only the needed overlays beside the base file in the private deployment directory. Set COMPOSE_FILE consistently for startup, upgrades, verification and rollback. Linux examples follow.

* Use `export COMPOSE_FILE=compose.yaml` for the base.
* Add `:compose.github.yaml` for the GitHub App. Provide the protected App JSON described below at `$PI_ROOT/secrets/github-app.json`.
* Add `:compose.memory.yaml` alongside the App for Memory. Set WUMODE_MEMORY_REPOSITORY_ID to an explicitly selected numeric repository and WUMODE_MEMORY_BRANCH to its branch. Missing values fail Compose validation.
* Independently add `:compose.webhook.yaml` for the signed relay with `$PI_ROOT/secrets/github-webhook` (at least 32 bytes after trimming).

Mount individual files readable only by the service UID 65534 and authorized administrators. The overlays refuse to create absent host files. Do not put keys in environment variables or print expanded configuration. Recreate Core after replacing a bound file. For all three options, run the following preflight before starting Core.

```sh
export COMPOSE_FILE=compose.yaml:compose.github.yaml:compose.memory.yaml:compose.webhook.yaml
docker compose config --quiet
docker compose run --rm --no-deps --pull never core integration-config
```

The same command on the base reports disabled options. Each configured integration is checked independently. Invalid options return a nonzero exit and block startup. Remove an unwanted overlay or correct the affected input. The preflight makes no network calls. It does not prove installation permissions, webhook forwarding, scheduler progress or snapshot availability.

After startup, verify the intended repository via Owner lookup and check the latest provider evidence separately. For Memory, run `docker compose exec -T core /core memory-status` and compare the target with the published commit and phase. A fresh source needs an authorized initial sync before reads work. Verify an allowed read and rejection after revocation in an isolated workspace. A healthy Core alone proves neither check. When disabling Memory remove its overlay before removing the GitHub App. Preserve the existing database and grants.

## Prepare a fresh host

Use Linux and Compose v2. New installs use Compose project `wumode-pi`, database `wumode`, and release path `/opt/wumode`. Existing `witchup-pi`, `witchup`, `/opt/witchup` and `/etc/witchup` stay readable until the operator migrate in [MIGRATE.md](MIGRATE.md). The current Pi 4 uses microSD by Owner decision. Check `findmnt -T "$PI_ROOT"` and the underlying device before startup. Keep PostgreSQL durability enabled and verify [daily encrypted backups](RECOVERY.md). If moving data to an external drive, require its mount before Docker starts. Never create an empty replacement when an expected volume is missing. Use a new directory outside the checkout for each environment. Use the root compose.yaml only for development. Do not mount its data, secrets or .env into this stack.

Set IMAGE, PI_ROOT (absolute), PI_WORKSPACE (UUID matching the intended workspace), PI_ORIGIN (for example https://device.example.ts.net:9443) and PI_TAILSCALE_USER_ID (the verified decimal UserID from the owner device in tailscale status --json). Keep the environment file outside Git. Set up these paths under PI_ROOT with restricted parent traversal.

* postgres/ is an empty data directory owned by uid 70, mode 0700. Existing databases require a verified restore or migration plan.
* admin is a random database admin password file readable only by uid 70. The app gets no admin secret. PostgreSQL uses peer authentication over a private socket volume, accepts no TCP, and maps uid 65534 to the non-superuser nobody. Never share the socket volume or Docker access with other services.
* secrets/device/ must be a dedicated 0700 directory owned by uid 65534 with exactly two independent random 32-byte binary files, verifier.key and signing.key (0400, uid 65534). Preserve them across restarts. Never mount the recovery key or import a Windows verifier. Reissue project-scoped grants in the owner UI.
* tls/cert.pem and tls/key.pem are a matching certificate chain and private key for the Tailscale DNS name, readable by Core uid 65534. Restrict key access and renew the certificate before expiry, then restart Core.

From this directory, with those six non-secret variables exported, use:

```sh
docker compose config -q
docker compose up -d --wait db
docker compose run --rm --no-deps core migrate
# Only for an unenrolled owner after verifying the workspace and import
docker compose run --rm --no-deps core bootstrap-owner </dev/null
docker compose up -d --wait core
docker compose exec -T core /core healthcheck
```

### Imported tasks and remote CLI

Imported contexts stay immutable in legacy_records. A remote context request builds the current requirements from the ticket, ancestry, published versions and dependency results, even for a ticket never opened before export. The response carries live state, row_version, assigned_to_caller and the caller's active execution_id separately. Read it again after claim and start. A detached run that was in progress at export requires a new claim and start. A real block is preserved.

POST /remote/v1/complete (CLI complete) requires execution:complete, ticket_id, request_id, row_version, snapshot_id, execution_id, summary and an evidence object keyed by acceptance criterion ID. Only general leaf tickets with the work_completed gate and satisfied dependencies are eligible. Supply nonblank evidence for every required criterion. Retry the identical request after an uncertain response. A changed snapshot requires a fresh context review. This endpoint cannot confer owner acceptance or merge code.

### Owner board and installation

After automatic Tailscale sign-in at `/owner/`, choose Open board (`/app/#board`), Open calendar or Install WuMode (`/app/#install`). Use the install button in a supported browser. Safari users can use Share → Add to Home Screen. The app identity stays /app/. Both /app/ and /app/#board open the board. Use /app/#calendar for the calendar and its offline drafts. The board requires network access. Only the public shell is cached.

Leave PI_PROJECT unset for a fresh workspace. Open Projects and create the first project after signing in. The oldest active project becomes the default. To pin an existing active project, set PI_PROJECT to its UUID and recreate Core. The owner can browse active projects in the authorized workspace, search tickets, inspect parent and child relationships and add a title to the selected project's To do column. Imported metadata is read from the immutable archive and state from ticket_work. Captures are new work with a UUID, without an assigned agent or historical ticket number. This interface does not expose agent actions or acceptance decisions.

The private owner session API returns JSON arrays from GET /app/board (ID, Name) and GET /app/board/{project UUID} (ID, Parent, Key, Title, State, Description, Assignee, Historical, Archived, Tags, Priority, Attention, Reason, Progress, Summary, Criteria, Commit, Evidence, Version, Editable). Append /{ticket UUID} to narrow the response to one project ticket and include its recorded evidence. Otherwise Evidence is empty. Imported summaries and previous assignments describe history. They do not prove current acceptance. POST /app/board requires the same origin, session cookie, X-CSRF-Token and application/json with ID (fresh UUID), Project (UUID), Title (1–200 characters). After an uncertain save, check the project for the same ID and title before retrying with the same body. Matching retries return 204. Conflicting reuse returns 409. Never enable writes during read-only rehearsal. Migration 00017 refuses downgrade with captures present. Retain the schema when rolling back the binary and reconcile all new writes before restoring any older backup.

Migrations run explicitly against the selected database. Before upgrades take a verified backup and stop writers. Import or provision the authorized workspace and owner separately before enrollment. Do not run bootstrap against an unverified target. A healthy endpoint checks connectivity, not completed data import.

## Tailnet only

The Pi profile requires a single numeric Tailscale user ID. On a new deployment bootstrap-owner creates the required database binding with a discarded random secret. On upgrades retain the existing row. Its old password cannot be used in this mode. Check the owner ID on a trusted device before changing it. Keep the unprivileged container user, read-only socket directory and host networking. Do not grant the service account Tailscale operator rights.

Core terminates HTTPS on the origin port bound to Linux tailscale0. Reserve that port in the tailnet policy. Remove only the previous Witchup TCP forwarding rule after checking its target, for example `tailscale serve --tcp=9443 off` for the old 127.0.0.1:29457 target. Never enable Funnel for WuMode. The loopback health listener cannot serve the owner UI. Keep certificate renewal in place.

Core uses the local tailscaled WhoIs API on each browser request. Only an untagged node with the configured owner ID and matching peer address can sign in. Browser requests need the same identity even with a valid cookie. Opening the app renews the browser session automatically. Ending a session clears it but cannot revoke a device. Remove a lost device in Tailscale. CLI grants and feed credentials remain independent.

Verify `ss -ltn` shows the private port on %tailscale0. From the owner device open /app/#board and /owner/ in a clean browser and reload. Check the password endpoint is unavailable and that a different identity cannot use the owner UI. Check CLI status separately. If identity validation fails check tailscaled, the local socket, the configured ID, device tags and certificate. Keep the listener private during recovery.

Stop this stack with `docker compose down`, retaining the SSD and volumes. Before new writes, revert to the verified previous image and matching backup if needed. After new writes freeze both sides and reconcile the delta before any rollback. Never enable two production writers.


### Owner edits on schema 18

POST /app/board/edit accepts the same owner protections as capture. Submit ID, Project, Request (fresh UUID), Version from the board, Title, Description, Priority and Tags. Only unassigned, unstarted, unarchived todo/backlog leaves with no closed or archived ancestor qualify. The command keeps acceptance criteria, project, hierarchy and state unchanged. A matching replay returns the original 204. Reusing the request ID for different content or submitting an outdated version returns 409. Refresh before editing again.

A committed owner command receipt binds the new context snapshot. The board and CLI resolve that ticket against current published context. Neither imported records nor original capture IDs/titles are rewritten. There is no schema change. Before reverting to a binary without edit support, suspend execution and editing. Older readers cannot resolve the new snapshots for imported tickets. Retain all data and restore a compatible reader before resuming.
## Delivery sync and release readback

For a private network, set WUMODE_SYNC_PROJECT to a single explicitly authorized project UUID after checking the binding and read-only source results. Leave it empty to disable periodic writes. The service retries incomplete events and checks updated GitHub pulls every five minutes with a ten-minute overlap. Each cycle takes up to 20 due inbox events in due-time order. Failed or unmapped events remain pending and are deferred for five minutes. The project overview shows the deferred subset. An inbox failure does not stop independent imports or the subsequent scan. The scan cursor advances only when every listed merge was imported and listing finished. A failed scan retains the previous cursor for replay. New bindings start at connection time. Import older links explicitly. No public listener is required. Public GitHub reads need no secret. A private installation may mount a protected, read-only JSON file identified by WUMODE_GITHUB_APP_FILE (ClientID, Installation, Repositories as a numeric ID list, Key as PEM). Use id:NUMBER in the binding form for an authorized private repository.

An existing trusted private relay may forward the original pull_request bytes and the GitHub delivery, event and signature headers to POST /hooks/github. Configure WUMODE_GITHUB_WEBHOOK_SECRET_FILE with a protected mounted secret of at least 32 bytes. Keep TLS, host and tailnet checks. Without this file the endpoint refuses events. Do not expose the private app to the Internet. Unmapped or ambiguous deliveries remain isolated. If mismatches occur, disable polling and event forwarding before reconciliation.

build.sh stamps the Git revision, verifies image architecture and user and starts a network-isolated candidate. The smoke check is not a production health check. After transfer, export IMAGE, REVISION and EXPECTED_ID from the verified build and run bash release.sh inspect. Keep private deployment settings in the existing .env alongside Compose. Verify backups, stop writes, migrate against the selected database and retain the prior image. With release authorization run bash release.sh activate. It checks the backup, starts only Core, checks runtime settings, health and image identity, then persists IMAGE and reads it back. If activation fails, check the selected image and freeze writes before reconciling changes. Never start a second production writer.

### Approved batch adapter

Install release-driver.sh as a trusted executable outside the release checkout, with a private driver.conf next to it. Configure ENVIRONMENT, HOST (a dedicated SSH alias with pinned host key), DEPLOY_DIR, PI_ROOT and RESOURCE_URL (HTTPS Hub HTML). The adapter updates an existing initialized Pi stack. A missing stack requires provisioning first. Use a unique wumode: tag. Keep the runner directory private, with room for an image archive. Review and remove the per-revision tar and digest after reconciliation. Test with bash deploy/pi/test-release.sh, which uses a fake Docker CLI. See api/delivery.zh-CN.md for the one-shot invocation contract.
