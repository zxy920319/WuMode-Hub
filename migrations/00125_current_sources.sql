-- +goose Up
-- Keep original JSON bytes and checksums. Typed, indexed source partitions
-- are immutable evidence only. Credentials and executions are not imported.
CREATE TABLE workspace_evidence (
    workspace_id uuid NOT NULL REFERENCES legacy_imports,
    collection text NOT NULL,
    ordinal integer NOT NULL CHECK (ordinal >= 0),
    source_id text,
    record json NOT NULL,
    sha256 text NOT NULL CHECK (sha256 = encode(sha256(convert_to(record::text,'UTF8')), 'hex')),
    project_ref text GENERATED ALWAYS AS (record->>'project_id') STORED,
    ticket_ref text GENERATED ALWAYS AS (record->>'ticket_id') STORED,
    PRIMARY KEY (workspace_id,collection,ordinal)
) PARTITION BY LIST(collection);
CREATE TABLE ticket_sources PARTITION OF workspace_evidence FOR VALUES IN ('tickets');
CREATE TABLE acceptance_sources PARTITION OF workspace_evidence FOR VALUES IN ('closures','completions','results');
CREATE TABLE project_sources PARTITION OF workspace_evidence FOR VALUES IN ('projects','tool_manifests');
CREATE TABLE history_sources PARTITION OF workspace_evidence DEFAULT;
CREATE INDEX evidence_project ON workspace_evidence(workspace_id,collection,project_ref,ticket_ref);
CREATE INDEX evidence_lookup ON workspace_evidence(workspace_id,collection,source_id);

CREATE TRIGGER immutable_evidence BEFORE UPDATE OR DELETE ON workspace_evidence FOR EACH ROW EXECUTE FUNCTION protect_revision();
INSERT INTO workspace_evidence(workspace_id,collection,ordinal,source_id,record,sha256)
 SELECT workspace_id,collection,ordinal,source_id,record,sha256 FROM legacy_records;
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM legacy_records a FULL JOIN workspace_evidence b USING(workspace_id,collection,ordinal)
 WHERE a.sha256 IS DISTINCT FROM b.sha256 OR a.source_id IS DISTINCT FROM b.source_id) THEN
 RAISE EXCEPTION 'incomplete evidence migration'; END IF;
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW effective_repositories AS
 SELECT p.workspace_id,p.id AS project_id,coalesce(m.version,0) AS version,
 coalesce(m.canonical_url,'https://github.com/'||b.full_name||'.git',CASE WHEN l.record->'repository'->>'canonical_url' !~* '(^[a-z]+://[^/]*:[^/]*@|^https?://[^/]*@|[?#])' THEN l.record->'repository'->>'canonical_url' END,'') AS canonical_url,
 coalesce(m.integration_branch,b.canonical_branch,l.record->'repository'->>'integration_branch','main') AS integration_branch,
 CASE WHEN m.version IS NULL THEN b.revision ELSE m.binding_revision END AS binding_revision
 FROM projects p
 LEFT JOIN LATERAL (SELECT version,canonical_url,integration_branch,binding_revision FROM project_repository_settings WHERE workspace_id=p.workspace_id AND project_id=p.id ORDER BY version DESC LIMIT 1)m ON true
 LEFT JOIN LATERAL (SELECT full_name,canonical_branch,revision FROM repository_bindings WHERE workspace_id=p.workspace_id AND project_id=p.id ORDER BY revision DESC LIMIT 1)b ON true
 LEFT JOIN workspace_evidence l ON l.workspace_id=p.workspace_id AND l.collection='projects' AND l.source_id=p.id::text;

