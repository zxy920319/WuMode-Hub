# Document sources

Use project capability `board.document_sources`. Send `{"kind":"document_sources","task":{"query":"README.md"}}` to `wumode --project PROJECT manage`. The browser uses POST /app/board/document-sources with its existing CSRF session, project_id and the same task. The remote response wraps the result in context.

Each query rebuilds visible metadata without storing bodies or a shared result cache. Scope identity by workspace, project, source, kind and id. Git file IDs include the bound repository number and path. Only the integration branch is authoritative. Git names require project management access or the owner session and an available GitHub App. Memory requires independent access and a current index. The founder project and instruction can share the same UUID. Registry slugs and verified aliases are searchable on the project entry.

An empty query lists visible sources. Use task.document with an optional positive task.revision to look up a Hub document or pin a published revision. Draft is the optimistic row version. Published and pinned are revision numbers. Index and Git commit name distinct source snapshots. A missing section marked restricted, unavailable, stale or conflict cannot establish absence. Do not infer identity or merge by title. A plan must be rechecked before a write.
