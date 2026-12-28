# PostgreSQL storage tests

WU-017 and WU-018 provide isolated PostgreSQL repositories. The preview binary still uses memory. Nothing runs migrations on application startup.

## Reproduce

Use PostgreSQL 17.12 with UTF-8 and a disposable test database. Set `WITCHUP_TEST_POSTGRES` in the test process environment to a connection URL for an account allowed to create schemas. Never point it at an installed instance or production data. Run `go test -count=1 -v ./internal/adapters/postgres`. Without that variable the integration test skips. The Go Core PostgreSQL job supplies a temporary service for pull requests.

The test sets a unique search path per pool, applies embedded Goose migrations, checks revision and isolation rules, rolls back the migration, reapplies it and drops only the test schema. Down removes all tables introduced by that migration. Use it only on disposable data.

Regenerate the checked-in pgx/v5 queries with `sqlc generate` from the repository root using sqlc 1.29.0. Edit queries.sql, work.sql, devices.sql, outbox.sql, calendar.sql and the migration sources, then regenerate. Go module versions are pinned in go.mod.

## Boundaries

- Workspace and actor IDs scope project access. Composite foreign keys reject grants and publication authors from other workspaces. Callers must still authorize the operation and validate domain inputs before persistence.
- Versioned mutations return pgx.ErrNoRows for stale, missing or ineligible rows. Resolve visibility before translating this to an HTTP error. The queries accept a pool or transaction.
- Publishing normalizes line endings, snapshots draft content, hashes UTF-8 bytes and advances the current pointer in one SQL statement. Draft edits leave the current revision intact. Published history and context snapshots reject row edits and deletion.
- StoreSnapshot accepts canonical bytes produced by the context ledger. A duplicate digest for the same project and ticket keeps its original ID. Read it with FindSnapshot. The database checks the embedded ticket ID and hash. Resolving the ticket within the project remains the caller's responsibility until the ticket store is integrated.
- This slice excludes credential issuance, the transactional outbox, import and production cutover. No legacy credentials or data are copied.

## Execution storage

Migration 00002 adds the ticket ownership and state fields used for execution. The caller supplies authorized identities, project and ticket IDs, validated snapshots, and results that have already met the domain acceptance and merge gates. This adapter does not expose an HTTP endpoint. It stores attachment metadata only. Keep blob content, credentials and private drafts out of these queries.

- ClaimTicket compares the row version and requires an unclaimed ticket and active session. It changes ownership only. StartExecution checks the primary session and binds the snapshot to the same ticket and project. Additional collaborator registration remains in the domain layer.
- EndSession takes a session lock in a transaction before stopping active runs and releasing unfinished work. A new claim needs the updated ticket version. SubmitResult first locks the live session, actor and device, then commits execution completion, ticket completion and the result in the same transaction. Both paths lock the session before the ticket. Ticket rows reject direct deletion even before the first execution. It does not update parents.
- Receipts belong to executions so integration evidence can precede a result. Retrospectives store each report revision including source references. Payloads use JSON to preserve escaped characters. Session and execution bindings cannot be rewritten. Results, receipts, reports, attachment metadata and audit events reject updates and deletes.
- AuditAfter reads committed events by project position. Advance the cursor to the last row returned. Project-local counter updates serialize allocation through commit and roll back with failed writes. Audit records contain identifiers and actions, excluding report contents. External delivery is separate work in WU-019.

The integration test races two physical connections, releases and reclaims work, forces foreign key and audit failures, and compares twelve concurrent receipts with their audit entries. Goose DownTo(0) removes the test tables before a fresh Up. Dropping migration 00002 destroys its stored execution history. Use disposable schemas only.

## Transactional outbox and jobs

Migration 00003 stores the replay receipt and each queued message in the same PostgreSQL transaction as the command. No scheduler is started. The preview still uses memory.

