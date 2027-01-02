# Core HTTP contract

WuMode writes `WUMODE_*` environment variables, `WuMode-Version`, `X-WuMode-*` and `wumode-core://`.

[Headless business capabilities](capabilities.md) documents the read-only Agent query,
caller and target checks, availability reasons and Web coverage test.

[Delivery events, release approvals and completion gates](delivery.zh-CN.md) cover migration 49 and the CLI and board contracts.

See [Headless v2 business access](business-access.md) for owner authorization, conversion, pickup and revocation.

See [device consent](device-consent.md) for the Windows connect flow,
cross-project grants, Vault sync trust and Memory read validation.

## Project Vault via wumode manage

Device sync includes request.session (Hub collaboration session UUID)
for agent orders, taken from the authenticated dispatch record even on
redelivery. Owner orders omit this field. Never infer a reusable session
from the actor, device or run ID. A session identifier grants no authority.

The explicit vault:manage grant enables vault_status for project devices
and the calling session's proposals, runs and events. Use a request_id for
each command and preserve it on retry. vault_pair takes a fresh object_id
and task.Device. Only the authenticated owner can POST approve_request or
deny_request to /app/board/vault with Request, Project and Device within
five minutes. The pairing code stays with the owner. Native approval
remains mandatory under the device policy.

vault_dispatch uses a fresh run object_id, ticket_id and task with Device,
File and Prompt. Only the existing Codex read action is offered. vault_control
takes that run ID and source pause, resume or stop. A control receipt records
intent. Read vault_status for device events. Offline, stopped, finished
and ticket acceptance are independent. No file contents are returned.
Both history surfaces compute state at read time. A queued or requested run
past its server deadline reads as expired even without a new dispatch.
recorded_state preserves storage state. observation distinguishes expired_unsent,
unconfirmed (offered without device acknowledgement), approval_expired and
observation_lost (offline or revoked during a nonterminal run).
An expired offer or missing heartbeat cannot prove local termination.
Migration 48 adds optional positive `sequence` per execution. Keep it
monotonic across reconnects and reuse it with the event ID on retries.
Once sequenced events arrive, unsequenced observations are history only.
Older clients use device seconds. A same-second pause/run reversal without
a matching pending control retains the confirmed state and sets
`order_uncertain` until a clear update. An older event cannot clear a
control. Timeline `disposition` records legacy, applied, ambiguous, late
or terminal (reported after terminal state). Conflicting reuse of an
event ID fails. Sequence ordering cannot resolve clock drift in legacy
clients. Downgrade refuses to discard recorded ordering decisions.
Migration 42 refuses rollback with agent runs to preserve session ownership.

## Project calendar over wumode manage

Use kind `calendar` with optional item `object_id` and a fresh request_id
for project-only rows including archived entries and local-preview delivery
states. Requires calendar:read. Mutations require separate calendar:write,
stable request_id for retries, item object_id and current row_version after creation.
For create_entry/edit_entry send task with Kind, Title, Zone, Start, optional
End, AllDay and Recurrence. Use RFC3339 Z as a civil time container and
an explicit IANA Zone. cancel_entry archives the item.
create_reminder takes task.Due as an RFC3339 instant and Occurrence for
a materialized recurring slot. edit_reminder and cancel_reminder require
task.Reminder and JobVersion from the pending job. Replacement atomically
retires the old job (dead) and returns a new reminder ID. Preview delivery
uses three attempts within 24 hours. No external notification is implied.

[OpenAPI](openapi.json) describes the health endpoints, the project name preview and reusable v1 error and conditional-write components. The request URI selects the API version. A different version returns HTTP 404 with `UNSUPPORTED_API_VERSION` in the standard error envelope. Clients can report this error without retrying.

Regenerate the checked-in Go client with `go generate ./internal/coreclient`. Run `go test ./...` to exercise the generated client against the live handler, including storage failure and unknown versions.

The legacy write fixture in [compat/project-update.json](compat/project-update.json) exercises the real legacy API with isolated SQLite. The source test is archived at `9a44915d396a65cb0e0f7b1fd0bbadae5da4356f:apps/api/test/core-v2-contract.test.ts`. The fixture records response status, error body, ETag and persisted effects for missing preconditions, successful writes, replay, key reuse and stale updates. Run `go test ./internal/core -run TestProjectUpdateFixture` to replay the same cases against the Go handler.

Health responses are plain status objects. The error and conditional-write components are for migrated business operations. By default, project writes return 401. For an isolated loopback test, supply a fresh random process-only `WUMODE_CORE_FIXTURE_TOKEN` to the development binary and use it as a bearer token. Never reuse installed credentials. The fixture identity expires after one hour and can only rename the empty in-memory project `00000000-0000-4000-8000-000000000001` via `PATCH /api/v1/projects/{id}`. Its initial name is Original and its first ETag is `"project-00000000-0000-4000-8000-000000000001-v1"`. Send only the name property, a UUID Idempotency-Key and the quoted If-Match value. Restarting discards the project and replay records. Other project fields, durable storage and live login remain outside this preview.

## Authorization primitives

Project handlers resolve the workspace, project, operation scope, and any target session on the server before calling the authority policy. The credential verifier supplies the current identity and grant state. Audit records capture the decision and actor without credential material. The policy tests use test identities. Browser login, secure credential storage, and production audit persistence are later integration work.

## Board domain fixture

The Go project aggregate keeps classification and ticket hierarchy changes together with their events. Guarded moves preserve inherited classifications and reject cycles. Archiving hides branches while preserving their records. Capturing an Idea stores the note; an explicit conversion creates its linked ticket.

The Go and legacy SQLite tests replay the same [board hierarchy fixture](compat/board-hierarchy.json). The aggregate is process-local and intended for the M1 port. The production persistence and HTTP entry points are integrated with subsequent acceptance work.

## Versioned project context

Instructions and Specs publish immutable revisions with an explicit current pointer. Draft edits leave the published revision intact. Imported Specs keep the original text and source Reference snapshot. Reference links are scoped to the project, and URL References require a hostname. Archiving a Spec checks for unfinished tickets linked to it within the same project transaction. Decisions retain their per-ticket history.

Tool manifests store pinned source, version, checksum, and adapter metadata. Credential-bearing tool URLs are rejected and credentials stay outside the manifest. The [publication fixture](compat/versioned-requirements.json) runs against both Go and legacy SQLite.

## Execution context and evidence

The Go context ledger captures canonical snapshots of resolved requirements and repository configuration. Starting an execution or acknowledging a new snapshot binds it to the assigned session and the reported checkout base SHA. Submission checks compare both the snapshot and the latest acknowledgement with the current context. Existing snapshots and acknowledgement history remain readable.

Go and the legacy canonical encoder verify the same [context digest fixture](compat/execution-context.json). Evidence ports distinguish agent reports, local tests, Owner confirmations, and legacy records from observations obtained through server-bound verification adapters. The ledger is process-local. HTTP execution routes, durable persistence, and provider verification are subsequent integration work.

## Ownership and execution lifecycle

The Go board records the primary assignment and linked sessions separately.
Claims compare the ticket version and assignment epoch before writing. Linked
sessions can run in separate workspaces, but each execution stays bound to its
own session. Progress, blocking, resuming, stopping, and handoff leave a recorded
execution history. Ending a session releases its runs and cannot accept a result.

Completion stops any remaining runs on that ticket and releases their workspaces.
The other sessions remain available. A handoff records `handed_off`.
Each submission allows up to 4,096 entries per collection and 1 MiB of text in total.
Result submission checks the current acknowledged snapshot and exact workspace
baseline before storing an immutable completion. Human acceptance and merge
gates require evidence from separately bound server checks. Completing a leaf
leaves its parent open for explicit owner acceptance.

## Acceptance and delivery history

Starting a child moves its ancestors into the progress column. A claim alone
leaves them unchanged. Once all effective children finish, the parent awaits
owner acceptance. A cancelled or archived subtree contributes no work.
The [shared parent fixture](compat/parent-acceptance.json) records the legacy
To Do column and Core's In Progress column separately. Core follows revision 1
of the published WuMode Spec 父卡自动进入进行中与用户验收
(`64832bf6-af39-4e58-a1d5-138484f55ffa`, revision 1, story 23). Invalidation
records the reason and returns accepted ancestors to In Progress. Starting a
child preserves an existing parent block until it is explicitly resolved.

Closure checks the current parent snapshot, criteria, descendant signature
and applicable merge evidence. For completed general work, a later revision
of an existing publication or a first repository binding can be reconciled.
The same ticket definition, dependency results, specification IDs and existing
target are still required. Execution snapshots remain strict. A fresh preview
binds the current context to the decision. Owner rejection reopens the current
leaf and invalidates ancestor closures. Previous decisions remain readable by ID.

