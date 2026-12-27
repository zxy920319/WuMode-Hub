# Hub session activity

Hub records [Activity v1](activity.md) observations in migration 00082. The
read model is rebuilt on demand from PostgreSQL. There is no in-memory
session registry to synchronize after a restart.

## Remote API

Use the normal `POST /remote/v1/manage` bearer, version and project/session
envelope. The authenticated collaboration session supplies the actor, device
and provider. Keep `native_id` in the existing authentication envelope only.
Do not log request bodies. The activity task is limited to 4096 bytes.

| Kind | Scope | Task | Response in `context` |
| --- | --- | --- | --- |
| `activity_observe` | `execution:report` | One v1 event with `event_id` equal to envelope `request_id` | `{"accepted":true,"event_id":"…"}` |
| `activity_snapshot` | `read` | Optional filters, e.g. `{"state":"waiting","limit":10}` | Page below, restricted to this project |

The observation accepts no ticket, execution, device, profile or text
fields. A retry in the same authenticated session and grant with identical
content returns the same acknowledgement. Reusing an event ID or a stream's
generation/sequence for different content returns HTTP 409. Malformed
observations return 400. Acknowledgement only means the event was recorded.
For example, `session_end` never calls the business session termination
operation, releases assignments, changes tickets or closes executions.

## Execution review

Read `GET /app/board/activity?project_id=<uuid>&ticket_id=<uuid>` as an owner. For the same view in an authorized project pipe `{"kind":"activity_snapshot","task":{"ticket_id":"<uuid>","limit":5}}` to `wumode --project <uuid> manage`. Limit is 1–10 executions. Offset pages older runs. The activity panel in a ticket opens this projection on demand.

Activity v1 has no per-event execution ID, tool name or retry flag. Attribution is explicitly inferred only for a named turn with one parent start and a single unambiguous session execution covering the whole observed turn. Exclude overlapping assignments and unrelated children. Session-only activity, expired grants and unbound turns contribute nothing, even to counts. A stale live snapshot cannot prove present activity. Historical spans refer to observation IDs and never extend to now. Reload on activity invalidation.

Within a generation and child, pair each call alias independently. Count a retry only after a failure of that same call in the same turn. Report tool and child time, explicit waits, their overlap and the union of both. Whole turn duration is context only. Incomplete intervals add no invented duration. A run returns at most 2,000 observations for pairing, flagged when truncated. Consult the indicated progress receipt and existing ticket evidence separately for outcomes. No new collection or raw text storage.

To exercise the real session comparison on Windows, build the Web bundle, use disposable PostgreSQL and set WUMODE_TEST_BUSINESS_EXE to the installed CLI's absolute path and WUMODE_TEST_EXECUTION_REVIEW to 1. Run `go test -count=1 -run ^TestBusinessSessionCLI$ ./cmd/core`. A temporary device claims and starts a fixture, the CLI replays four synthetic callbacks, and Edge compares the authorized response and rendered execution with the CLI read. No live hooks are installed.

## Snapshot

Owners can also use `GET /app/board/activity?agent=codex&limit=10` with
their browser session. This returns the page directly and supports
workspace-wide results. Both interfaces accept `project_id`, `device_id`,
`session_id` (Hub UUIDs), `agent` (provider), `state` (activity),
`limit` (default 10, maximum 100) and `offset` (default 0).

1. Restrict results to live authorized sources and matching identities.
   Archived projects, revoked devices and revoked or expired source grants
   are excluded. Filter before deduplication to avoid cross-project leaks.
2. Within each project/session/child, use the latest generation and sequence
   up to the first terminal event or disconnect. Keep the latest activity,
   tool and heartbeat signals separately so heartbeats cannot hide work or
   renew the activity TTL.
3. Group bindings of the same device, provider, native conversation and
   optional child. Use the most recently observed binding for display.
   Never send the native comparison key to readers.
