# Workspace automation protocol v1

The Hub owns the contract. The first caller adapter uses JSON on stdin via
`wumode ... manage` (HTTPS POST /remote/v1/manage, 2 MiB including identity,
32 MiB response limit). Do not send project, session or device credentials in task.
Existing clients can transport opaque task JSON. A valid session alone grants
no access to executable prompts. This contract does not enable devices or deploy
a new service.

## Boundaries

| Operation | Required authorization, checked against current identity |
| --- | --- |
| Discover / describe | Allowed project and visible revision metadata only |
| Read prompt | Explicit content permission for that step and revision |
| Edit draft / validate / simulate | Definition manager, no implicit publication, writes or inference in simulation |
| Publish / switch | Publisher, immutable approved target and project mappings |
| Enable / disable | Activation permission, separate from invoking and cancelling |
| Invoke | Executable revision in target project, approved actions and fields, current caller grants |
| Next / submit | Authenticated assigned session or paired device, current step permission, lease and input revision |
| Read history | Project read and run visibility, redact sensitive fields |
| Pause / resume / cancel / retry | Control of this run, recheck permissions before any new effect |
| Transfer / unattended | Separate explicit policy for the new device, provider, fields and actions |

Unimplemented operations are unavailable. A binding can grant multiple
operations explicitly. Deny missing permissions and unknown versions. Never
infer prompt access from review or development privileges. Legacy Assistant
registration remains review-only. New clients negotiate automationVersion 1
and automation.prompt separately and
recheck device availability. The caller has no device heartbeat dependency.

## Producer and consumer

A workspace publishes a frozen Waza or ordered Combo with typed inputs,
conditions and approved actions. An Automation binds its target revision to
triggers, project mappings and executor policy. A single Run pins the revision,
workspace, project, ticket, trigger, parameters and their sources. Only Hub
resolves authority and writes effects. Return a run_id, status and monotone
cursor on progress. Keep attempts distinct from stable effect keys.
Audit the actor, executor, revision, step, cause, effect and resulting object
version without logging prompts, credentials or private model reasoning.

The authenticated adapter supplies the holder (caller session or assistant
device). A grant is neither an assignment nor proof of an online device.
On an AI step return run_id, step_id, attempt, lease_id, generation,
input_revision and expires_at alongside the minimum permitted inputs,
prompt and output schema. Echo the step identity with output on submit.
Use UUIDs for run, lease and request. Every mutation has a request_id.
Authenticate and recheck scope before replay. Compare the same identity,
operation, target, key and payload before checking current lease for a new
submission. Treat request payloads as data. Never take action names from output.

See [shared vectors](automation-v1.json). Both adapters use the same
assignment and analysis checks. The analyze schema requires a boolean ready,
an array missing of at most 32 nonblank strings (1024 bytes each) and a
nonblank reason (2048 bytes). No extra fields. Output limit 32 KiB.
False needs at least one missing item. It completes analysis but suspends
the Run for new input. Refresh the snapshot before a new attempt.
Malformed envelopes are 400. Each recovery row lists condition, HTTP outcome,
client action and additional write effect. A hidden resource may return 404.
On lost responses reconcile before resending the original request unchanged.
A corrected submission uses a fresh key. Never replace an expired identity.

## Policy and compatibility

The first slice uses explicit project and revision scope. Provider disclosure
requires per-field permission. Background writes default off. Caller waits
are durable with a configurable deadline. Retain minimal references and
redacted summaries, with retention set by deployment. Successful breakdown
is exclusive per project, ticket and requirement revision. No implicit
approval of concrete providers, TTLs, production projects or deployment.
Device transfer, unattended scheduling and full breakdown are later slices.

Run `go test ./internal/core/automation` for the shared vectors. Adapter
compatibility tests do not establish that a real device has registered.

## Definition API

POST JSON to `/app/board/automation` with the Owner session, Origin and
CSRF header. Limit 256 KiB. Agent definition access uses the project-bound
management endpoint below. Workspace-wide editing remains owner-only.
Use a UUID id for the workspace definition. Each write needs a fresh
request_id UUID, reused with the identical body on uncertain delivery.

1. Save kind `draft`, version 0 for creation or the last returned version
   for editing. A draft example follows. Substitute project and prompt UUIDs.
2. Read kind `simulate` with id. Inspect expanded sources, parameters and
   active revision. Missing configured labels return 422. Simulations don't
   change business data, dispatch a device or call a model.
3. Write kind `publish` with id, version and preview from that simulation.
   A changed preview or version conflicts (409). Save revision_id.