CREATE OR REPLACE VIEW ticket_number_plan AS
WITH source AS (
 SELECT w.workspace_id,w.project_id,w.id FROM ticket_work w
 UNION
 SELECT workspace_id,(record->>'project_id')::uuid,source_id::uuid
 FROM workspace_evidence WHERE collection='tickets' AND source_id IS NOT NULL AND record->>'project_id' IS NOT NULL
), candidates AS (
 SELECT s.*,p.project_key,r.record->>'key' old_key,
 coalesce(c.created_at,CASE WHEN pg_input_is_valid(r.record->>'created_at','timestamptz')
 THEN (r.record->>'created_at')::timestamptz END,
 (SELECT min(recorded_at) FROM audit_events WHERE action='ticket.registered'
 AND (workspace_id,project_id,subject_id)=(s.workspace_id,s.project_id,s.id)),
 (SELECT min(created_at) FROM context_snapshots WHERE (workspace_id,project_id,ticket_id)=(s.workspace_id,s.project_id,s.id))) born
 FROM source s JOIN projects p ON p.workspace_id=s.workspace_id AND p.id=s.project_id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(s.workspace_id,s.project_id,s.id)
 LEFT JOIN LATERAL (SELECT record FROM workspace_evidence WHERE workspace_id=s.workspace_id AND collection='tickets'
 AND source_id=s.id::text AND record->>'project_id'=s.project_id::text ORDER BY ordinal LIMIT 1) r ON true
), ranked AS (
 SELECT *,row_number() OVER(PARTITION BY project_id,old_key ORDER BY born,id) occurrence,
 old_key ~ '^[A-Z][A-Z0-9]{1,15}-([0-9]{3}|[1-9][0-9]{3,})$' AND right(old_key,4)<>'-000' valid
 FROM candidates
), numbered AS (
 SELECT *,coalesce(max(CASE WHEN valid AND split_part(old_key,'-',1)=project_key
 THEN split_part(old_key,'-',2)::numeric END) OVER(PARTITION BY project_id),0)
 + count(*) FILTER(WHERE valid IS NOT TRUE OR occurrence>1) OVER(PARTITION BY project_id ORDER BY born,id) seq
 FROM ranked
)
SELECT workspace_id,project_id,id,project_key,old_key,born,valid,occurrence,
 CASE WHEN valid AND occurrence=1 THEN old_key ELSE project_key||'-'||lpad(seq::text,greatest(3,length(seq::text)),'0') END ticket_key
FROM numbered;
DROP TABLE legacy_records;
-- Existing edges already have both composite ticket FKs. Keep them in place
-- and index reverse traversal. Move file ownership to the project, preserving
-- all verified bytes, IDs and the immutable trigger without a second copy.
ALTER TABLE legacy_ticket_links RENAME TO board_parent_edges;
CREATE INDEX board_children ON board_parent_edges(workspace_id,project_id,parent_ticket_id);
ALTER TABLE legacy_attachments RENAME TO project_attachment_blobs;
ALTER TABLE project_attachment_blobs DROP CONSTRAINT legacy_attachments_workspace_id_fkey;
ALTER TABLE project_attachment_blobs DROP CONSTRAINT legacy_attachments_pkey;
ALTER TABLE project_attachment_blobs ADD PRIMARY KEY(workspace_id,project_id,id);
ALTER TRIGGER immutable_legacy_attachment ON project_attachment_blobs RENAME TO immutable_project_file;

-- One receipt channel for both project and workspace decisions. This FK
-- establishes device identity, never a workspace grant.
ALTER TABLE business_pickup DROP CONSTRAINT business_pickup_workspace_id_device_fkey;
ALTER TABLE business_pickup ADD CONSTRAINT pickup_device FOREIGN KEY(workspace_id,device) REFERENCES device_consents(workspace_id,device);
ALTER TABLE agent_access_pending ALTER COLUMN expires DROP DEFAULT;
-- Only decisions still live at migration can move beyond the old queue TTL.
UPDATE agent_access_pending SET expires=(selection->>'Expires')::timestamptz
 WHERE expires>statement_timestamp() AND (selection->>'Expires')::timestamptz>statement_timestamp();

-- +goose Down
ALTER TABLE agent_access_pending ALTER COLUMN expires SET DEFAULT clock_timestamp()+interval '24 hours';
ALTER TABLE business_pickup DROP CONSTRAINT pickup_device;
ALTER TABLE business_pickup ADD FOREIGN KEY(workspace_id,device) REFERENCES business_access(workspace_id,device);
ALTER TRIGGER immutable_project_file ON project_attachment_blobs RENAME TO immutable_legacy_attachment;
ALTER TABLE project_attachment_blobs RENAME TO legacy_attachments;
ALTER TABLE legacy_attachments DROP CONSTRAINT project_attachment_blobs_pkey;
ALTER TABLE legacy_attachments ADD PRIMARY KEY(workspace_id,id);
ALTER TABLE legacy_attachments ADD FOREIGN KEY(workspace_id) REFERENCES legacy_imports;
DROP INDEX board_children;
ALTER TABLE board_parent_edges RENAME TO legacy_ticket_links;
CREATE TABLE legacy_records (
    workspace_id uuid NOT NULL REFERENCES legacy_imports,
    collection text NOT NULL,
    ordinal integer NOT NULL CHECK (ordinal >= 0),
    source_id text,
    record json NOT NULL,
    sha256 text NOT NULL CHECK (sha256 = encode(sha256(convert_to(record::text,'UTF8')), 'hex')),
    PRIMARY KEY (workspace_id,collection,ordinal)
);
CREATE INDEX legacy_source ON legacy_records(workspace_id,collection,source_id);