An owner can remove a parent merge requirement (ticket.merge_requirement_removed).
This policy change preserves child gates, revocations and the need for explicit
acceptance. The compatibility API uses ticket PATCH. The Go board exposes
RemoveParentMergeRequirement in process only. Neither grants authority to
override a blocker or delegate an owner decision.

ClosurePreview.Diagnostics and the compatibility API's parent assessment
child_blockers identify a ticket, key, state, reason, explanation and suggested
action. The CLI assessment command returns the API response including
remaining_gates. The [reason list](compat/closure-reasons.json) defines priority
for multiple findings on one ticket, highest first. A read uses one snapshot.
A later closure rechecks current evidence and can reject a stale preview.
A dependency identifies either a leaf completion or a valid parent closure.

The process-local board records reports separately from owner confirmations.
The delivery view matches the execution and commit, and checks repository,
configuration revision and branch for integration. Review, integration,
deployment and runtime observations remain independent.

Snapshot-based integration confirmations require the execution's acknowledged
snapshot and pinned repository, branch and configuration revision. For a completed
result, an owner can instead record a separate manual decision by explicitly
supplying the exact commit and current repository tuple. This decision cannot
transfer a Git receipt to another target. Revocation suppresses the previous
verification and leaves only a matching report or an unknown state. A closed
parent must be reopened before moving, reclassifying or archiving it.

Missing delivery evidence reads as `unknown`. An owner records a revert as an integration
revocation (`revoked`) with a reason. This flags the result
as `review_required` and preserves its history. No live provider polling,
deployment, production data changes or new HTTP routes are involved.

## Retrospectives and improvements (WU-014)

The owner workspace command with Action `retro` accepts optional `TicketID`
and `RetroKind` (success, failure or comparison). A project report can start
without a ticket. A later revision may bind it to one ticket in that project.
The binding belongs to the report ID across revisions. It cannot change, and
two reports cannot claim the same ticket. A stale revision or conflicting
binding returns 409. Refresh workspace activity and open the existing report
for that ticket without overwriting a local draft.

The owner-only GET `/app/board/workspace/retrospectives` lists report revisions for active projects in the workspace. Append `/{project UUID}` to restrict the result. The list includes the original ticket UUID as `ticket` and its display key as `key`. No client-side filtering grants access.

Activity reports expose `ticket_id`, `kind` and `runs`. Group by report ID and
use the highest revision for ticket lookup. Older unbound versions stay
unbound. Each run captures the execution, context snapshot, state, result,
merge references and evidence available at save time. The original ticket
and any approved follow-up tickets have independent roles.

The [shared retrospective fixture](compat/retrospective.json) exercises the legacy
SQLite service and the process-local Go board. A retrospective keeps its source
scope, versioned evidence and author history, even when it yields no proposals.
A receipt alone can close a retrospective. Unlike the legacy API, Go requires
a nonblank body on the cited revision before it can support a proposal.
The caller supplies authenticated actors, verifies planning grants and resolves
authoritative document and repository versions. Owner review applies to a
specific proposal revision. For improvements, the owner confirms the full
action including placement and acceptance criteria. A planning session can
then create only that approved action. The server must use
`RecordOwnerDecision` only for authenticated owner decisions. Ordinary
decisions cannot authorize a retrospective, even with the same author ID.

Owner record commands accept optional AppliesTo on a candidate and TargetKind
(Charter, Instructions, Skill, Spec, Memory, Project or Ticket) and TargetRef
on approval. They are recorded as text in the immutable revision. Ticket
references resolve only within this project. A deferred candidate can later
be approved or rejected. The action references an existing project ticket.
An implemented revision cites a change version in Note and the expected
improvement in Body. It remains unverified until a subsequent observation
(effective, unchanged, regressed or unknown) identifies a separate project
ticket in Note and records evidence in Body. These revisions share the
proposal ID and never reopen the original report.

An approved follow-up creates an ordinary Todo ticket. Its action key makes
identical retries safe. The ticket retains the approval link and its initial
acceptance criteria through execution. Server adapters must persist the approved
definition and use `Project.Improvement(ticketID)` to populate
`Content.Ticket.Definition`, taking editable description and dependencies from
the current ticket. Recording implementation requires
matching completion or closure evidence, or a current published original.
A repository report alone leaves verification pending. No new HTTP routes,
persistent storage or production writes are included.

## Home capture recovery

Home rechecks the project list before writing. If a target disappears, a nonempty title remains unassigned until the owner selects a valid project. A pending request stays bound to its original ID, project and title across reloads when session storage is available. Check only never sends a write. Stopping retries requires confirmation and preserves the title for explicit reassignment. It cannot undo a write already accepted.

## Browser session drafts

Signing out from Account prompts only when the current session has a detected draft or pending retry. Cancel keeps the session and drafts. Account checks this tab and shared calendar storage, and waits up to 250 ms for other live WuMode tabs via BroadcastChannel. Sleeping or disconnected tabs may miss this check. A denied save alone does not prove expiry. Confirmed expiry and revocation clear matching drafts and recent visits without prompting when detected. Browser storage restrictions can prevent detection and removal. Session keys isolate other sessions. The PWA migrates the former shared calendar draft only when its session matches.

## Attachments, drafts and recovery (WU-015, CORE-05)

Use the authenticated workspace and the server's project binding for each
operation. The server checks and audits the request, supplies fresh identities
through `Access.Current`, and serializes project writes with archive and grant
changes. Only the owner can upload or read original images. A project reader
can read Reference metadata. A planner can link an attachment in that project
or a relative path covered by a live project or session grant. The native
adapter records the check time and, for an available file, its size and
modification time under an opened directory root. It never grants a
directory based on a client path.

The [native draft fixture](compat/private-drafts.json) comes from the desktop
writer. The private file adapter uses a trusted, owner-specific profile
directory with one writer. It refuses to overwrite an unreadable or differently
owned store. Unknown Apply outcomes retain only the operation descriptor and
preview. Pending commands remain inert after reopening. Drafts are excluded
from logical exports.

The [schema-2 fixture](compat/recovery.json) was exported from an isolated
legacy SQLite workspace with one project and one PNG. The 54 collections,
15 records and original bytes are checked by Go and the SQLite restore test.
A snapshot adapter must supply the credential-free, project-filtered projection,
including only relevant history. Go verifies the manifest, original bytes and
metadata, binds Apply to the preview digest and rechecks authorization.
The target must atomically recheck emptiness and record its replay receipt.
Markdown is a project-only reading copy.

### Verification and boundaries

Run `go test ./...` for the Go contracts and restart tests. After `npm ci --ignore-scripts`, set `WUMODE_LEGACY_PARITY=1` and run
`go test -count=1 ./internal/core/recovery` to exercise the strict legacy
graph, Markdown renderer and Sharp decoder through the isolated Node adapter.
Set `WUMODE_TEST_EXPORT=1` and `WUMODE_TEST_POSTGRES` to a disposable database and run `go test -count=1 ./cmd/legacy-import` for the SQLite import.

The M1 memory target exposes the unchanged source through `History` and a
separate inactive workspace view through `Restored`. Import retains the target
owner, restores the source locale, unbinds sessions, stops executions, blocks
interrupted tickets, expires unanswered provider requests and requires
reconciliation for uncertain deliveries. Neither view starts a runtime.
The preview and report use schema 2 and can round-trip in recovery drafts.
An unavailable Node runtime or missing dependency produces an adapter error
separate from invalid input. The bridge limits output and environment access.
Production persistence, HTTP wiring,
real device recovery and cutover remain outside this check. No WU-015
acceptance criteria were waived. Revert this change to remove the contracts.

## Owner browser sessions (WU-029, ID-01 and OPS-03)

This opt-in Core mode serves a private browser interface at `/owner/` and
the existing v1 health endpoints. It never mounts the calendar fixture or
agent preview. The installed compatibility application and its credentials
remain separate. Device grants and remote CLI belong to later M4 tickets.

### Provisioning

1. Stop writers, back up PostgreSQL and apply migrations through 00009. Use
   a restricted database role and protected connection configuration. Set
   WUMODE_OWNER_DATABASE to a PostgreSQL connection descriptor, preferably
   using a protected passfile or peer authentication. Set WUMODE_OWNER_WORKSPACE
   to the intended workspace UUID. Confirm the workspace before enrollment.
2. Run `core bootstrap-owner` offline with a new owner passphrase on redirected
   standard input from a protected source. Interactive terminal input is refused.
   Never put a password in arguments, environment variables, URLs or shell
   history. Use one UTF-8 line, at least 15 characters and at most 1024 bytes.
   Enrollment creates a missing workspace and owner, or enrolls the existing
   owner. It fails on repeat and never promotes an agent. The database holds
   a 32-byte random salt and a PBKDF2-HMAC-SHA256 verifier (600000 iterations).