4. Simulate again with id and revision_id. Write kind `select` with id,
   revision_id and this simulation's version and preview to switch or roll
   back. Selecting a revision grants no caller or unattended permissions.
5. Read kind `get` with id for a draft or add revision_id for a snapshot.
   Read kind `impact` with a Waza or Combo id for affected draft IDs.

```json
{
  "title": "Check requirements",
  "protocol_version": 1,
  "trigger": "invoke",
  "projects": {"<project UUID>": {"label": "Reviewed"}},
  "steps": [
    {"id":"data","kind":"load"},
    {"id":"judge","kind":"analyze","input":"data","waza":"<prompt UUID>"},
    {"id":"mark","kind":"label","input":"data","when":"judge"}
  ]
}
```

This example is the draft field. An analyze step takes exactly one waza
or combo ID. An explicitly selected legacy combo becomes one prompt with
its ordered sources frozen. No prompts are converted on migration.
Only earlier load steps provide ticket data. A label step can depend on
an earlier analysis. Resolve default_label, project label, invoke_label,
then caller label from project choices. The first release supports invoke
only. Back up before migration 85. Keep the tables on application rollback.
The down migration deletes definition history and is for disposable tests.

## Caller persistence and recovery

Migration 87 adds project-scoped runs, an append-only event stream, links
to normal board command receipts, and small replay receipts. Ticket moves
do not relocate old history. Back up before migration and keep the new
tables on application rollback. Down is destructive and for disposable tests.

RunAutomation takes a trusted adapter with a permission recheck and an
authenticated actor. It serializes against the project board and the current
run. The first 32-step vocabulary is bounded and local. It drains to a
durable AI wait or a terminal state in the submitting transaction. No worker
holds a lock across inference. No calendar job or synthetic session is needed.
A repeated next only replaces an expired lease. With the same request key,
submit returns the original receipt. Read the current run separately.

Label operations append through the existing board command in the same
transaction as the effect ID and cursor. A condition naming an analysis
requires ready. Prefix its ID with ! for the inverse. A false analysis waits
for more input before downstream steps. Retry explicitly refreshes the
unfinished analysis against current input. Pause, resume, retry and cancel
require the observed cursor and a short nonsensitive reason. Cancellation
leaves prior changes in place. Inspect events after a sequence number in
pages of 200. Advance the page offset using the last returned event.

## Interactive caller and ticket activity

For a registration with business access, the live project grant authorizes
interactive calls and definition management. The Agent can discover active
revisions mapped to the selected project, edit single-project definitions,
publish and activate an inspected snapshot, and monitor or control runs.
The actual invocation still checks the project mapping and requested inputs.
Only the originating session can request or submit its assigned prompt step.
A revoked registration cannot use an old manager entry, caller permission,
lease or retry key. Existing effects and separately delegated work remain
in the run history.

Use `wumode capabilities` for current business operations. An authorized
caller with no mapped active revision sees `no_callable_revision`. A denied
management operation reports missing access separately. In the project view
the Automation center lists registrations with business access and whether
this definition has an active project mapping. Follow **Manage agent access**
to change the registration. The **Unattended Assistant** panel retains its
own revision, device, model, action, field, expiry and transfer policy.
Turning on business access, saving a draft and publishing a revision do
not enqueue any work. The original owner confirmation and trusted external
receiver checks still apply.

The CLI supports `wumode automation discover` and
`wumode automation admin <kind>` in the same project and device context.
Pipe the action fields as JSON without the wrapper, using an outer request
ID for writes. For instance `automation admin runs` takes
`{"ticket_id":"<ticket>"}` and `automation admin impact` takes
`{"id":"<prompt or combo>"}`. Use `automation reconcile` with
`{"request_id":"<original invocation key>"}` after interruption.
The existing manage envelope remains supported.

### Legacy registrations

Migration 88 creates **empty** caller permissions. Back up first. Keep
the tables on rollback. The down script removes the permission records.
No Assistant permission is implied. This slice uses the existing JSON
transport in WuMode-Cli. There is no separate automation binary or silent
model call. Run the following in a test workspace with a selected definition.

The Owner can use the same authenticated definition API to opt a registered
profile in. Example request (replace placeholders with UUIDs and the actual
registered provider):

```json
{
  "kind":"caller", "id":"<definition>", "revision_id":"<revision>",
  "project_id":"<project>", "request_id":"<key>", "version":0,
  "caller":{"session_id":"<agent session>","provider":"codex","enabled":true}
}
```