1. Authenticate and authorize every call, including retries. Give `ExecuteOnce` a trusted workspace, project, actor, optional session, operation (method and concrete path), UUID key and validated JSON. Use the shared canonical JSON format with safe integer values. A matching retry returns the saved status, body and ETag with the replay flag. Duplicate object keys and unpaired Unicode surrogates return `ErrInvalidCommand` before any database access. A different valid payload for the same key returns `ErrKeyReused`.
2. Run database writes only through the supplied transaction-bound queries. Return a successful reply and zero or more messages. Each delivery key must be stable and unique within its project and topic. For reminders, include the occurrence, rule and channel. A duplicate delivery key on a separate command rejects that transaction. Never store credentials in responses or jobs.
3. Poll `Lease` for one project at a time. Each call recovers up to 100 expired leases or missed deadlines, then tries one due row using SKIP LOCKED. A worker can see pgx.ErrNoRows while other rows are locked or more recovery remains. Keep polling. Lease durations and retry delays use millisecond precision. Choose a lease longer than the provider timeout.
4. Perform external calls only after the lease commits. Send the same provider key on every attempt and scope it to the originating project and topic. Set ProviderIdempotent only when the provider guarantees deduplication throughout the retry window. Finish with the returned job, including its original version and token. ErrLostLease means the worker can no longer update this job.
5. Use RetryableFailure only for confirmed non-delivery. Unknown outcomes and expired leases without provider deduplication enter `unknown` for reconciliation. Safe retries are bounded by MaxAttempts and the optional deadline. Exhausted known failures become `dead`, overdue pending jobs become `missed`. Delivery never completes the originating ticket.

The integration suite tests rollback on duplicate enqueue, concurrent command replay, canonical payload mismatch, session isolation, a fresh pool, concurrent workers, expired and stale leases, retry delays, deadlines and uncertain delivery. Down discards jobs and receipts. Use only disposable schemas for migration rollback tests.

## Calendar storage (WU-047)

Migration 00005 adds a nullable civil due date to ticket_work. Existing tickets have no due date. ListTicketDue reads the authorized project in a half-open date range directly from those rows. SetTicketDue changes the same row version used by board operations and accepts a null date to clear it. A due date never creates a calendar item.

For independent entries use AddEntry and ChangeEntry with an authorized workspace and owner. Validate project visibility separately before attaching an optional project. The entry kind stays fixed. Civil timestamps use UTC as a container for wall-clock fields plus a separate IANA zone. All-day ends are exclusive. Only personal tasks complete directly. A recurring task stores the series rule, and each occurrence keeps an original recurrence key independent of its resolved instant. Reminder references must match the same owner and item.

Treat pgx.ErrNoRows on an edit as a failed write. After checking authorization, reload GetWork or GetCalendarItem and surface a version conflict for a stale client. Never retry by silently substituting the latest version. Expand a loaded recurring item with CalendarItem.Expand as described in [the recurrence contract](../../core/calendar/README.md). Use SeriesScope.Agenda for persisted schedules with exceptions. Delivery and UI are separate work.

Apply migrations before using the regenerated ticket queries. For rollback stop writers, back up due dates and calendar data, revert the binary and roll back 00005 together. Down drops calendar data and due dates. The disposable TestPostgres suite exercises up, down and reapply.

## Occurrence edits (WU-049, CAL-02)

Use an authorized SeriesScope. Agenda generates missing rows in a bounded window
under a series lock, then returns visible occurrences by scheduled local date.
The supported rules yield one original slot per civil date. The date key and
series identify that slot across time changes. Two independent slots may land
on one day after a move. An all-day occurrence has no scheduled instant.

SetOccurrenceStatus completes or skips only a pending occurrence at the supplied
version. Completion requires an instant. Reschedule checks both the occurrence
and series versions. A single move changes the schedule while retaining the
original key. A FutureRule starts a new rule on the selected original date,
including that date in its count. The time may change. The zone and all-day
mode remain fixed. Use a single move for a different date.

A replacement supersedes later rule boundaries. Earlier slots, terminal states
and other manual moves remain intact. Later generated pending rows are hidden
until Agenda reuses matching keys. Reminder consumers must check visibility,
status and version before delivery. Generic ChangeEntry can update series
metadata but cannot replace the schedule across history.