3. Configure WUMODE_OWNER_ORIGIN as one canonical HTTPS origin without a
   trailing slash or default port. WUMODE_CORE_ADDR remains a loopback
   listener. For direct TLS supply WUMODE_OWNER_CERT and WUMODE_OWNER_KEY
   as paths to protected certificate and key files. Alternatively specify
   WUMODE_OWNER_PROXY as the exact loopback peer IP of a local TLS terminator.
   In proxy mode isolate the listener from other clients. The proxy must
   preserve the public Host, strip inbound forwarding headers and set
   X-Forwarded-Proto to https and X-Forwarded-Host to the public host including
   its nondefault port. X-Forwarded-For is ignored. Never use a proxy's network
   identity to log in. Do not expose this service publicly.
4. Start Core with no arguments, open the configured origin at `/owner/` and
   sign in separately in each browser. Keep the fixture token and calendar
   database settings unset. Health readiness checks database connectivity.
   The owner interface has no automatic local login or web enrollment route.

### Private browser protocol

Responses use no-store. Only same-origin requests are supported. Mutations
require an exact Origin and application/json. Authorization headers cannot
substitute for cookies. Browser access continues until revocation. A session
check renews the browser cookie for 365 days. Migration 126 removes the
automatic 12-hour cutoff only from still-active sessions created with that
exact default. Other deadlines remain in force. The opaque
cookie is host-only, Secure, HttpOnly and SameSite=Strict with path /.
Only its SHA-256 digest is persisted. Each access checks current owner role,
expiry and revocation. The process allows six failed login attempts in a
one-minute window and limits concurrent password work to one.

| Method and path | Request | Success |
| --- | --- | --- |
| POST /owner/login | JSON password | 204 with a fresh session cookie |
| POST /owner/resume | Explicit same-origin request with verified Tailscale identity | 204 with a fresh session cookie after sign-out |
| GET /owner/sessions | Session cookie | 200 with current session ID, active sessions (id, created, expires) and a session-bound csrf value |
| POST /owner/revoke | Session cookie, X-CSRF-Token and JSON id | 204, invalidating the selected session and marking this browser signed out on self-revocation |

Invalid or expired credentials return 401. Origin, proxy or CSRF failures
return 403. An unavailable revocation target returns 404. Login throttling
returns 429. Database failures return 503. Session IDs are display handles.
Keep request bodies, cookies and CSRF values out of logs. Revocation records
the acting session and time in PostgreSQL.

### Verification and rollback

Run `go test -count=1 -v ./cmd/core` with WUMODE_TEST_POSTGRES set to a
disposable PostgreSQL 17 database with schema creation permissions. For two
separate Edge processes, install the locked Node dependencies and set
WUMODE_TEST_OWNER_BROWSER to 1. The test trusts only its ephemeral test
setup by using isolated contexts with certificate checks disabled for the
loopback test server. It checks en-GB desktop and zh-CN mobile dimensions,
independent revocation and logout. This does not certify physical devices,
Tailscale Serve or a deployed certificate.

For rollback stop the service, remove remote routing and restore the matching
pre-upgrade database and binary. Migration 00009 Down deletes credentials and
session history while preserving workspace and actor records. Revoke restored
sessions before reopening access after a database restore. Do not direct
remote traffic to a preview server.

## Device grants (WU-031, ID-03)

Apply migration 00011 after 00010. On Linux set WUMODE_DEVICE_KEYS to the protected
[service key directory](../internal/adapters/secretfiles/README.md). An invalid
configured directory prevents startup. Without keys, issuance is disabled and
existing grants can still be revoked. No default or Windows server key is used.

These POST routes require the HTTPS owner origin, owner session cookie, JSON
and session-bound X-CSRF-Token. Bearer credentials cannot call them.

| Route | Request | Success |
| --- | --- | --- |
| /owner/grants | project_id, session_id, scopes array, expires_at (future RFC 3339) or explicit codex_device mode | 201 with public id and one-time token |
| /owner/grants/revoke | id of a grant | 204 |
| /owner/devices/revoke | id of a registered execution device | 204 for all instances on that device |

Use an existing live agent session. Its immutable binding determines the device
and instance. Copy the secret directly to protected client storage. Never log
the response. Only the keyed verifier is stored. Replace a lost token by
revoking its grant and issuing another. If delivery is uncertain, check the
grant records before retrying. Unknown targets return 404, invalid requests
400, missing authentication 401, invalid origin or CSRF 403 and unavailable
storage or keys 503.

For v1 `history`, an empty selector returns only project metadata. Use
`{"history_page":"candidates"}` for open tasks in board order with dependency
keys, or `{"history_page":"export"}` for the explicit project audit including
sessions. To page the explicit audit add `task: {"limit":50}` (1–100 rows)
and then pass the returned next_cursor as task.cursor with the same limit.
Append like-named arrays in order until the cursor is empty. Restart on a
changed snapshot (400). For frequent reads, prefer indexed session and
revision pages because the explicit audit builds the full snapshot. A ticket or
object lookup excludes unrelated sessions. To compare a draft with a publication
send `{"history_page":"document","object_id":"UUID","exact_revision":1}`.
The context has project UUID and zero or one row in each of documents and
revisions. Without exact_revision the published pointer is used. A missing
revision never substitutes another one. Use the existing index and revisions
pages for revision history. History requests allow up to 2 MiB.
For manage kind capabilities, optionally supply `task.operations` as a list
of 1–100 operation names. The response omits unrequested and unknown names.
Use the normal authorization check on every call.

### Read-only ticket queries

On the authenticated v1 history endpoint, use a task object with
`history_page: "tickets"`. Supported filters are state, parent_id, query
(literal title or key substring), titles (1–100 exact titles), and limit
(1–100, default 50). Project, items and next_cursor identify a page in UUID
order. Continue with the same filters and cursor until next_cursor is empty.
A stale or mismatched cursor requires refreshing that view. No bodies or
unrelated records are returned. Use `document_sources` with
`task: {"hub_only":true,"query":"Exact title"}` to check a document title
or alias without listing Git or Memory.

Capability `board.history_delta` adds a baseline and digest on the final
tickets page. For an incremental read keep the same session, grant, scopes,
filters and page size. Include the last baseline and optionally its digest
in task on **every** page. Upsert items and delete removed UUIDs on a
temporary copy in UUID order. Only replace the old view after the last page
and digest check. For the digest decode each item into a Go map[string]any,
encode with encoding/json.Marshal, hash with SHA-256, concatenate raw hashes
in ascending UUID order, and SHA-256 the result as lowercase hex. No separators.
An unchanged result repeats the baseline with empty items and removed arrays.

Treat `reset:true` as a failed read of the indicated project and tickets
view for these filters. Discard partial results. A changed snapshot between
pages gives `view_changed`. Expiry, eviction, restart, identity changes,
or a digest mismatch give `invalid_baseline`. Only rebuild the same view
when requested. Invalid or expired cursors return HTTP 400. Prior grants
do not authorize reads after revocation. Each worker keeps at most 128
entries and 200,000 item fingerprints in each of two pools (continuations
and baselines) for 15 minutes. A larger view gives `view_capacity` and
requires narrower filters. Explicit history export remains independent.

[The v1 fixture](history-v1.json) pairs history selectors and task payloads
with HTTP statuses and context values. Supply project and native session in
the authenticated envelope. During replay replace the example baseline with
the live token after the first page. The CLI uses the identical JSON in
`cmd/wumode/testdata/history-v1.json`. Both repositories can test offline
without private credentials or a checkout of the other.

Run `go test -count=1 -v ./internal/adapters/postgres -run 'TestHistoryContractV1|TestDocumentReadStaysBounded'`
with WUMODE_TEST_POSTGRES set to an isolated PostgreSQL 17 test server.
The comparison uses the unfiltered audit operation from Hub 18af0753 (now
explicit export), the same frozen synthetic rows and the current scoped
read. Twenty alternating reads per arm after warmup. The gate requires
zero errors, one SQL round trip per read, at most two rows from keyed
document scans, no sort spills, no unrelated scans and unchanged selected
bytes after adding 1,000 unrelated documents. Reject p95 exceeding twice
the paired audit p95 plus 100 ms of runner jitter. Log p50, p95, relation
rows, blocks and response bytes. TestOwnerSessions exercises the actual
remote grants, writes, conflicts and duplicate receipts.

Pair Hub 088a8c34 and CLI 9252343 or their tested successors for the
planning replay. Compare against Hub 18af0753 and CLI d64f0cd. For rollback
restore the previous pair together. This read path has no database migration.
These measurements cover server behavior only. Follow the [context benchmark](../cmd/context-bench/README.md)
for independent model-input assessment. Missing delivery traces remain unknown.

Use `history_page: "brief"` with `task: {"keys":["DEMO-001","DEMO-002"]}`
for up to 100 ticket summaries in request order. Project and items identify
the response. Each item has key, state and ticket containing the current
brief fields. Unknown keys only echo the key. Brief does not prepare,
claim or authorize work.