This grants the named device profile and provider interactive use of that
revision in that project. It includes the rendered prompt, ticket title and
description, configured label changes, and managing that session's own runs.
Use only when all these fields and operations are authorized. The session
selects a profile. Its other conversations can invoke the same revision,
but cannot take the original session's step. To revoke, set enabled to false
with the last returned version and a new request_id. The operation also
requires live read and plan:write grants. No historical snapshot, permission
or activation is copied to a new revision. Discover lists up to 100 active
authorized definitions.

Pipe one JSON object per command to the selected CLI profile using
`wumode --device <device> --project <project> manage`. The outer shape is
`{"kind":"automation","request_id":"<UUID>","task":{...}}`.
Use fresh keys for writes. For reads omit request_id except for reconcile.
The task limit is 64 KiB. Read the result in context.

| task.action | Additional task fields | Result |
| --- | --- | --- |
| discover | none | Active definitions, version, actions |
| invoke | definition_id, ticket_id, optional allowed label | Receipt with run_id, status and cursor |
| reconcile | original invoke key in outer request_id | Current view after uncertain invocation |
| get | run_id, optional cursor | Current state and events after that cursor |
| next | run_id | Keep a live assignment or recover an expired one |
| step | run_id | Current assignment, prompts, permitted inputs and output schema |
| submit | run_id and submission | Updated receipt |
| pause / resume / retry / cancel | run_id, cursor and reason | Updated receipt |

Submit the six identity fields from progress.assignment and the caller's
structured answer. Example task:

```json
{
  "action":"submit","run_id":"<run>",
  "submission":{
    "run_id":"<run>","step_id":"judge","attempt":1,
    "lease_id":"<lease>","generation":1,"input_revision":2,
    "output":{"ready":true,"missing":[],"reason":"Scope and format specified."}
  }
}
```

Check get before replaying an uncertain submit with the original key and
body. Never reuse a receipt as a live assignment. A closed CLI leaves
waiting_ai durable. The lease expires after 30 minutes by default.
WUMODE_CALLER_LEASE accepts a positive Go duration. The same authorized
session can call next again. Expiry does not launch a new conversation.
A stale ticket or changed requirements need an explicit retry and new
analysis. An owner can still inspect or cancel after permission is revoked.

In the ticket's Activity & execution section, open Automation runs. Choose
a run to inspect its revision, caller, waiting step, lease, events and
links to the changed ticket and receipt ID. Stop remaining steps keeps
existing changes. Refresh on uncertain delivery to check the latest cursor.

For end-to-end testing set WUMODE_TEST_POSTGRES to a disposable database
and run `go test -count=1 ./cmd/core -run '^TestAutomationCaller$'`.
On Windows optionally set WUMODE_TEST_CALLER_EXE to the installed executable
for separate CLI processes with a temporary profile and isolated Core
invocation process. After building the PWA, WUMODE_TEST_CALLER_BROWSER=1
also runs the Edge journey. Use WUMODE_TEST_CALLER_INPUT=1 only in the
interactive compiled test binary, supplying a synthetic analysis via stdin.

## Label events (migration 90)

The optional project mapping on_label adds an event entry beside invoke.
on_create defaults to false. Only a new exact tag matches. The event uses
the project or default label, never invoke_label or a caller override.
Selecting a revision activates its entries. Owner disable with id, version
and request_id clears active without cancelling existing runs. No backfill.

Board edits and automation effects compare tags under the ticket lock.
The same transaction persists a unique decision per receipt, ticket and
definition, the pinned run and its durable waiting_grant point. A match is
not permission to process data. Owner kind matches with project_id,
request.ticket_id and offset returns 50 decisions with receipt, origin,
actor, root, parent run, path and reason. Cycles, depth 8, fanout 16 and
60 starts per minute per project and rule are enforced before dispatch.

Set exclusive_group to the same step-style identifier on mutually exclusive
flows. The unique slot covers project, ticket, group and requirement revision.
Changes to title, goal, description, scope, acceptance, parent, dependencies
or spec bindings advance it. Tags and presentation edits do not. Active and
successful runs occupy the slot. Competing calls return 409
requirement_already_started. A losing event keeps its decision. To roll back,
disable entries and drain runs before reverting code and migration 90.
Preserve the database backup for event history.

## Device grants and prompt steps (migration 91)

Owner kind grant takes project_id, definition id, revision_id, request_id,
grant version (zero creates), and grant with enabled, device_id, provider
(local), exact model, until (RFC3339), fields (title, prompt, optionally
description), actions (load, analyze, label as used) and optional transfer.
Disable by sending enabled false and the same device_id. Transfer true
explicitly rebinds unfinished waits in this project and revision. An existing
grant never combines with another grant. No historical input is included.
The grant writer is a dedicated actor without a session or Owner rights.
Back up before migration. Keep compatible readers for committed effects.
A rollback refuses to remove the writer mapping while receipts depend on it.

