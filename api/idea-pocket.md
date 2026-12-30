# Idea Pocket metadata

Use the existing authenticated remote manage endpoint. The project selects the session. All readers in the workspace share the same Idea IDs, including archived items. No project membership check applies to individual Ideas. This endpoint neither reads referenced resources nor creates tickets.

- Send `kind=idea_get` and `object_id` with read access. An unknown ID returns 404.
- Send `kind=idea_write` with plan:write, a client-generated UUID as object_id, a fresh request_id and row_version 0. Example task payload is `{"original":"My first idea","tags":["draft"]}`. The first nonblank line supplies up to 80 Unicode characters for a missing title. Keep the original unchanged.
- For updates use the returned version as row_version. Send only changed task fields from title, summary, tags, pinned and status. Status accepts Inbox, Active, Parked, Realized or Archived. These values do not trigger work. Original cannot be replaced.
- Success returns context with id, version, original, title, summary, tags, pinned and status. Retry an uncertain write in the same session with the identical request. A reused key with different content returns 409. On version conflict use the returned version and read current data before reconciling. Invalid patches return 400.

## Storage

Back up PostgreSQL before applying migration 57. Current metadata and an event snapshot commit in the same command transaction. The event records the request ID, session and actor. Roll back application code while retaining the additive tables if data exists. The down migration refuses to discard populated records. Verify restoration on an isolated database before any production upgrade.

## Context and history

Supply one note per idea_write patch. Example payload is `{"note":{"section":"insights","kind":"dissent","text":"Is an Experiment necessary?","attribution":"user"}}`. Attribution names the speaker. The authenticated writer is recorded separately. Optional occurred is RFC3339 and defaults to recording time. Other fields remain intact.

Sections are origin, understanding, insights, questions, resume and decisions. Kinds include fact, hypothesis, suggestion, dissent, thought, feedback, candidate and decision. A decision needs user attribution and a shared source excerpt. Missing or unverified evidence produces a candidate. Only include workspace-public text. Do not copy restricted references. Mark a lost source with unverified=true in a correction. Use corrects with an active note version to replace it, or kind withdraw with a reason to retire it. Withdraw an invalid decision before recording a new candidate.

Read by object_id with idea_brief (five latest entries per section, 240 characters each, truncated flag), idea_get (full), idea_version (exact_revision) or idea_history (descending pages of 25, pass the last version as before_revision until empty). Read both base and current versions on conflict. Never silently replace a concurrent decision.

## Relationships

Migration 58 adds versioned links. Back up before upgrade. Keep the table when reverting application code because populated links prevent downgrade.

Use idea_write with a link patch, for example `{"link":{"kind":"derived","target":"SOURCE_UUID"}}`. On creation supply original with just the necessary background. Do not copy source history. Each patch changes the source Idea version. To unlink repeat kind and target with remove=true. Use idea_links with object_id for current outgoing and incoming Idea edges. Use src for edits. Removing a link retains both endpoints.

- related is symmetric. derived points to the original and part to the parent. Neither can form hierarchy cycles.
- project uses the current project UUID. Add another by selecting that project with its own write grant. This never changes visibility of shared Idea text or history.
- spec, ticket and conversation target existing project objects. source and outcome require a new reference UUID and a label. Optional address must be HTTP(S), without credentials. References are returned only in their project session. An Outcome records a result without changing status, execution or delivery.

## Search

Call idea_search with optional task fields query (literal case-insensitive substring), project (UUID), tag, status and limit (1–100, default 25). Set offset on the request. The response context contains total and items with ID, title, summary, version, projects, tags, status, pinned and updated_at. Unspecified status hides Archived. Search includes original text and active note text. Empty results should prompt broader filters. Never write based on an ambiguous name.

Migration 59 adds a two-character GIN index with exact substring verification and an ordering index. Single-character queries use exact matching. Order is pinned first, newest update first, then ID. Restart pagination after edits. Downgrade drops only these indexes and helper functions.

## CLI handoff

Check status.context.idea_pocket for version, read and write. The distributed WuMode-Cli `cmd/wumode/skills/wumode-ideas/guide.md` includes end-to-end examples for manage. Send idea_export with object_id and optionally exact_revision. Save context.markdown as UTF-8. It identifies an offline snapshot and includes the six sections, provenance and visible outgoing links at that revision. Review before sharing. Common credential markers and URL query strings are suppressed, which cannot identify all private prose. Never put secrets into an Idea.

## Browser

Open #ideas or #ideas?project=UUID. A selected project is offered on capture and can be unchecked. The signed-in owner uses POST /app/board/ideas with the same JSON requests, session and X-CSRF-Token. The response is the context value. project_id selects the reference or write project. Without it the Hub default project scopes command receipts only. The optional oldest search flag reverses update order within each pin group. Run WUMODE_IDEA_TEST=1 node apps/web/test/home.browser.mjs after building to exercise the desktop and phone layouts with fixture responses.

Select a title to open Context, Timeline, Related and Sources. Compare a previous version before correcting a note. Retractions keep the original version. Select the corresponding project to see protected references. Copy and download request the displayed version. The Markdown preview disables embedded HTML, images and active links. If another writer updates the record, review both versions before resubmitting a draft.

## Phase 2 · project provenance (migration 61)

The CLI and remote manage endpoint accept the same JSON. Run status first. With plan:write use idea_trace and supply a fresh object_id (stable link UUID), request_id and row_version (current Idea version). Example task with placeholders:

```json
{"idea_id":"IDEA_UUID","session_id":"CURRENT_SESSION_UUID","ticket_id":"TICKET_UUID","spec_id":"SPEC_UUID","spec_revision":1,"topic":"Capture","provider":"codex","first_message":"m1","last_message":"m5","speaker":"mixed","relation":"produced","availability":"unknown"}
```