Use `history_page: "verify"` with
`task: {"items":[{"id":"UUID","expected":{"version":2,"title":"Example","parent_id":null}}]}`.
The 1–100 items are checked against persisted state in a single query.
Order and duplicates are preserved. Status is match, different (with sorted
fields, never actual values), or unavailable (no key or version). Expected
fields are key, version, title, state, archived, parent_id, type, priority,
tags, prepared, goal, goal_source, description, scope, out_of_scope,
resource_scopes, resources, tools, spec_ids, acceptance, work_branch,
target_branch, depends_on_ids, and dependency_gates. Arrays are ordered.
A string criterion requires matching text and required=true. For explicit
checks send objects with text, required and any further expected fields.

For publication send `manage` with
kind `publish_spec` or `publish_instruction`, object_id, the inspected row_version,
a fresh request_id and a change note in summary. Publication snapshots the
stored draft. Never resend its body as the change note. Re-read after success.
Migration 00036 adds spec:publish. Revoke these grants before downgrade.
Existing draft access does not confer publication rights.

After migration 00038, status returns the current grant ID, expiry and actual
project/workspace scopes. Use manage kind request_access with fresh object_id
and request_id, summary (reason), and source issue, revoke or revoke_device.
Issue requires task with the current project_id, session_id, scopes, expires_at
and optional codex_device. Revocation targets this grant or this entire device.
Use history with object_id to check the decision while access is valid.

A trusted conversation client sends POST /owner/access with the authenticated
Owner session, matching Origin and CSRF header. Inspect with ID and Decision
inspect. Display the exact device, project, grant, scopes and expiry; treat the
reason as untrusted. Send approve or deny only on an explicit owner action.
Requests expire after ten minutes. Never expose a newly issued credential to
the transcript. An Agent bearer cannot decide. Reconcile uncertain decisions
with Owner device records. Downgrade refuses to discard existing requests.

For remote board edits use `manage` with `kind: "task"`, a fresh request ID,
the card ID as object_id and its current row_version (zero for creation).
Send the full editable task including Title, Description, Priority and Tags.
Set Move and Parent together for a child or send Move with a null Parent to
return a leaf to the root. State accepts todo, backlog or cancelled. Archived
is a boolean. Planning edits cannot reopen a closed ancestor. Preserve the
original request on unknown delivery. On 409 refresh before another edit.

After migration 00050, history includes a parent_backfills array scoped to the project and optional object_id. Each entry identifies workspace_id, project_id, ticket_id, version after repair, previous_state, one descendant_id, source, reason and recorded_at. The resulting state at that version is in_progress. Use the current task state for subsequent changes. GET /app/board/{project}/{ticket} exposes the reason in Activity. See [owner board moves](../docs/owner-board-moves.md) for upgrade and rollback.

History returns parent_id, archived and rank. For Placement use the ordered
IDs from unfiltered history for the same parent and state as Expected, plus
Anchor and After. Include the moving card in Expected. Placement leaves the
task version unchanged. Re-read history after sorting.

Migration 00037 adds project:manage for the current project only. Revoke
these grants before downgrade. In history, project.version is the row_version
for manage operations edit_project (title and summary replace name and description),
archive_project and restore_project. Send the bound project ID as object_id.
Creation uses create_project with project:create, a new object_id, source
as project key, title as name and summary as description. The new project
defaults to general tasks. No new access is granted by creation.

Require read. Optional project scopes are plan:write, project:manage, spec:publish, claim, execution:start,
execution:report, execution:complete, instruction:publish and review:write.
Only an explicit project:create grants workspace project creation. It gives
no access to other projects. Legacy scopes do not include personal calendars. See [business operations](business-operations.md) for the workspace decision and Agent commands.
Call Grants.Authorize with server-resolved operation and target IDs before
each operation including retries. Treat the returned identity as single-use.
Grant changes and authorization decisions require durable audit writes.
A revoked device cannot use any of its tokens. Revocation does not terminate
local processes or release existing work.

Down removes grant records and audit history. Preserve an encrypted backup
before migration, disable consumers before rollback and reissue credentials
after recovery. No credentials are imported from the legacy system.

## Windows remote client (WU-032 · ID-04)

Build the CLI from WuMode-Cli with `go build -o wumode.exe ./cmd/wumode`. Use a registered Codex
session with CODEX_THREAD_ID supplied by its host. No Windows service or
localhost bridge is used. Linux Core needs the HTTPS owner configuration,
device keys, migrations through 00035, a project-bound grant and a stored ticket
snapshot. Use a disposable project for initial verification.

1. Run `wumode config https://core.example PROJECT_UUID`. Optionally append a
   trusted PEM CA path for private TLS. Reconfiguration replaces this native
   session's profile and clears its login. Redirects are refused.
2. Pipe the newly issued grant from a protected source into `wumode login`
   on stdin. The command verifies access before saving a DPAPI profile in
   the current Windows user's configuration directory. The default grant
   remains limited to one conversation.
   Never put a token in arguments, environment variables or shell history.
3. Use `wumode status` to recheck authorization. The remaining commands read
   one JSON object on stdin. All UUIDs are strings. Read context before writes.

| Command | Input | Result |
| --- | --- | --- |
| context | ticket_id | Latest stored snapshot, state and row_version |
| claim | ticket_id, snapshot_id, row_version, request_id | Updated version, ownership only |
| start | Same fields with a fresh request_id, plus a nonempty workspace_report object | Active execution_id and new version |
| report | Same versioned fields with a fresh request_id, execution_id and summary | Progress on the active execution only |

The client adds project_id and native_id. POST /remote/v1/{command} uses
JSON up to 4096 bytes (2 MiB for `manage` and `history`, 256 KiB for `complete`, including native and project metadata),
matching Origin, bearer authorization without cookies
and WuMode-Version 1 in both directions. Login calls status. Expect 200,
400 for malformed input, 413 for a declared body above the limit, 401 for unavailable credentials, 403 for denied
scope or session, 404 for hidden/missing resources, 409 for conflicting
writes, 426 for version mismatch and 503 for unavailable storage. On uncertain
delivery repeat the **same request_id and payload**. Refresh context before
a new attempt after a conflict. Progress is immutable and does not complete work.
Rollback disables these clients and drops remote_progress. Back up first.
Mac credential storage and physical Raspberry Pi validation remain unverified.

On Windows with Linux Docker containers and postgres:17-alpine available,
set WUMODE_TEST_REMOTE=1 and WUMODE_TEST_HUB_ROOT to this checkout, then run `go test -count=1 -v ./cmd/wumode` in WuMode-Cli.
The harness uses an ephemeral Linux Core and socket-only PostgreSQL,
exposes HTTPS only on a random loopback port and uses a temporary Windows profile.

## On-demand Codex checks and managed Skill (WU-033)

Run `wumode doctor` on Windows. The client calls the local codex.exe with
fixed version and login status arguments. It never prints login output.
The WuMode grant is independently checked with remote status when a profile
exists. An unverified response can indicate either lost access or connectivity.
No Core-side Codex executable, background task or model credential is needed.

Vault runs `wumode skill sync` using the installed Windows CLI until Desktop
adopts the WuMode binary. Source builds from WuMode-Cli use `wumode skill sync`.
The CLI embeds WuMode-Cli `cmd/wumode/SKILL.md` and `cmd/wumode/skills/*/*.md`.
Full sync writes the base and five independent modules under ~/.agents/skills.
Hosts may use each SKILL.md or load its adjacent guide.md only when needed. Run
`wumode skill list` on the installed PATH client, or `wumode skill list` from a
source build, for relative path, bundled SHA-256 and local status.
Supply an exact directory name to list, install, update or sync only that
entry. Unknown contents are preserved. Sync can stop after installing some
files, so check the inventory and reconcile protected files before retrying.
When shipping a new revision, recognize only reviewed prior file hashes.
Sync then moves recognized wumode-remote and wumode-codex originals to
previous-*.bak beside each original. Review unknown variants manually.
Restore a backup as SKILL.md only after checking edits and disabling duplicate
entries. Without a name the standalone install and update commands target only wumode.
No connection, grant, owner consent or project selection is required for
local installation. Login and diagnostics do not install skills.

## Notification drawer and optional Web Push

The owner-only /app/messenger/ proxy supports GET active, history, preferences, desktop, push and changes, plus CSRF-checked POST state, preferences and push. The stream WebSocket requires a matching origin and a live owner session. It emits only refresh invalidations. Clients fetch the current projection again, reconnect with backoff and reconcile periodically only during outages.

