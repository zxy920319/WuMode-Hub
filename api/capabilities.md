# Headless business capabilities v1

Run `wumode --project <project UUID> capabilities` with the same device selection
as the intended operation. The CLI negotiates `status.context.capabilities_version`
before issuing the read. Check the returned workspace, project, device and session
against the intended connection.
Clients using the RPC directly send `{"kind":"capabilities"}` through
`POST /remote/v1/manage` with the usual native session and project identifiers,
bearer and protocol headers. It requires project read access. Omit the ticket,
object, task and mutation key. The query creates no business records and changes
no grants. Normal session binding and grant auditing apply.

A response excerpt for a fully scoped project grant, workspace project creation
and no Automation manager rights follows. This example uses a legacy
registration without [business access](automation.md#interactive-caller-and-ticket-activity).
With business access the interactive administration checks derive from the
current grant. The Assistant grant remains owner-controlled.

```json
{
  "session_id": "928915c3-983b-49dd-a736-3a8b7896b741",
  "device_id": "9ae664e1-f26f-48dc-9da9-40741d44e346",
  "context": {
    "protocol_version": 1,
    "workspace_id": "135c122e-971b-4e06-9f8d-1d7383ffc960",
    "project_id": "f3196e67-e407-46da-8aae-3d3cc68ddc5c",
    "actor_id": "40e75552-c44b-44ed-85c6-99025c0b9a0a",
    "operations": {
      "board.overview": {"target":"project","status":"available","entry":"overview"},
      "projects.create_project": {"target":"workspace","status":"conditional","entry":"manage create_project","reason":"check_target","next":"Check the target state, version and business prerequisites before submitting."},
      "waza.list": {"target":"workspace","status":"denied","entry":"manage waza list","reason":"business_access_required","next":"Ask the owner to check this device and Agent in workspace access."},
      "automation.publish": {"target":"project","status":"denied","entry":"manage automation admin publish","reason":"missing_automation_right","next":"Check automation management rights for this actor and project."},
      "access.approve": {"target":"workspace","status":"owner_required","reason":"owner_only","next":"The owner must perform this action in the Web interface."}
    }
  }
}
```

## Interpretation

The keys identify actions. The first word of `entry` identifies the CLI command.
Subsequent words identify the JSON kind and nested action, never shell arguments.
For example `manage automation admin publish` identifies `manage` with
`kind=automation`, `task.action=admin` and `task.admin.kind=publish`.
`target` identifies the resource boundary. Workspace content such as ideas still
requires a valid connection through the selected project. Creating a project
does not grant access to it.

| Status | Meaning |
| --- | --- |
| `available` | The current identity can use this entry point. |
| `conditional` | Check the specific object, version, execution or service state. For example, discovery may return no callable active revision. |
| `denied` | The entry exists, but this identity lacks a required scope, Memory consent, session binding or Automation right. |
| `unsupported` | No Agent route. Issuing more scopes cannot add one. |
| `owner_required` | The owner has to make this decision. |

Use the machine-readable status and reason. Treat unknown actions or versions
as unverified. Refresh after changing the connection, target, rights or project
state. Execution always rechecks permissions, object visibility and domain gates.
The report contains neither credentials nor automation definitions.

An older status response without the negotiated version means the query is
unsupported. A failed connection or 503 means availability is unknown.
401 with `machine_code=unauthorized` means an unknown credential.
`credential_inactive` covers revocation, expiry or an ended session.
403 signals a rejection and 404 an unavailable target.
Do not infer missing permissions from offline or unsupported responses.
Diagnostics must leave pairing and configuration untouched.

## Client handoff and recovery

Keep the machine output of `status` and `capabilities` as JSON. The official
skills explain the current target and outcome to the user. On both reads
compare the top-level `device_id` and `session_id` and the project's
`context.workspace_id` and `context.project_id`. Use the live capabilities
`context.actor_id` to identify the registered Agent. The local tool name
and the native session label cannot establish that identity.

- A successful status authenticates the connection. Only
  `context.business_access=true` establishes workspace access. Keep the
  original limits on a legacy registration even if all old scopes are true.
- When switching projects, reuse the selected registration and verify the
  target again. Respect `use_device_flag`. Do not guess between devices,
  silently replace a missing profile or change the checkout binding.
- With business access and `access_pending=true`, use the original connection
  for [project pickup](business-access.md). An occupied ticket instead needs
  the original conversation, a handoff or an eligible explicit continuation.
- For an inactive credential, stop and check its actual state in Hub. Do not
  announce revocation based on the 401 alone. Never retry as another Agent.

Run the following in a Windows checkout of WuMode-Cli. The tests use isolated
HTTPS fixtures, temporary protected profiles and temporary skill installations.

```powershell
go test ./cmd/wumode -count=1 -run 'TestAccess|TestInitPending|TestCapabilities|TestLifecycleOccupied'
```

The process test starts a new CLI process for each status and capabilities read
across two projects and two conversations. Check that the device and registered
actor stay fixed, each conversation retains its own session, and no pairing or
mutation occurs. The negative cases cover identity drift, offline and inactive
credentials, unsupported versions, pending pickup and task ownership.

## Coverage and regression checks

The server catalog in `cmd/core/capabilities.go` groups board and document
operations, project administration, files, ideas, automation, calendar, Memory,
Vault, Web-only workflows and owner controls. The [project health checks](project-health.zh-CN.md)
are listed under `assistant.projectHealth.*`. These browser actions use owner
sessions. The capability query does not invoke GitHub or contact devices.
For a full list use the live query.
For a source-level comparison run
`go test ./cmd/core -run TestCapabilitiesCoverage -count=1 -v`.
This compares navigation, board routes, multiplexed Web actions and remote
entry points with the catalog, prints known Agent gaps and fails on unclassified
entries. Extend the checks when adding a new routing convention.

For integration, set `WUMODE_TEST_POSTGRES` to a disposable database and
optionally `WUMODE_TEST_CAPABILITIES_EXE` to an absolute path to the matching
CLI executable. Run `go test ./cmd/core -run TestCapabilities -count=1`.
The test uses temporary identities, a loopback TLS Hub and an isolated CLI profile.

## Workspace prompts and combos

Run `wumode capabilities` and check `waza.list` and `combo.save` for the
intended device and project. A legacy grant with every project scope still
needs explicit workspace business access. Use the same CLI prefix and send
one JSON object on stdin to `wumode manage`. Read results from `context`.

```json
{"kind":"waza","task":{"kind":"list","query":"","offset":0}}
{"kind":"waza","task":{"kind":"get","id":"<prompt UUID>"}}
{"kind":"waza","request_id":"<new UUID>","task":{"kind":"save","id":"<new prompt UUID>","title":"Review","body":"Review this draft.","version":0}}
{"kind":"combo","request_id":"<new UUID>","task":{"kind":"save","id":"<combo UUID>","title":"Review cycle","steps":["<first prompt UUID>","<second prompt UUID>"],"version":0}}
{"kind":"combo","task":{"kind":"get","id":"<combo UUID>"}}
{"kind":"combo","request_id":"<new UUID>","task":{"kind":"delete","id":"<combo UUID>","version":1}}
```

Replace placeholders with actual UUIDs. List either library in pages of 25.
Increase offset by 25 until the returned array is shorter. Search matches
titles and, for prompts, the full body without regard to case. Use
`waza choices` (task kind `choices`) for the title and ID index.
Read all pages before deduplication. Reuse an existing ID when the intended
text already exists. Save the full updated record with its current version,
including the full ordered ID list for a combo. Get the record again to
verify text and order. A combo get expands each reference to its latest
version. Publishing an automation pins a separate snapshot.

Use delete with the current version for either kind. Removing a combo keeps
the prompts. A referenced prompt cannot be removed (422). A stale version,
missing step or reused key with a different payload yields 409. Refresh
before editing. Retry a lost response with the same project, session,
request ID and payload. After a session or project change, reconcile by ID
first. An expired or revoked credential cannot replay a receipt. No browser
cookie or Owner impersonation is used.

The browser finder, private wishes and recent records use owner-only workspace operations
`board.find`, `board.wishes`, `ideas.idea_recent`, `memory.personal.note_titles` and
`memory.personal.open_note`. They expose no new agent command or grant.