Reconcile advertises automationVersion 1 independently of developmentVersion.
A ready local device opts in at register and each renew with automationVersion
1 and capabilities ["ticket.review","automation.prompt"]. Keep the original
device heartbeat. POST /assistant/v1/automation with the same bearer, Origin,
deviceId, projectId, instanceId, generation, leaseId, requestId and
automationVersion plus automation (up to 64 KiB, envelope 256 KiB).
Use action claim. An idle response has no inputs. Otherwise use assignment
(step identity, holder and expires_at), prompts, title and optional description.
Use action renew or submit with run_id and submission (the step identity only,
plus output for submit). A step lasts 45 seconds. Reclaim increments generation.
After 8 issued attempts the run pauses. A new registration invalidates
uncommitted work. A lost submit is checked with action reconcile, run_id and
the original requestId before replay. Accepted returns no model input. A
different payload conflicts. 403 means access denied, 409 a stale or changed
step, 422 invalid output. No automatic transfer or silent provider fallback.
Owner run history exposes wait_reason including device_offline, renew_grant,
device_restarted, device_incompatible or step_expired.

## Candidate planning

A planning revision has exactly four linked steps, `load → analyze → lookup → plan`.
Hub freezes both prompt sources and reserves the breakdown group per ticket
requirement. Existing label recipes keep their semantics. For Assistant, grant
all four actions and the fields title, description, prompt, instructions,
requirements, relations and candidates for the exact revision and model.

Load records the task version, snapshot, published instruction revision,
parent and up to 100 visible children. Read step context for the approved
requirements. A valid analysis with ready=false waits in needs_input.
Lookup ranks up to 20 other unarchived tickets by matching title terms
(including adjacent Han characters) within the target project. Only ID,
title and state are returned. This is a shortlist, not exhaustive matching.

Plan accepts 1–12 unique items with a title (up to 200 characters), 1–10
acceptance strings and a duplicate_reason. Each explanation and criterion
is limited to 1024 bytes. Optional duplicate_of must refer to a returned
candidate or child. Exact normalized title matches require the matching ID.
Extra actions and target fields are rejected. Example output

```json
{"items":[{"title":"Export CSV","acceptance":["Include the header row"],"duplicate_reason":"Existing export supports JSON only"}]}
```

On submission Hub rechecks current access, parent eligibility and inputs.
Inspect recompute_required for changed fields, snapshots, row revisions and
bounded acceptance previews or instruction versions. Retry with current cursor
and reason after correction. The assigned caller retries its run and the owner
can retry a granted device run. A candidate-only change resumes at lookup.
Other material changes restart at load. Prior analysis stays in events.
Unrelated changes are recorded without discarding the analysis.
Read `progress.planning.plan` at plan_ready. No child is created.

## Applying a plan

Append `create` and `label` to the four planning steps. Each input names
the immediately preceding step. Every project sets a valid label,
`max_children` (1–12), and `mode`. Interactive execution uses the current business registration
or the legacy revision permission. Unattended grants must include both new
actions.

* `suggest` stops at plan_ready without business writes.
* `confirm` waits at waiting_confirmation. Only the authenticated owner
  can send confirm to the board run endpoint with the ticket ID, run ID,
  current cursor, request ID and reason. This releases the frozen batch.
* `auto` releases the batch under the preauthorized revision.

While ready, the assigned caller sends next with the observed cursor.
Each call commits at most one child or the final parent label. A device
claim pumps one such transaction while waiting_device. An idle reply
contains no AI job. Poll again at the normal interval. Inspect progress.batch
for stable item_key, ticket_id, status and receipt. Child events use
`step_id/item_key`. Fetch the latest cursor after reconnect. Replay a lost
request with the same key. Pause, resume, retry and cancel require the current
cursor and reason. Cancel retains committed rows.

Exact matches across the unarchived project and declared duplicates are
skipped. A changed parent, candidate set or missing label stops writes.
After a partial batch inspect reconcile_required. Retry rechecks existing
children and the frozen inputs before proceeding. If incompatible, cancel
and review the corrected requirement separately. A retry never reopens an
ancestor, claims a child or marks a ticket complete.

## Summary and notification

The eight-step variant adds `summary` (Waza or Combo) after label and
`notify` after summary. Each mapping needs a named channel. Device grants
also require outcomes, summary and notify. The summary step sees only
an ordered list of outcome states and its approved prompt. Return integer
counts, e.g. `{"created":4,"skipped":1,"unconfirmed":0}`. Hub rejects any
mismatch and constructs project-relative links from actual receipts and
matches. No free text, model URLs, ticket bodies or credentials go to the
receiver.