GET /app/board/stream upgrades a same-origin owner session to a read-only WebSocket. Migration 55 uses PostgreSQL LISTEN/NOTIFY so rolled-back writes produce no invalidation. After subscribing the server sends sync, then only board, projects, calendar, vault or assistant. Each event and heartbeat requires a live owner session for the workspace. No record, credential or identifier is sent to the browser. At most 16 dedicated listeners per Core process are admitted outside the HTTP pool. Additional tabs retry with backoff and use HTTP reconciliation every 15 seconds while disconnected. Clients re-read mounted views after sync and on return to the page. Messenger remains independent. Acknowledgement and action responses remain separate from read state.

Use WuMode Messenger with the optional push configuration described in SERVICE.md. Enable this device in Settings → Notifications over HTTPS. Explicit browser permission and a Messenger audience grant are both necessary. Without configuration the in-app inbox remains usable. Closing a tab does not cancel its subscription. Unsubscribe before handing a device to someone else. The service worker displays counts only and opens the authenticated Hub. A browser or OS can suppress alerts. The UTC digest applies to Web Push, while each enabled delivery route still enforces access and quiet hours.

Producers may supply project and ticket IDs and a result flag for deep links. Reuse an occurrence key with a newer revision to resolve or replace an item. Progress updates are grouped per source, project and ticket. This UI does not create new external subscriptions, install providers or convert a read into an acceptance.

## Ticket session recovery

Owner board detail GET /app/board/{project}/{ticket} includes Sessions from assignment, execution history and handoffs. The collection endpoint does not load session details. Owner-only POST /app/board/launch requires the normal CSRF header and JSON Project, Ticket and Session UUIDs. A successful response is a private wumode-core://ticket/ URI containing project/device/session/native UUIDs and a one-use action UUID. Core keeps at most 256 pending actions in process for 60 seconds. Restart or redemption invalidates them. Issue a new link on failure.

The Windows handler sends the action as the optional launch UUID in resume-check. Core checks live credentials and consumes the matching device/session/project action. Copy Command uses the local CLI form `wumode resume-ticket PROJECT/DEVICE/SESSION/NATIVE` with the same live binding, writer and local workspace checks. Neither interface accepts an executable or directory from the browser. Handoff notes use only owner-visible ticket data. Check free text for sensitive information before sharing.

## Same-device Windows resume (WU-034 · ID-05)

With a stable installed client path, explicitly run `wumode register-uri`
once to register the current user's wumode-core scheme. Existing wumode-core
registrations are preserved during upgrade. Registration is optional and is never performed at login.
Before removing the client, remove only its own matching registration under
HKCU/Software/Classes/wumode-core.

From the original local checkout use `wumode resume-link SESSION_UUID`
for a stopped writer. Omit the UUID to use CODEX_THREAD_ID. The grant and
WuMode collaboration session must still be live. This creates a random
one-use URI with a 60-second lifetime. Keep it private. Opening it invokes
`wumode open-uri URI` locally. No inbound service, remote launch queue,
phone command, shell or prompt is involved. Unused expired files under
LocalAppData/WuMode/actions are inert and may be deleted while idle.

The read-scoped POST /remote/v1/resume-check returns the session, device,
provider, opaque local_path and active writer status using the v1 project
and native session binding. The client compares these at issuance and
redemption. Only a local Codex UUID with matching rollout session_meta and
an existing exact working directory is supported. Server-active executions,
open rollout writers and concurrent launcher instances are rejected. The
fixed invocation is `codex.exe --no-daemon resume --cd DIRECTORY UUID`.
Use a version supporting that option (verified with CLI 0.175.0). A failed
redemption consumes the link. Generate another only after resolving the error.
This does not supervise unrelated processes started outside WuMode.

## Device settings and two-device verification (WU-035 · ID-01–05, OPS-02)

Open /owner/ over the configured HTTPS origin. Sign in, choose **Add device**,
select a project and supply a label, Codex profile label, native session UUID,
checkout path, branch and worktree flag. Treat the path as private device
metadata. Use the same canonical spelling as the local checkout. Each registration
creates a separate device, agent, binding and session, without a grant. To
change a binding, revoke the old registration and register another one.

**Grant access** defaults to read only. Select the least additional access and
expiry needed. Copy the token directly to protected input for the Windows CLI.
The secret is masked by default and cleared when the dialog closes or the tab
is hidden. Never paste it into a task, command line or diagnostic report.
If issuance is interrupted, refresh, identify the new grant and revoke it before
retrying. Revoking a grant leaves other tokens intact. Revoking the device
invalidates all its sessions for remote access. Sign-out affects browser access
separately. Refresh to see changes from another browser.

### Editing access on a trusted device (migration 00068)

The owner settings drawer groups registrations by manager. Merging does not
rewrite actors, sessions, task ownership, product credentials or expiry.
A grouped device keeps its own credentials and can still be selected explicitly
for work in progress. Never infer identity from a machine label.

- GET /owner/devices includes revision, manager, pending selections and recent
  activity. Only the authenticated owner may POST /owner/agent-access with the
  same Origin and CSRF controls. Send Device and Revision plus a Label, a Merge
  array of source IDs, RevokeDevice, or Changes. Refresh after any conflict.
- Each change names Device, Project and either an existing Grant or a live
  unified Anchor on that device for delivery of a new project. Send Scopes,
  Memory and Expires, or Remove for revocation, or Cancel for a pending
  delivery. A save is transactional. Only live grants can be edited. Newly
  created projects are opt-in. The device-wide revoke in the drawer covers
  all grouped registrations. The original single-ID revoke API remains scoped
  to its named registration.
- Use POST /remote/v1/sync-access with ReceiptVersion 1 from the selected
  credential. Verify and save the granted routes before acknowledging the
  receipt. An interrupted pickup resumes on the same anchor while the grant
  is valid. The Windows CLI checks pending
  approvals on projects --access and stores deltas under DPAPI. The matching
  --project prefix with sync-access can also trigger pickup. See
  [receipt handling](business-access.md) for retry and revocation behavior.
- Upgrading retains existing registrations. The down migration refuses to lose
  events or pending grants. Roll the binary back with the additive schema in
  place, preserving the audit trail.

- GET /owner/devices requires the owner cookie. It lists current projects,
  live device sessions, unexpired grant metadata and can_issue in one read
  snapshot. It never returns token verifiers, owner credentials or grant secrets.
- POST /owner/devices also requires the matching Origin and X-CSRF-Token.
  Supply JSON project_id, label, profile, native_id, local_path, branch and
  worktree. Success returns 201 with the device id. Invalid input returns 400.
  Archived or unrelated projects return 404. Refresh before retrying an
  uncertain registration. Issuance and revocation use the WU-031 endpoints.

### Codex device authorization (migration 00035)

Choose **All Codex chats on this device** when granting access, then configure
and log in once. The owner API accepts `codex_device: true` only for Codex.
Omitting expiry in this mode means until revoked (stored as 9999-12-31 UTC).
The selected device, profile, checkout, project and scopes remain fixed.
Existing session grants retain their original scope and lifetime.

The CLI stores one default connection in `WuMode/codex-device.dpapi`.
A later device login replaces this default. Explicit thread profiles take
precedence. Each new CODEX_THREAD_ID resolves on first use to a distinct
session. Repeated and concurrent requests for that thread reuse its session.
An ended thread cannot rejoin. Ending one chat leaves other chats authorized.
The audit log records the resolved session. Revoke the grant or device to
stop future requests. Revoke shared grants before downgrading the schema.

The token is a bearer credential. DPAPI protects local storage for the
Windows user. Native thread IDs attribute work within this trusted client.
They do not prove physical device possession or isolate malicious processes
running as the same Windows user.

### Integration checks

Use WUMODE_TEST_OWNER_BROWSER=1 with disposable WUMODE_TEST_POSTGRES and
Edge to run TestOwnerSessions. The browser test uses two independent profiles
at desktop and mobile widths. TestRemoteWindows uses two separate agent grants
with the same native ID. Set WUMODE_TEST_REMOTE=1 as described above. For
physical-device coverage, optionally set WUMODE_TEST_SSH_PEER to a trusted
SSH destination with Python 3 and loopback forwarding enabled. This runs a
short-lived Python HTTPS test client over SSH with no files installed on the
peer. Only the disposable container is reachable through the temporary
loopback forward. Its second grant and test CA travel on stdin. The CLI
and second client read the same snapshot, race the same claim, verify a
single version change and replay the winning request. A stale write fails.
The second agent retains access after the Windows device is revoked. This
test does not exercise production routing or deploy Core to the peer.

## GitHub repository identity (WU-036, SOT-01/02)

Migration 00013 stores immutable project binding revisions. No local checkout,
Git config or import alias creates a remote binding. An absent row means
REPOSITORY_UNBOUND. Only an authorized server-side configuration change can
call BindRepository, using trusted GitHub metadata obtained before entering
the transaction. Validate the HTTPS URL against that observation and compare
the expected revision (zero for first registration). An identical retry at
the current revision is a no-op. A rename retains both the internal binding
ID and numeric GitHub ID. A different GitHub ID is rejected even if the name
matches. Wrong project, branch, method or revision cannot satisfy a pinned
target. Down drops binding history. Restore a verified backup before relying
on any previously recorded evidence.

