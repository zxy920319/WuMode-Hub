# Personal memory · owner API

The Hub home page opens **My memories** without a selected project, Git
source or model. The same operations are available through POST
`/owner/personal-memory` with the normal owner session, matching Origin,
`X-CSRF-Token` and `Content-Type: application/json`. Responses use
`Cache-Control: no-store`. Project Memory tokens do not authenticate here.
Keep the owner session and private requests out of logs and shell history.

Migration 00086 stores original personal data in PostgreSQL. Include it in
workspace backups. Rebuilding the project index cannot reconstruct it.
Downgrade is refused while the table contains originals or history.

| Action | JSON fields | Success response |
| --- | --- | --- |
| list | Optional Query (literal substring of current title or body, 200 characters), Disabled (default false), Offset (multiple of 25) | Items and More, newest saves first |
| history | ID, optional Offset | Items and More, newest revisions first, including disabled versions |
| save | ID, RequestID, Revision, Category, Title, Body, Disabled | The saved entry including its new Revision and SavedAt |

Use the literal action name in the `Action` field. For a new entry generate
two separate UUIDs for ID and RequestID and set Revision to zero. Categories
are preference, habit, goal and note. Title and Body are nonblank and limited
to 200 and 16,384 Unicode code points respectively. Submit the full edited
entry without SavedAt. For a correction, disable, re-enable or restore,
use the **current** revision as the base and a fresh RequestID. Restoring
copies selected content into a new revision. Disabling hides an entry from
the default list and keeps all versions.

For an uncertain save, send `{"Action":"receipt","Receipt":"<original RequestID>"}`.
Check the returned ID and revision. Keep the draft if this check fails.
On a missing receipt (404), replay the save unchanged, including RequestID, to retrieve the
original result. A subsequent edit may already exist. Check history for the
latest version. HTTP 409 means a stale revision or conflicting request ID.
Keep the draft and compare before resubmitting. Malformed input returns 400,
missing authentication 401, failed origin or CSRF checks 403 and storage
failure 503.

Export JSON downloads the selected version locally in a
`{"format":"wumode-personal-v1","entries":[...]}` envelope. This first
increment supports explicit owner entries only. It does not collect
conversation data, publish to Git or inject entries into Agent context.
Permanent erasure and recovery of older backups are separate from disabling.

The owner-only read action note_titles returns two recent active note titles or up to eight matches for a nonblank Query (title or body, 200 code points). Each row contains id, saved_at, title, origin and external. No body is included. The owner-only action open_note takes ID and returns the current active note or 404. Both actions use the existing session and erasure checks.

## Notebook references

Use POST /owner/personal-memory with the current owner session and CSRF.
A session with `notebook` set to `write` supports reads and writes, `read` supports only reads. Missing or empty means use the original editor.
A business device with current Memory access can use `wumode manage` on the authorized project with `kind=memory_read`, `task.Scope=personal` and `task.Action=references`. For writes use `kind=memory_work`, PlanWrite, `Decision=explicit` and a fresh `RequestID` in task. Check capabilities before use. Example task:

```json
{"Scope":"personal","Action":"link_record","ID":"<note UUID>","Notebook":{"Kind":"project","Target":"<project UUID>"},"Decision":"explicit","RequestID":"<UUID>"}
```

Use `idea` for an idea. To remove only this pair send `unlink_record`. For `references` specify ID or Target, not both. Query and Offset page through 25 available matches, linked first. Read the original with its own permission. Devices see only their bound project in this picker. Workspace, actor and request key identify the existing memory receipt. Retry the identical task after an unknown result. A new edit needs a new key. The server stores only the pair, type and time. Forget purges the links. Disabled or archived endpoints disappear from results. Roll back with WUMODE_NOTEBOOK_MODE=read then off, retaining schema and data.
