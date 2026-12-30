# Document sources

## Apply and verify through the native source

- For Hub, open the original draft from the preview, or send manage with kind instruction or spec, object_id, row_version from draft, summary, title (empty for instructions), and a unique request_id. Use row_version zero and a new UUID only for an intentional new document. Publish separately with publish_instruction or publish_spec, a new key, the returned version and a change note. Re-read document_sources and history by object_id to verify both the draft and the immutable revisions. After lost delivery retry the identical payload and key. On conflict read the new draft before editing.
- Only a visible, existing WuMode Space architecture file is eligible for the new static edit path. Use memory work with Action architecture_update, Decision explicit, Origin set to the authorized document ID, Commit and Revision from the current source, Note with the reason, Body containing the full Markdown body including its heading without front matter, and RequestID. Owner calls also require Confirm. Delegated changes require business, Memory and project management and planning access on the adopted charter source project. No path, charter or membership changes are accepted. Other shared edits continue through existing native procedures.
- A saved_pending_index receipt is not proof of visibility. Retry the original request to reconcile pending work. Check GitHead, Head, Active, Commit and the authorized project read. For head_advanced compare the new version before any further edits. Losing authority prevents replay via the edit route.

## Track a repository edit

After a ready preview, use the existing Git workflow in the bound repository. Only primary Git items require a checkout. For FULL-SPEC.md select a source chapter, rebuild and check using plan.checks, and include regenerated files and manifest in the same PR. Check consumers of shared rules separately.

Pass task.pull with binding_revision, path, branch (work branch), base (original target SHA), head (work SHA) and optionally number (existing PR). Query the same branch and PR again after a lost response. This read-only check never submits a PR. The target is always the bound branch. For staged integrations verify the final PR to that branch. A branch alone is a candidate. Pending, closed and base_changed do not mean delivered. Visible requires a changed file in a merged same-repository PR reachable from the target with the same blob at the current tip. Merged_changed means the content differs or has since disappeared. A missing receipt is unverified. Recheck the binding and PR before retrying.

Review_audience warns about a matching basename. Different guides can coexist, so record the audience in the PR and keep both where appropriate. Check_upstream warns about a generated copy without a changed Markdown input. These hints do not authorize a write or block a PR.

## Find and preview

To preview a change before opening a file or worktree, pass task.intent instead of query. An optional task.ticket UUID must belong to this project. The browser and remote client share this read-only route. Each plan returns primary, review, generated or candidate items, a reason and native route, unknown coverage and source status. An unavailable or ambiguous plan never authorizes creation. A preview is not a permission grant. Follow the source's native write checks. The first routing vocabulary covers the WuMode shared architecture, design and charter, instructions, interaction rules, explicit paths and the reading copy. Other requests may need clarification.

Use project capability `board.document_sources`. Send `{"kind":"document_sources","task":{"query":"README.md"}}` to `wumode --project PROJECT manage`. The browser uses POST /app/board/document-sources with its existing CSRF session, project_id and the same task. The remote response wraps the result in context.

Each query rebuilds visible metadata without storing bodies or a shared result cache. Scope identity by workspace, project, source, kind and id. Git file IDs include the bound repository number and path. Only the integration branch is authoritative. Git names require project management access or the owner session and an available GitHub App. Memory requires independent access and a current index. The founder project and instruction can share the same UUID. Registry slugs and verified aliases are searchable on the project entry.

An empty query lists visible sources. Use task.document with an optional positive task.revision to look up a Hub document or pin a published revision. Draft is the optimistic row version. Published and pinned are revision numbers. Index and Git commit name distinct source snapshots. A missing section marked restricted, unavailable, stale or conflict cannot establish absence. Do not infer identity or merge by title. A plan must be rechecked before a write.