RepositoryTarget resolves the nearest ancestor work branch, falling back to
the project's canonical branch. A ticket's own work branch only affects its
descendants. The snapshot pins the branch and revision and includes github_id
as a decimal string for new bindings. Older snapshots omit that optional field
and retain their original serialized form. Re-resolve and compare before
acceptance. A moved target invalidates pending checks without editing history.
WuMode owns the intended configuration. GitHub observations and CI results
must still be obtained separately.

### Read-only GitHub App (WU-037)

The githubapp adapter accepts a protected RSA signer, installation ID and explicit stable repository IDs. Keep key material outside the checkout and task data. Each installation token is requested for one selected repository with read access to metadata, contents, pull requests, checks and statuses. Unexpected grants or repositories fail closed. Tokens are cached in memory until one minute before expiry and invalidated on HTTP 401. Only credential exchange uses POST. Redirects are disabled. The adapter returns bounded errors for access denial, rate limiting and unavailable responses. An unavailable read provides no integration evidence.

The fixture suite uses an ephemeral signer and an in-memory HTTP transport. Live installation validation belongs to WU-046. Removing the adapter requires no data migration.

### Evidence ledger (WU-038)

Each observation pins the workspace, project, ticket and context snapshot. Code observations also bind the repository binding ID, configuration revision, full target ref and commit SHA. The authenticated server supplies the actor and subject. Reports accept agent_report and local_test_report only. Provider evidence comes through a server-bound verifier. A matching replay retains the first recording time. A changed payload under the same ID conflicts.

Migration 00014 adds an append-only ledger. LegacyEvidence reads original import references and hashes as legacy_record with unknown outcome regardless of embedded claims. No import is rewritten. Back up the ledger before rolling back the migration, which drops new observations. Owner and runtime recording are separate authorized paths.

### Remote integration (WU-039)

Remote code completion checks existing receipts before contacting GitHub. On a miss, the server releases the preflight transaction and verifies the submitted merges outside the database. Verification and final submission share an eight-second budget. A timeout is retryable with the original request key. The final transaction checks the grant, repository binding, target, snapshot and active execution again. Concurrent retries may perform duplicate provider reads but can commit only once.

Bind githubapp.Integration on the server to the ticket PR number, reviewed full SHA, resolved target and pre-merge target SHA. Verify the selected repository, merged PR, exact head and branch, returned commit and current target reachability. A merge requires both parents in order. Squash requires a new single-parent result on the pinned base. Rebase requires a linear comparison from that base containing the PR commit count. A single rewritten commit can have identical squash and rebase topology. The configured method identifies the rule applied, without attesting which UI button was pressed.

An unavailable read produces unknown. Revalidate a moved base before retrying. No remote write or database migration is involved. Removing the verifier leaves existing observations intact.

### CI evidence (WU-040)

GitHub Checks requires a server-pinned head and policy revision. Bind required run names to App IDs and commit status contexts to creator IDs. Only completed success on the exact commit satisfies a run. The newest status per context wins. Missing, ambiguous, pending, skipped, incomplete or unavailable results cannot satisfy a policy. The first 100 status records are inspected. Older contexts outside that window remain unknown. Evidence stores the policy revision, commit link and digest. Local reports and manual confirmations cannot become provider results.

No migration is required. Removing the verifier leaves existing observations readable.

### Bare Git mirror (WU-041)

Use App.NewMirror with an absolute, private service directory on persistent storage and a single Core writer. Run invokes the target supplier immediately and periodically. Release database transactions before returning targets. Call Fetch directly before verification. Both paths use the same per-repository lock. Only the HTTPS provider URL is accepted in production. Git inherits no user config, hooks, remote aliases or interactive credential helpers. A short-lived scoped credential is supplied to the fetch process through its environment.

The incoming ref is scratch space. Only a commit matching the independently observed provider branch tip advances the local branch. Status reports attempt time, last success, SHA, failure and age-based staleness. On restart freshness is unknown until the first successful fetch. Never use a mirror alone as merge proof or as a backup. Stop the loop to roll back. No database changes or remote writes are involved.

### Completion policy (WU-042)

Project.Complete uses the acknowledged execution snapshot. Code tickets with a stable GitHub binding require the newest applicable provider integration, checks for the current policy revision and Owner acceptance of the frozen submission digest. The resolved snapshot branch can be a parent work branch. Wrap the existing criterion and integration checks in postgres.CompletionReader and use Owners.Confirm from an authenticated Owner session. Missing ledger access fails closed. Historical repositories without GitHub IDs retain their existing gate and receive no provider decision.

General research requires a deliverable and the existing acceptance criteria without a Git requirement. PublishPolicy advances one revision at a time. Decisions retain the preset, revision, accepted digest, time and evidence IDs. No schema change. Reverting policy code does not delete ledger entries.

### Historical and current delivery (WU-043)

Delivery preserves the historical completion and its integration receipt. ObserveChange records an explicit matching revert, history rewrite or configuration change as review_required. Ordinary pushes do not reopen work or erase earlier warnings. The authenticated Owner can record a reasoned validity decision and separate deployment and runtime evidence through ConfirmDelivery. DeliveryHistory retains source, actor, evidence and time. Unknown deployment or runtime stays unknown after merge.

GitHub integration observations retain the provider merge SHA for matching rewritten commits. Earlier receipts without this field use the original result SHA. No migration or external side effect is required.

### Canonical change triage (WU-044)

Compare a verified canonical mirror tip against the previous successful checkpoint with App.Changes. StageChanges records first-parent commits by project, binding revision and SHA. Advance the checkpoint only after staging succeeds. If the provider truncates a comparison, use smaller verified intervals. A history rewrite requires review. Changes matches trusted integration evidence on branch, revision, SHA and PR when available. Owner decisions take precedence. Owners.Triage requires an active session and reason to link a ticket or dismiss a change. Neither path edits specifications.

Migration 00015 appends detections and decisions separately. Export both tables before rolling back. Repeated polls retain prior decisions.

### Ticket evidence (WU-045)

On the signed-in Owner page, choose a project under Ticket evidence and select View evidence. Choose a ticket to inspect snapshots, execution IDs and commit-specific PR, CI, acceptance, deployment and runtime records. Expand a status for its source and digest. Missing indicates no matching observation. Unknown is a recorded inconclusive result. Imported references remain unverified.

POST /owner/evidence requires the existing session and CSRF header. Send Project and optionally Ticket UUIDs to list choices or retrieve the trace. The Windows CLI command wumode evidence accepts the same ticket_id JSON input as context over POST /remote/v1/evidence with project read scope and native session binding. The response includes provenance, evidence.Steps, Observations, Missing and Legacy. A progress report returns agent_report and cannot create verified checks. No schema changes. Roll back the client and endpoint together.

### Read-only calendar subscriptions (WU-052)

Migration 00016 adds hashed subscription credentials to Owner mode. An authenticated Owner sends POST /owner/feeds with the session CSRF header and one UUID field, Project for its linked entries or Item for one personal item or series. Store the returned token immediately in the consumer's protected configuration. Revoke with the Revoke field containing the grant ID. The raw token is returned only at issuance. Use a separate grant per consumer.

GET /feeds/calendar.ics and GET /feeds/agenda require HTTPS with the calendar bearer credential in the Authorization header. Cookies and query strings are rejected. Never put tokens in URLs or access logs. The feed covers seven past and 91 upcoming civil dates relative to UTC midnight. It excludes ticket metadata and unrelated personal entries. Recurrences expand to separate events identified by series and original recurrence date. Changes increment SEQUENCE. Completed and skipped slots are cancelled. UTC instants follow the local DST rules and all-day ends are exclusive. Agenda generated_at is the generation time. Consumer refresh latency is measured separately in WU-054.

Disable subscriptions before downgrading. Dropping the migration removes grants and requires reissuing them. No existing delivery path is switched.

### Existing Home Assistant delivery (WU-053)

Bind HASender to each authorized channel and pass the server-side dispatcher to DeliverReminder. Render only the scoped reminder's permitted text. HAClient accepts the configured HTTPS origin or HA loopback. Keep the token in protected service configuration. The existing mobile service uses notify/mobile_app_* with a stable tag and short TTL. Persistent notifications use persistent_notification/create and a stable notification_id.

An accepted service response confirms the HA request only. The receipt is a correlation key, never proof that the phone displayed the message. An explicit rejection is permanent. Timeout, ambiguous failure or malformed success is unknown. A replacement tag does not make transport idempotent. HA channels always use the non-idempotent queue policy. A cancellation before the call is retryable. Review unknown results before any manual resend. Delivery never completes the occurrence.