Ticket and Spec are optional. A supplied Spec needs a real revision. Reuse a message range for distinct tickets. The session must be the authenticated writer's current project session. Provider and inclusive message IDs are declared pointers, never proof of live access. Use only a permitted topic label, not a transcript. Speaker is user, assistant, tool or mixed. Availability is unknown, available, unavailable, deleted or unsupported. Relation is produced, cites, adds or supersedes. For supersedes supply replaces with an existing active link ID on the same Idea. Ticket version is the row version at attachment. This operation never assigns work, modifies an Idea revision or starts execution.

With read access send idea_sources, object_id and task {"from":"ticket"}. Other origins are idea, session, spec and source. Page by offset in batches of 25. An empty page reports unknown. Only project-authorized metadata is returned, never raw messages. Old links marked superseded provide historical context only. For audit include history=true. Unlink with idea_untrace, link object_id, its recorded Idea row_version and a fresh request_id. Exact repeats replay the receipt, duplicate live edges or stale versions return 409. Reconcile via idea_sources. Keep migration 61 on application rollback whenever any link history exists.

## Local topic drafts

The distributed Witchup Skill selects evidence from mixed discussion. Run witchup idea-draft on stdin before network writes. This command works offline and does not read a profile. Its six-section JSON output contains only selected excerpts and attribution. Source quotes must match supplied messages. A draft cannot certify intent or prove a provider ID. Recheck original evidence before correcting a prior version. See TestIdeaDraft for an interleaved two-topic fixture with an unrelated weather message, an indirect rationale, an AI proposal and a user question.

## Memory recall
POST /api/memory/v1/ideas via memory ideas accepts project_id (CLI bound), query, optional concepts (up to 8 agent paraphrases, each term up to 512 bytes), limit 1–50 and include_shared (default true). Expanded lexical search uses live idea_keywords, not embeddings. Each hit has idea_id, version, title, reason (matching term), scope and source. Recheck idea_get before use. Snapshot identifies registry only. No link targets, history, restricted quotes or excerpts. Linked projects see one project hit. Shared includes Inbox for unclassified ideas, memory:global for explicit global applicability and memory:space/witchup or links to multiple Witchup products within the witchup Space. Archived and memory:off withdraw immediately. Index changes are transactional. Rebuild with REINDEX INDEX CONCURRENTLY idea_keywords outside a transaction. Hub lookup by ID works independently.

## Discussion capture
CLI manage discussion_task creates one ticket and its version-bound trace atomically under plan write permission. Supply new object_id and request_id, row_version 0, task.ticket (ordinary creation fields), task.reason, task.idea_version, task.trace_id and task.source (idea_trace fields without ticket_id, authenticated session inferred). Receipt contains ticket_key and context with trace_id, idea_id, idea_version and reason. Use one stable key per topic and separate prior idea_write receipt. Replay identical requests on uncertain delivery. Reconcile both directions with idea_sources. Existing ticket supplements use idea_trace, with replaces for corrections. No implicit Spec, claim or start.

## Ticket evidence
Check the session provider for authorized lookup and message IDs. Hub does not have a live transcript connector. Its capability response identifies live_provider unsupported and mode authorized_snapshot. CLI manage idea_evidence takes ticket object_id, offset (pages of 10) and task with optional question (literal phrase), speaker, first_message and last_message (exact range). It includes direct corrections with the same role filter. An empty result or missing snapshot does not verify a claim. Use idea_brief separately for shared background. Assessment superseded takes precedence over recorded status. Snapshot text, before and after are shared excerpts, not generated answers or independent provider verification.
Only the originating session with planning permission and explicit permission to share with project readers may send manage idea_excerpt with trace object_id, request_id, linked Idea row_version and task {"project_readers":true,"text":"exact quote","at":"2026-01-01T10:00:00Z","status":"objection"}. Optional before and after share a 2048-byte budget. Text limit 4096 bytes. Available user or assistant traces only. Status proposal, objection, unknown or user-only decision and correction. Common secret patterns rejected, manually exclude sensitive material first. No Memory indexing or client cache. Each read requires current project access. On removal or lost authorization use idea_untrace to erase the snapshot. No automatic upstream deletion notifications. Keep migration 63 until snapshots are withdrawn.

## Ticket context and portability
context with ticket_key includes optional idea_background.items (up to four, 8192 serialized item bytes). Pass next_offset as offset. Archived records show title and versions only. Resolve truncated fields via idea_get. A mismatch between linked_version and content_version needs review against current formal requirements and idea_history. No Memory, Git or transcript access is needed for background.
IdeaContent uses a stable Idea UUID and positive content version. Expected row_version on idea_write currently equals the content version, independently of ticket and trace versions. Success returns effective and content_version. HTTP 409 conflict requires a fresh read. pending_merge and git_sha are reserved for a future backend and never required here.
manage idea_portable with object_id returns a Witchup Idea v1 Markdown document with one JSON fence. Metadata includes idea_id, ordered versions from 1, each with original, current section entries, attribution, shared source, correction edges and last note when present. Project references identify kind, stable target UUID and applicable content version interval. Trace IDs require authorized online resolution. No raw restricted excerpts. This history-bearing migration format is distinct from idea_export, the offline reading copy. No production import.

The browser-only idea_recent read at POST /app/board/ideas accepts task with an optional project UUID. It returns one latest active idea globally or three for a specific active project, by update time regardless of pin order. Rows include id, title, saved_at and external. The original remains available through idea_get.