4. Return `as_of`, `registered` (observed streams before state filtering),
   `total` and `counts` by activity after state filtering but before paging,
   and `items` sorted by last contact descending with stable session and
   child tie-breaks. Children count separately. Optional `valid_until`
   gives the earliest upcoming activity expiry among all matching streams
   before paging, excluding ended streams.

Each item has the Activity v1 projection, `device_id`, `agent`, optional
`child_id`, `last_event` and its Hub `received_at`. An unobserved timestamp
has the Go UTC zero value. A heartbeat can update `last_contact` while
`last_activity` and `last_tool` remain unchanged.

Each entry in `bindings` has `project_id`, `session_id` and `tickets`. The
ticket list may be empty. Child streams do not inherit parent assignments.
Ticket entries include `ticket_id`, `ticket_state`, `current` and, where
applicable, `execution_id`, `execution_state`, `last_report` (request ID
and time), `last_verified_at` (latest passing provider evidence for that
execution) and `block` (current formal block event version and time).
Historical executions keep their own reports after handoff. Resolve details
through existing authorized ticket and evidence APIs. Progress summaries,
block reasons, evidence bodies and local paths stay out of activity data.

The owner board stream sends an `activity` invalidation for inserts and
revocations. Refresh after reconnect, on relevant board changes and at TTL
expiry. No stream message is needed for time alone to change a projection.

### Control Center filters

The owner board response also includes optional `devices` (device UUID to
display label) and `agents` (provider names) for the authorized selection
before state filtering and pagination. The remote API does not include
these labels. The control center reads session data only when its session
view is open. It reuses the authenticated board stream and fetches ticket
details on demand. A session, device and provider must all match before
showing handoff or launch controls. Session availability does not establish
device or service health.

### Home Assistant health

The owner session view separately reads `GET /app/board/home-health` while
visible. There are no query parameters, remote grants, service calls or
database writes. A slow or unreachable Home Assistant cannot delay session
queries. The response is private and not cached.

Leave both settings unset to disable this source. To enable it, configure
`WUMODE_HA_ORIGIN` (HTTPS origin or `http://127.0.0.1:8123`) and
`WUMODE_HA_TOKEN_FILE` (protected file containing a dedicated read token)
on Hub before startup. The reader never follows redirects. Only the nine
Home host monitor states are requested via GET, with a shared four-second
deadline. For each of `rp4`, `pc` and `rp5` the entities are
`binary_sensor.rp4_host_<id>_online`, `sensor.rp4_host_<id>_sample_time`
and `sensor.rp4_host_<id>_cpu_percent`.

`service` is `disabled`, `configuration_error`, `denied`, `unreachable`,
`partial` or `up`. Only the last two return `as_of` and `devices`. An
authorization failure suppresses all readings. Each device has an `id`,
`state` (up or unknown), `collection` (fresh, partial, disconnected, stale
or unknown) and optional `sample_at` and `cpu_percent`. A positive heartbeat
and a non-future sample younger than 75 seconds are required to show online
or CPU. A lost heartbeat cannot establish that the device powered off.
The panel refreshes every 15 seconds and on return to the tab. During an
outage it retains only the last sample times in the open view.

### Round display preview

The Control Center simulates a 1.28-inch display in a 240 × 240 CSS pixel
circle. This is a layout assumption, not a physical calibration or hardware
selection. Switching to the preview replaces the session panel. It reuses
the same authenticated activity reader, board invalidations and Home reader.
No new subscription, credentials, device registration or storage are needed.

Overview and Attention use counts across all matching sessions. Attention
combines waiting and error counts and shows both separately. AI work shows
the running count and up to two distinct running provider names from the
latest five observations. Long names are shortened visually. No project
labels, identifiers, ticket details or chat content are displayed on the dial.
Health shows HA reachability and each collector independently.

Activity loss or pending work takes priority over a health warning. Users
can inspect any face while a warning persists. Clearing the last warning
returns to Overview. Losing the owner connection unmounts both readers and
discards the displayed data. Reconnection reads fresh snapshots.