The live test used the existing RP4 HA worker as the authenticated transport. No credentials were transferred. To roll back, unbind the sender and keep the original schedules active.

### Home Assistant and MagicMirror (WU-054)

The ICS route also accepts HTTP Basic with user wumode and a scoped feed token over HTTPS. This supports HA Remote Calendar's challenge flow. Agenda remains bearer-only. Both endpoints reject writes. See [consumer setup, rehearsal and rollback](../integrations/magicmirror/README.md).

### Installed calendar (WU-058)

Owner mode serves /app/ from the packaged Web assets without a project ID. Omit WUMODE_OWNER_PROJECT on a fresh install. After login, use Projects to create the first project, or POST to /app/board/workspace with the Owner session and CSRF token. A fresh workspace returns an empty project list and calendar. Calendar writes without a project return 409. The implicit default is the oldest active project in this workspace (created_at, then id), recalculated after creation or archival. WUMODE_OWNER_PROJECT pins an existing active project and retains archival protection. An invalid pin never silently selects a different project. Use a dedicated HTTPS origin. Sign in at /owner/, open Calendar, then use the browser install command or Add to Home Screen. Session discovery includes a calendar availability flag. The seven static shell routes in cmd/core/pwa.go are public on that origin. All business requests bypass Workbox.

GET /app/data/agenda/YYYY-MM-DD requires the authenticated owner. It returns pending personal entries once and entries from all active projects in the workspace for one civil day, including overlapping events and recurring instances. ProjectID is null for personal items. ProjectName labels the source. Home refreshes the date at local midnight and on foreground changes. Its calendar links select the project, day, entry ID and occurrence. A failed query must not display an empty day.

GET /app/data/YYYY-MM-DD returns the 42-day calendar for the active owner and configured project. POST /app/data takes the same Action and Row as the calendar preview, excluding test reminders. Both routes require the Owner session. Writes also require the exact Origin and X-CSRF-Token from /owner/sessions. A stale version returns 409. No preview token is accepted. Successful creates and edits return 204 with X-WuMode-Entry containing the saved UUID and row version separated by a colon. Replaying a keyed create returns the original revision. The editor keeps later input and applies the saved identity only to the same editing session. Older receipts may omit this header, in which case a changed form requires reopening to avoid a duplicate.

Offline, an already opened calendar can keep one unsynced new entry or single-entry edit in localStorage on a trusted device. No password, cookie or CSRF token is stored there. The draft includes the original version and session identifier. Reloading offline shows the shell and waits for session verification before recovery. After reconnect, review and submit explicitly. Conflicts preserve the draft. Reopen the current entry and reconcile manually. Logout revokes the browser session and clears matching session drafts and the shell cache. Other sessions retain their drafts.

Build the web client before running TestOwnerSessions with WUMODE_TEST_POSTGRES, WUMODE_TEST_OWNER_BROWSER=1 and WUMODE_TEST_CALENDAR_BROWSER=1. Use WUMODE_TEST_INSTALL=1 only on a desktop test machine with Edge to install and uninstall in a disposable profile.
## Project deliveries (owner PWA)

After migration 00019, GET /app/board/workspace/changes/UUID returns project-scoped sources. Append /CHANGELOG.md for a London-date Markdown export of verified merges only. The existing authenticated POST /app/board/workspace accepts Project and a fresh ID per operation, with Action bind (Name is a public GitHub owner/repository), import (Body is the PR URL), or annotate (Body is the delivery UUID and Note is the owner text). Retry an uncertain import or annotation with the same ID and input. Read the list after writes. Pending, open and closed sources do not count as deliveries. An annotation is an attributed observation and cannot certify a deployment or close a ticket.

The first binding is explicit. Public API reads follow no redirects and require stable repository identity. A failed initial lookup of a matching bound PR may leave a pending source. Recheck after restoring access. Old Core binaries can ignore these additive tables. Back up before downgrade and keep the tables during binary rollback. The disposable down migration discards delivery and history rows. No legacy ticket evidence is migrated or manufactured.
### Recovery and sources

The owner-only workspace accepts sync, charter and fact operations. A fact uses Body for the merged delivery UUID and Note for a JSON record. Kind is link, unlink, check, review, release, deployment, runtime or rollback. Link by Ticket and optional Criterion, record Summary, Coverage and an HTTPS Evidence reference without a query string. Use Previous for the latest link revision on that ticket and criterion. Unlink preserves history. Operational facts require the actual SHA and an explicit result. Deployment and runtime also require Environment. These are attributed statements, not automated verification. The existing ticket evidence ledger remains authoritative for ticket completion.

Owner GET /app/board/workspace/catalog lists active and archived projects in the authenticated workspace. Each summary includes basic fields, board appearance, default ticket type, running ticket count, distinct active agent count, blocked or due open tickets, and latest recorded activity (creation, publication, snapshot, move, execution, progress or result). Repository settings and session details are excluded. Copy and template actions open an editable new-project draft and submit the existing project command with a fresh ID and key. No task, document, repository binding, access grant or execution is copied. The project page keeps personal favorites, pins, ordering, icon, tint and view in browser storage scoped to the login session. Recent visits use the existing tab history.

GET /app/board/workspace/{project} returns document metadata. Append /{document} for its body and history. GET /app/board/workspace/overview/{project} and POST /remote/v1/overview expose the project name, goal, explicitly adopted charter revisions, sync status and five recent sources. The remote action requires a bound native session and Read on the project. The Go CLI command is wumode overview. Adopting a revision shares that revision with project readers. Another project never inherits by name.

### Offline initialization

`wumode-setup <directory>` accepts a protected password on standard input.
Exit zero means the offline instance passed storage, migration and single
Owner checks and the setup database stopped. The JSON fields `ready` and
`business` remain `not_checked`. A nonzero exit requires correcting the
reported condition and resuming in the same directory. See the
[setup contract](../docs/offline-setup.zh-CN.md) for volume identity,
permissions, image pinning and legacy configuration.

### Docker loopback HTTPS

The [local Compose profile](../deploy/local/README.md) sets
`WUMODE_DOCKER_LOCAL=1` for direct TLS on a dedicated container bridge.
Core requires one private IPv4 interface, the configured HTTPS origin at
127.0.0.1 with an explicit port, a matching certificate, workspace and database.
The host publication must bind only 127.0.0.1. The profile rejects a proxy,
Tailscale identity and an explicit Core address. The default listener and
the existing Tailscale profile retain their previous address restrictions.

### Optional document links and household reminders

For an authorized `POST /app/board/memory` with Action `document`, the optional
`source_url` identifies the indexed file at the returned commit. Core checks
the configured GitHub Memory repository by numeric ID. Local Git, lookup
failure or an unsafe path gives no external link. Clients must use the matching
snapshot and never infer a destination from the workspace repository.

The optional protected Messenger collection feed requires an explicit
`WUMODE_COLLECTION_TIMEZONE` (IANA name, legacy prefix accepted). The previous
day at 19:00 and the collection date at midnight are civil times in that zone.
Missing or invalid configuration prevents import. Existing entries retain
their stored zone and identity.

### Memory Space charters

In the source project's Charter & sync panel, choose a Memory Space under Sharing scope, select a published Spec and give the reason. Sharing grants all current and future member projects access to the published charter, including its change note. Each subsequent publication takes effect on the next read. Drafts and other documents stay private. Project Instructions remain independent. Existing project-only references stay pinned. To migrate, link the original document once, leaving its URL and revision history intact.

The owner overview returns Spaces with id and binding version. The CSRF-protected charter operation accepts Space alongside Project, Doc and Revision inside Body. Project must match the source panel and belong to that space. Version is zero for the first binding or the latest binding version for a replacement. Request ID retries and repeated adoption of the same document do not append duplicate bindings. The active, complete Memory index must match the configured repository, branch and synchronization target. Membership changes apply when the index is activated. An archived source or missing membership suspends sharing.

The project overview exposes shared entries in Principles with scope, source, document, revision, reason, change note and digest. A ticket context adds space_principles, charter_review and charter_changed_since_start outside the ticket digest. Compare the current clauses to the work and record any impact. A change alone creates no approval gate. Explicit human acceptance still applies. Migration 56 retains execution start references separately from live content. Earlier executions lack start references and can report a difference on first adoption. Downgrade refuses to discard binding history.