CREATE TRIGGER immutable_legacy_record BEFORE UPDATE OR DELETE ON legacy_records FOR EACH ROW EXECUTE FUNCTION protect_revision();
INSERT INTO legacy_records(workspace_id,collection,ordinal,source_id,record,sha256)
 SELECT workspace_id,collection,ordinal,source_id,record,sha256 FROM workspace_evidence;
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM workspace_evidence a FULL JOIN legacy_records b USING(workspace_id,collection,ordinal)
 WHERE a.sha256 IS DISTINCT FROM b.sha256 OR a.source_id IS DISTINCT FROM b.source_id) THEN
 RAISE EXCEPTION 'incomplete evidence migration'; END IF;
END $$;
-- +goose StatementEnd
CREATE OR REPLACE VIEW effective_repositories AS
 SELECT p.workspace_id,p.id AS project_id,coalesce(m.version,0) AS version,
 coalesce(m.canonical_url,'https://github.com/'||b.full_name||'.git',CASE WHEN l.record->'repository'->>'canonical_url' !~* '(^[a-z]+://[^/]*:[^/]*@|^https?://[^/]*@|[?#])' THEN l.record->'repository'->>'canonical_url' END,'') AS canonical_url,
 coalesce(m.integration_branch,b.canonical_branch,l.record->'repository'->>'integration_branch','main') AS integration_branch,
 CASE WHEN m.version IS NULL THEN b.revision ELSE m.binding_revision END AS binding_revision
 FROM projects p
 LEFT JOIN LATERAL (SELECT version,canonical_url,integration_branch,binding_revision FROM project_repository_settings WHERE workspace_id=p.workspace_id AND project_id=p.id ORDER BY version DESC LIMIT 1)m ON true
 LEFT JOIN LATERAL (SELECT full_name,canonical_branch,revision FROM repository_bindings WHERE workspace_id=p.workspace_id AND project_id=p.id ORDER BY revision DESC LIMIT 1)b ON true
 LEFT JOIN legacy_records l ON l.workspace_id=p.workspace_id AND l.collection='projects' AND l.source_id=p.id::text;
CREATE OR REPLACE VIEW ticket_number_plan AS
WITH source AS (
 SELECT w.workspace_id,w.project_id,w.id FROM ticket_work w
 UNION
 SELECT workspace_id,(record->>'project_id')::uuid,source_id::uuid
 FROM legacy_records WHERE collection='tickets' AND source_id IS NOT NULL AND record->>'project_id' IS NOT NULL
), candidates AS (
 SELECT s.*,p.project_key,r.record->>'key' old_key,
 coalesce(c.created_at,CASE WHEN pg_input_is_valid(r.record->>'created_at','timestamptz')
 THEN (r.record->>'created_at')::timestamptz END,
 (SELECT min(recorded_at) FROM audit_events WHERE action='ticket.registered'
 AND (workspace_id,project_id,subject_id)=(s.workspace_id,s.project_id,s.id)),
 (SELECT min(created_at) FROM context_snapshots WHERE (workspace_id,project_id,ticket_id)=(s.workspace_id,s.project_id,s.id))) born
 FROM source s JOIN projects p ON p.workspace_id=s.workspace_id AND p.id=s.project_id
 LEFT JOIN owner_captures c ON (c.workspace_id,c.project_id,c.id)=(s.workspace_id,s.project_id,s.id)
 LEFT JOIN LATERAL (SELECT record FROM legacy_records WHERE workspace_id=s.workspace_id AND collection='tickets'
 AND source_id=s.id::text AND record->>'project_id'=s.project_id::text ORDER BY ordinal LIMIT 1) r ON true
), ranked AS (
 SELECT *,row_number() OVER(PARTITION BY project_id,old_key ORDER BY born,id) occurrence,
 old_key ~ '^[A-Z][A-Z0-9]{1,15}-([0-9]{3}|[1-9][0-9]{3,})$' AND right(old_key,4)<>'-000' valid
 FROM candidates
), numbered AS (
 SELECT *,coalesce(max(CASE WHEN valid AND split_part(old_key,'-',1)=project_key
 THEN split_part(old_key,'-',2)::numeric END) OVER(PARTITION BY project_id),0)
 + count(*) FILTER(WHERE valid IS NOT TRUE OR occurrence>1) OVER(PARTITION BY project_id ORDER BY born,id) seq
 FROM ranked
)
SELECT workspace_id,project_id,id,project_key,old_key,born,valid,occurrence,
 CASE WHEN valid AND occurrence=1 THEN old_key ELSE project_key||'-'||lpad(seq::text,greatest(3,length(seq::text)),'0') END ticket_key
FROM numbered;
DROP TABLE workspace_evidence;
