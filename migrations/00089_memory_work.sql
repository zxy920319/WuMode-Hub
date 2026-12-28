-- +goose Up
-- Project state never contains private owner entries.
ALTER TABLE personal_memory_versions ADD COLUMN context_hint text NOT NULL DEFAULT '';
ALTER TABLE personal_memory_versions ADD COLUMN origin text NOT NULL DEFAULT '';
CREATE TABLE memory_erasure_roots(workspace_id uuid PRIMARY KEY REFERENCES workspaces,volume text NOT NULL);
CREATE TABLE memory_settings (
 workspace_id uuid NOT NULL REFERENCES workspaces, scope_id uuid NOT NULL,
 mode text NOT NULL DEFAULT 'off' CHECK(mode IN ('off','candidate','auto')),
 enabled_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 preferences boolean NOT NULL DEFAULT false, revision bigint NOT NULL DEFAULT 0,
 PRIMARY KEY(workspace_id,scope_id)
);
CREATE TABLE memory_proposals (
 workspace_id uuid NOT NULL REFERENCES workspaces, scope_id uuid NOT NULL,
 id uuid NOT NULL, creator uuid NOT NULL, submitted_by uuid NOT NULL, payload jsonb NOT NULL,
 fingerprint text NOT NULL, status text NOT NULL DEFAULT 'pending', created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,scope_id,id), UNIQUE(workspace_id,scope_id,fingerprint)
);
CREATE TABLE memory_actions (
 workspace_id uuid NOT NULL REFERENCES workspaces, scope_id uuid NOT NULL, actor uuid NOT NULL,
 request_id uuid NOT NULL, digest text NOT NULL, item uuid NOT NULL, result jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(workspace_id,scope_id,actor,request_id)
);
CREATE TABLE memory_events (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, id uuid NOT NULL,
 actor uuid NOT NULL, session_id uuid NOT NULL, lesson uuid NOT NULL,
 revision bigint NOT NULL, commit_sha text NOT NULL, kind text NOT NULL, event_ref text NOT NULL,
 evidence text NOT NULL, outcome text NOT NULL, note text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
 PRIMARY KEY(workspace_id,project_id,id)
);
CREATE UNIQUE INDEX memory_evidence_once ON memory_events(workspace_id,project_id,lesson,kind,evidence)
 WHERE evidence<>'' AND kind IN ('support','feedback');
CREATE UNIQUE INDEX memory_event_once ON memory_events(workspace_id,project_id,lesson,kind,event_ref)
 WHERE kind NOT IN ('support','feedback','review');
CREATE INDEX memory_review_history ON memory_events(workspace_id,project_id,event_ref,created_at DESC) WHERE kind='review';
-- The source retains its identity and active Space bindings across a cutover.
-- Zero is reserved for a native local library without a GitHub origin.
ALTER TABLE memory_sources DROP CONSTRAINT memory_sources_repository_id_check;
ALTER TABLE memory_sources ADD CONSTRAINT memory_sources_repository_id_check CHECK(repository_id>=0);
CREATE TABLE memory_local_refs (
 workspace_id uuid PRIMARY KEY REFERENCES workspaces, source_id uuid NOT NULL,
 baseline text NOT NULL, head text NOT NULL, writable boolean NOT NULL DEFAULT false,
 FOREIGN KEY(workspace_id,source_id) REFERENCES memory_sources
);
CREATE TABLE memory_writes (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL, request_id uuid NOT NULL, actor uuid NOT NULL,
 lesson uuid NOT NULL, revision bigint NOT NULL, parent text NOT NULL, commit_sha text NOT NULL,
 path text NOT NULL, state text NOT NULL, fingerprint text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(workspace_id,commit_sha), UNIQUE(workspace_id,lesson,revision),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id)
);
CREATE UNIQUE INDEX memory_one_writer ON memory_writes(workspace_id) WHERE state='pending';
-- +goose Down
ALTER TABLE memory_sources DROP CONSTRAINT memory_sources_repository_id_check;
ALTER TABLE memory_sources ADD CONSTRAINT memory_sources_repository_id_check CHECK(repository_id>0);
ALTER TABLE memory_actions ADD CONSTRAINT preserve_memory_actions CHECK(false);
ALTER TABLE memory_events ADD CONSTRAINT preserve_memory_events CHECK(false);
ALTER TABLE memory_proposals ADD CONSTRAINT preserve_memory_proposals CHECK(false);
ALTER TABLE memory_writes ADD CONSTRAINT preserve_memory_writes CHECK(false);
ALTER TABLE memory_local_refs ADD CONSTRAINT preserve_memory_refs CHECK(false);
ALTER TABLE memory_settings ADD CONSTRAINT preserve_memory_settings CHECK(false);
ALTER TABLE personal_memory_versions ADD CONSTRAINT preserve_memory_context CHECK(context_hint='' AND origin='');
ALTER TABLE personal_memory_versions DROP CONSTRAINT preserve_memory_context, DROP COLUMN context_hint, DROP COLUMN origin;
ALTER TABLE memory_erasure_roots ADD CONSTRAINT preserve_memory_erasures CHECK(false);
DROP TABLE memory_events, memory_actions, memory_proposals, memory_writes, memory_local_refs, memory_settings, memory_erasure_roots;