Migration 00006 adds segments, move and withdrawal flags, and permits an absent
instant for all-day rows. Stop writers and back up the database before upgrade.
For rollback after edits restore the pre-upgrade backup and matching binary.
Down is for disposable databases only. It discards rule boundaries and flags,
and supplies UTC midnight for old readers requiring a timestamp. This loses
exception semantics and must not be used to schedule deliveries.

## Calendar reminder worker (WU-050, CAL-04)

ScheduleReminder stores one reminder and its outbox job in a single ExecuteOnce
transaction. Use the same authorized queue project for personal items on every
retry. A project-linked entry must match that project. Supply a resolved UTC
due instant and a stable rule name per channel and occurrence. An identical
retry returns the job. A different due time under the same key is a conflict.
Use a new rule identity for a replacement after a schedule change.

Poll DeliverReminder per authorized workspace and project with a provider
timeout shorter than the lease. The generic Lease excludes calendar.reminder.
Supply an adapter that passes the stable delivery key unchanged and returns
only a non-secret receipt reference. The local tests use a fake sender.
There is no installed worker or external integration in this change.

Default grace is 24 hours and the attempt limit defaults to three. Only
confirmed non-delivery or a provider with idempotent delivery permits retry.
Check GetJob and calendar_delivery_attempts for status and per-attempt evidence.
A stale target version or reminder is suppressed as obsolete. Each lease starts
in preparation. Expiry during preparation permits a bounded retry, even for
non-idempotent providers. Immediately before calling the sender, the worker
marks dispatch started under the current lease token and version. From that
point a crash leaves uncertain delivery. PostgreSQL measures the remaining
time to the earlier of lease expiry and reminder deadline. The worker uses a
monotonic timer and reserves part of that budget to persist the result.
No sender completes a task.

Stop consumers and back up before applying 00007. Drain or isolate calendar
jobs before reverting the worker, since old workers do not filter the topic.
Down discards attempt history. Restore a matching backup for real rollback.

## Execution devices (WU-030)

Migration 00010 adds device registration separately from browser login. A device has a public identity, last observation and optional revocation time. A trusted caller registers an agent actor per instance and supplies its provider key and display label. The session's existing profile_id identifies that instance within its device. Provider names, labels and public IDs confer no authority. Credential issuance and grant checks belong to WU-031.

Register a checkout for the project and device before opening a session. Treat local_path as private opaque text. Only the owning device interprets it. Never normalize it, resolve it against the server filesystem or pass it to a server process. Use a new binding for changes to the checkout, branch or worktree flag. ResolveNativeSession takes the authenticated workspace, project, device, instance and actor along with the native ID. Registration and live work exclude revoked devices and disabled actors.

Before upgrading, finish or end existing sessions to release their work. Older rows remain readable and endable. Without a binding they cannot resolve, claim, start or submit. Open fresh sessions after registration. Rolling back discards the device registry, instance and checkout metadata and removes the live device checks. Restore a backup for recovery.

### Board updates

Migration 00104 keeps the generic `witchup_live` notification for older clients. On `wumode_live`, a transaction-local marker from SetTicketDue identifies calendar-only changes to unassigned todo/backlog rows. Only the matching ticket and original version qualify. Other mutations keep the ordinary board invalidation. The marker expires with the transaction.

An authorized owner socket can negotiate `wumode.due.v1` on `/app/board/stream`. Its frame is `due:<project UUID>:<ticket UUID>:<new row version>:<YYYY-MM-DD or empty>`. Apply it only to the same project and the preceding ticket version. Reconnect, missing tickets, conflicting versions, mixed notifications and paused editing reconcile through the full snapshot. Other views still treat the frame as a board invalidation. Without protocol negotiation, clients receive ordinary board updates. Rolling back 00104 restores generic notifications on both channels.

The project list includes Description for the overview. Fast capture returns the key in both ticket key headers. If the receipt is missing or ambiguous, check the original project and ticket ID before retrying. Workspace delivery summaries batch by project and use the same event replay as individual delivery views.