For a short repository entry, use `wumode setup --project-id UUID --plan` from the trusted Git root. Inspect the file, baseline, line and proposed managed content. Apply the reviewed plan with the same prefix and `--apply PLAN` on a work branch. Submit only the reviewed entry diff through a PR. Current source revisions and grants are resolved online. Offline, keep the repository build and contribution instructions. See [the setup checks](optional-workflow.md#verify-the-local-entry).

For optional generic scaffolding, use `wumode setup preview ABSOLUTE_ROOT` to inspect local gaps, then `wumode setup apply ABSOLUTE_ROOT` to initialize Git and add missing PROJECT.md, CHARTER.md and docs/CHANGELOG.md. Use a dedicated checkout. Existing commits require a clean tree and a setup branch. Preserve existing files and submit changes through the normal PR flow. Only append ORG/REPOSITORY to apply if authorized to create that private GitHub target with the current gh identity. An existing binding or origin prevents creation. An uncertain request is reconciled by target and the project marker in the repository description. Resolve conflicts in GitHub before changing a target. Connect the verified stable ID through the owner panel. No model or GitHub credentials belong in the repository.

Board drag and keyboard moves send Placement with Anchor, After and Expected (ordered sibling IDs) under the existing edit receipt. Stale order returns 409. Migrations 00020–00022 add the event inbox, reconciliation cursor, order overlay and charter adoption history. Keep these tables on binary rollback. Down migrations are destructive and intended only for disposable databases.

### Supplemental references and decision recovery

For accepted work, closure comparison permits a strict addition to reference IDs only when the rest of the verified snapshot is identical. Completion, integration, review and dependency checks still apply. The local closure event records before and after identities, added IDs and the reason. Active execution acknowledgement is unchanged. An uncertain direct owner decision is reconciled against the ticket, inspected signature, reason, current disposition and decision history. A retry reads first and retains the original operation.

Document publication returns HTTP 409 with affected ticket IDs for a material active dependency. Unrelated documents can publish. Identical bodies retain the active execution snapshot and publish a separate revision. The CLI refreshes context after a conflict without replaying the write.
### Project repository settings (migration 00023)

GET /app/board/workspace includes repository {URL, Branch, Version}. Send it as Repository on the owner project command together with the project Version. Omission preserves settings. An empty URL detaches the current provider. Branch defaults to main. Store an HTTPS or SSH clone address without credentials. A manual address does not verify GitHub access. Saving a different address suspends imports until an explicit matching bind. Changing only the branch keeps the verified repository and appends a binding revision. Reload after a conflict. Existing legacy addresses and binding history remain readable. Roll back application code with ingestion paused and retain the settings table, since dropping it can reactivate an older binding.

## Cross-project ticket transfer (migration 43)

Use two authorized CLI profiles with plan:write in one workspace. Read source
contexts first. Supply JSON on stdin, retry uncertain delivery with identical
input and session. Replace placeholders with UUIDs.

1. Run `wumode --project SOURCE_UUID manage` with
   `{"kind":"offer_tickets","object_id":"OFFER_UUID","source":"DESTINATION_UUID","task":{"TICKET_UUID":5},"request_id":"FIRST_UUID"}`.
   Use a new offer ID and map 1–50 ticket IDs to current row versions.
   The source field names the destination. Offers expire after 30 minutes.
2. Run `wumode --project DESTINATION_UUID manage` with
   `{"kind":"accept_tickets","object_id":"OFFER_UUID","request_id":"SECOND_UUID"}`.
   Acceptance rechecks the source grant and moves the batch atomically.
3. Read destination contexts by original ID. Verify transfer_origin, scope,
   acceptance and dependencies. Reattach local specs, parent and branches
   before preparing against the new project repository.

Only edited native, unclaimed todo/backlog leaves on open boards qualify.
Include all dependents and unfinished prerequisites. Completed external
dependencies, source parent and spec IDs become provenance. Historical
snapshots and receipts stay in the source. Conflicts roll back the batch.
Existing bound history can prevent movement. Back up before upgrading.
Downgrade refuses to discard accepted transfers.

## Large task publications

If context lists body_bytes instead of body, read every referenced
instruction and spec before work. Pipe JSON to the same wumode context
command with kind=publication, ticket_id, snapshot_id, object_id (document
id) and offset=0. Use context.next as the next offset until null. Each page
has up to 16384 Unicode characters. Resume on the same snapshot and offset.
Concatenate body without separators and verify UTF-8 length and SHA-256
against the original reference. Never substitute a newer publication.
On 404 refresh context and compare versions. Do not silently skip missing
requirements. The 512 KiB snapshot budget still applies to metadata.

## Owner 首页摘要

快速添加的默认项目在选择器可交互前确定。用户手选后以该项目提交，结果未知时草稿保留原项目和请求 ID。刷新后若项目不可用，允许核对或放弃重试，不自动改投其他项目。

`GET /app/board/home/YYYY-MM-DD[/id1,id2]` 使用当前工作区的 owner 会话和用户本地日期，最多携带 12 个最近访问的票据 UUID。日期或 ID 无效返回 400。仅返回未归档项目 ID、Name、Cards，卡片仅有 ID、Title、State、Due。保留进行中、阻塞、截至当天未完成且未取消的票据和最近访问的票据，排除归档。完整看板仍按项目读取。

用 `WUMODE_TEST_HOME_SCALE=1` 运行 TestHomeBoardPostgres 和 web 的 test:home。以下为隔离 PG17 合成票据（10% 进行中）的单次样本。字节按未压缩 JSON 计，排除未改变的议程。浏览器使用模拟响应，首卡与输入计时不含真实后端网络延迟。

| 项目 | 总卡数 | 含议程请求数 | 原字节 | 摘要字节 | 摘要接口 ms | 首页首卡 / 输入 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 1000 | 3 → 2 | 684732 | 12474 | 2.4 | 128 / 8 |
| 1 | 10000 | 3 → 2 | 6846132 | 124074 | 13.4 | 83 / 6 |
| 10 | 1000 | 12 → 2 | 685903 | 13123 | 2.2 | 75 / 8 |
| 10 | 10000 | 12 → 2 | 6847303 | 124723 | 12.7 | 85 / 6 |
| 100 | 1000 | 102 → 2 | 697694 | 19694 | 2.0 | 73 / 8 |
| 100 | 10000 | 102 → 2 | 6859094 | 131294 | 13.5 | 69 / 7 |

模拟看板 1000 和 10000 张卡首卡 / 输入分别为 99 / 11 和 172 / 12 ms。全部平级卡的子卡统计从逐卡扫描（100 万和 1 亿次 Parent 读取）改为一次遍历建索引。数据不代表 RP4 线上性能。

## 日历订阅的重复读取

系列锁内按规则段一次批量补齐缺口，跳过已有有效实例，恢复撤回行时仍增加版本。原日期落在窗口外的改期实例按原日期扩展查询规则。保留逐次授权检查，不缓存订阅响应，避免撤销和改期后返回旧内容。

在隔离 PostgreSQL 17 设置 WUMODE_TEST_POSTGRES、WUMODE_TEST_CALENDAR_BROWSER=1、WUMODE_TEST_FEED_SCALE=1 后运行 `go test -count=1 -v -run TestCalendarBrowser ./cmd/core`。以都柏林跨夏令时的 98 天窗口逐档追加每日系列。下表为订阅数据读取层单次样本，SQL 包括事务控制，不含 HTTP 鉴权和序列化。每档两次 SQL 数相同。

| 系列 | SQL 原 → 现 | 首读 / 重读新增 | 首读 ms 原 → 现 | 重读 ms 原 → 现 | 重读锁查询往返 ms 原 → 现 | 人为阻塞观测 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 106 → 8 | 98 / 0 | 52.5 → 12.2 | 51.9 → 5.5 | 0.5 → 0.5 | 26.61 |
| 10 | 1042 → 62 | 882 / 0 | 496.5 → 63.8 | 448.3 → 62.1 | 4.4 → 5.1 | 25.03 |
| 100 | 10402 → 602 | 8820 / 0 | 4862.6 → 625.9 | 4656.0 → 580.2 | 48.2 → 52.3 | 25.85 |

锁查询往返包含网络与执行时间。独立竞争测试持有系列锁至 pg_locks 显示至少 25 ms 等待，释放后校验读取成功。线上负载与锁竞争未测。

### Project board loading

Owner GET `/app/board/{project}?index=1` returns the ordered project index.
Keep IDs, keys, titles, parent links, tags, assignment, status, version and rank
for filters, aggregate counts and optimistic moves. A nested Preview is supplied
for active cards and up to ten recent non-archived root completions. Completion
events sort newest first, with board order as tie breaker and undated legacy
records last. Use `&page=id,id` for up to ten additional preview IDs in the
current filtered order. Index size still grows with project size.
`&q=term` returns matching IDs across keys, titles and descriptions using
literal case-insensitive substring matching. Apply the same hierarchy and
archive visibility rules to matches. Never submit the index as a full edit.
Read the existing ticket endpoint and check its version first. The legacy
GET without index is unchanged. No migration is required.

Run `TestBoardIndexPostgres` with a disposable WUMODE_TEST_POSTGRES database.
Set WUMODE_BOARD_LOADING_TEST=1 for the web test:home browser fixture after
building the web app.
