# Project discovery for paired computers

Keep POST /assistant/v1/projects unchanged. POST /assistant/v1/project-summary uses the same device bearer, projectId, deviceId, instanceId and requestId as other assistant calls. A project ID or review grant alone never enables this read. Ask the owner to share this project's summary in the existing computer settings. Refresh after a binding or policy change and discard revoked entries. Never infer permission to run a tool.

Example with a GitHub binding

```json
{"schema_version":1,"project_id":"22222222-2222-4222-8222-222222222222","name":"Demo","repository":{"provider":"github","id":42,"full_name":"team/demo","target":"main","binding_revision":1},"policy":{"revision":1,"ticket":"recommended","delivery":"pull_request"},"instruction_revision":7}
```

An unbound project has `"repository":null`. A project without an explicit policy has `"policy":null` and keeps existing conventions. A revoked, archived or unauthorized project returns 403 without a summary. No URL, token, ticket or instruction content is included.

The authenticated owner may POST /owner/assistant with the usual CSRF token, projectId and action project-summary. To grant or revoke summary access use action summaryAccess with deviceId, requestId, summaryRead and summaryVersion from list. On conflict refresh list. To save preferences use action savePolicy with a fresh requestId and policy containing the current revision (0 when absent), ticket (optional, recommended, required) and delivery (inherit, pull_request). Required needs pull_request. Exact retries are idempotent. Stale revisions return 409. Re-read before changing again. This operation never edits GitHub rules. For new code projects suggest recommended and pull_request. Display real protection separately.

Migration 83 starts with read sharing disabled. Back up policies before downgrading. Down removes only the added policy history and read permissions. Older clients can continue using the ID list.