No receiver is enabled by default. An operator can bind one local adapter
via WUMODE_AUTOMATION_RECEIVER, for example
`{"project":"<project UUID>","channel":"local","endpoint":"http://127.0.0.1:8085/notices"}`.
Only that project and channel can use this fixed loopback endpoint. No proxy
or redirects. The adapter receives POST /notices/{key} with Idempotency-Key,
key, summary and items. A 2xx acknowledgement contains the matching UUID key,
state accepted or confirmed and a UUID receipt. GET at that path checks the
receipt by key. Both calls have a three-second timeout and 4 KiB reply limit.

The submit receipt records queued. Read progress.notice for the latest
state. Only the transaction committing queued → uncertain may send, outside
the lock. A lost response triggers a receipt lookup. Action delivery with
run_id lets the authorized caller drain a queued intent or check an attempted
delivery. An idle device poll can recover queued intents. The owner can check
an attempted delivery with ticket_id and run_id. Missing or invalid receipts
leave uncertain. Further calls only query, including after cancellation.
A confirmed receipt never reverses cancellation. Do not retry by creating a
second intent.

## Manage definitions and inspect runs

Open Automation from workspace navigation or the project board menu. The
owner can save a validated JSON draft, inspect an immutable revision, copy
it to a draft, preview, publish, activate or disable new triggers. Use the
project view to manage grants. Granting a device for new runs keeps the
backlog on hold. Explicit transfer covers unfinished label-triggered runs
in that project and revision. A controller cannot take over a caller lease.

Migration 92 adds the initially empty automation_managers table and lookup
indexes. Back up the database before migration. Rolling back removes these
grants and indexes. Existing caller and device permissions remain separate.
For legacy profiles only, the owner can POST to /app/board/automation
with CSRF protection and
`{"kind":"manager","project_id":"<project>","request_id":"<key>","version":0,"manager":{"session_id":"<session>","rights":["monitor"]}}`.
The session identifies a project actor. Replace the full rights list with
the current version, using [] to revoke. Owner options returns the current
versions. Rights are checked on each command and on replay.

Use the same CLI manage envelope as for caller operations, for example

```json
{"kind":"automation","task":{"action":"admin","admin":{"kind":"capabilities"}}}
{"kind":"automation","task":{"action":"admin","admin":{"kind":"trace","ticket_id":"<child>"}}}
{"kind":"automation","task":{"action":"admin","admin":{"kind":"run","request":{"action":"get","ticket_id":"<source>","run_id":"<run>","cursor":0}}}}
```

Supply request_id on the outer envelope for writes. Use the authenticated
project with live read and plan:write access. The task limit is 64 KiB.

| Admin kind | Legacy rights | Input and output |
| --- | --- | --- |
| capabilities | session | current rights and protocol |
| catalog, get | edit | offset in pages of 50 records, or id and optional revision_id |
| draft | edit | id, version (0 for new), draft. Validates structure before saving |
| preview, simulate | edit | id and optional revision_id. Preview adds sample_label and sample_create, hit projects, missing mappings, possible writes, unknown AI steps, live and proposed entry points, changes and in-flight count |
| publish | edit + publish | id, version and draft preview digest |
| select, disable | edit + activate | id and version. Selection also requires revision_id and that revision's preview digest |
| history, pending | monitor | optional definition id, offset, 25 runs per page. Pending includes cancelled runs with unresolved deliveries |
| impact | edit | Waza or combo id. Returns referenced definitions within the selected project |
| trace, runs, matches | monitor | ticket_id and offset. Trace includes the source ticket and matching effect sequence, step and receipt |
| run | monitor | request with get, source ticket_id, run_id, cursor. Read the next 200 events after the last sequence |
| run | monitor + control | pause, resume, cancel, retry or supplement with current cursor and reason |

Edit includes access to referenced workspace Waza content. CLI definition
management is limited to definitions whose draft and all revisions are
confined to the authorized project. Workspace-wide definitions remain
owner-managed. Preview uses saved inputs only and performs no inference,
business mutation or delivery. Preview is advisory until version and digest
checks pass. Disable leaves pinned runs intact.

History is independent of the recent board timeline. Each view returns
steps, progress, event actors, controls and next_action. Use the original
source ticket from trace for controls. Supplement uses the reason as the
missing planning input and records the intervention. Only the original
caller can claim ready_ai via next. Device runs return to the authorized
device. Creation confirmation and device transfers remain owner operations.
