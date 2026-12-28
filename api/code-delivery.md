# Code ticket delivery

## Ticket links

Migration 99 adds separate association, observation and scan tables. Back up
these tables before reverting the migration. Stop polling and roll back Core
and the PWA first. No command here changes GitHub protection or closes a ticket.

Open a code ticket and choose **Link an existing PR**. For headless use,
pass this object to `wumode --project PROJECT_UUID business workspace.link_pull`
on the authorized registration, replacing the example UUIDs and URL.

    {"request_id":"11111111-1111-4111-8111-111111111111","input":{"ID":"22222222-2222-4222-8222-222222222222","TicketID":"33333333-3333-4333-8333-333333333333","Body":"https://github.com/example/demo/pull/42","Note":"Work started before tracking"}}

Omit Note for a started task. A reason records a backfill at the current time.
Use a new request ID with empty input for `workspace.recheck_pulls` and send
`{}` to `workspace.pull_links` to read back links and dated checks. Retry
uncertain writes with the original input and IDs. The owner UI uses the same
operations through POST /app/board/workspace and GET /app/board/workspace/pull-links/PROJECT_UUID.

Set WUMODE_TICKET_SCAN_PROJECT to one approved project UUID for optional
read-only polling. The default is off. Updated heads since the last complete
scan are checked first. Recheck all open PRs for the bound target, including
unchanged heads, to detect revocation and shared commits. Retry after five
minutes on errors or an hour on rate limits. Decisions are observations for
the binding, target, policy revision, SHA and PR-to-ticket mapping at that
time. Relink after a head or policy change. A missing or conflicting link
fails verification. Unavailable data cannot generate a new success.

The isolated writer fixture uses wumode/ticket-v1, success or failure, and
only metadata read and commit status write for one repository. No production
writer is wired. The shared GitHub Actions identity cannot distinguish
different workflows. A future pilot requires an independently verified App,
target and rollback test. Never infer enforcement from a local check. GitHub
can reuse a status across PRs with the same commit, even while Hub is offline.

## Reading delivery evidence

Remote v1 `evidence` and the owner trace expose `Deliveries`. Match `Completion` to the execution result or group decision, then read `Git.Merges` for each PR, head, result and contribution. A group has an empty execution ID. `Current` requires a done ticket, latest snapshot and recorded repository binding revision. Ordinary results must match the assignment epoch and completion snapshot. Group decisions must match the ticket row version. Older proofs lacking these links remain historical.

An outcome carries `CurrentCriteria` only when its completion matches the latest ticket snapshot and assignment (or group version and Git snapshot). The acceptance summary matches criteria by ID, keeps explicit waivers and removals separate, and leaves ambiguous evidence unverified. Historical reports remain readable. This field does not confer deployment status.

`Observations` keeps the full ledger. `CurrentObservationIDs` selects records for the exact project, ticket, execution, snapshot and digest, repository binding and revision, target ref and final result SHA. Without a delivery only commit-free observations for the latest snapshot and execution can count. `Missing` lists dimensions without current evidence. A current merge supplies integration alone. Check each observation’s source and outcome separately. Missing CI, acceptance, deployment or runtime data is unknown. Remote v1 does not impose the in-process board policy as an additional completion gate.


Apply migration 30 before deploying both the PWA and Core. Existing captures retain their prior general type. New captures remember the default at creation. A downgrade refuses to drop code capture types. Restore a compatible backup when rolling back.

Use the board editor to select Code, a work branch and an optional target (defaults to the project integration branch). A general task remains available even in a code project. Publish instructions and bind GitHub in Projects & documents before preparing a code task. The repository URL alone is insufficient for verification.

Remote v1 uses the existing JSON stdin commands. Read overview for the bound numeric GitHub repository ID and context for ticket.work_branch and ticket.target_branch. Use the same version, snapshot, session and request ID rules as general tickets. Supply workspace_report on start, for example

    {"checkout":"isolated-worktree","github_id":42,"branch":"feature/demo","target_branch":"release","base_commit":"cccccccccccccccccccccccccccccccccccccccc","dirty":false}

The checkout is an agent report. The service validates its fields, not the contents of the local filesystem. Report progress normally. On complete include summary, criterion evidence and merges (one to ten distinct PRs for this work branch). For example

    [{"pr":7,"head":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","result":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]

Use the pushed PR head and the provider merge SHA. The last result is exposed to dependants. The server verifies each GitHub PR against the active repository, source and target branches, and checks current reachability from the remote target. Fork PRs are unsupported. Provider outages leave the task open. Retry uncertain deliveries using the original request and key. Never send provider credentials in these fields.
