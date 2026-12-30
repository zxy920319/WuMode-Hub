-- +goose Up
-- Explicit, project-local annotations only. No draft or publication copies.
CREATE TABLE document_relations (
 workspace_id uuid NOT NULL, project_id uuid NOT NULL,
 version bigint NOT NULL CHECK (version>0),
 document_id uuid NOT NULL, revision bigint NOT NULL,
 actor_id uuid NOT NULL, recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 detail jsonb NOT NULL,
 PRIMARY KEY (workspace_id,project_id,version),
 FOREIGN KEY (workspace_id,project_id,document_id,revision) REFERENCES document_revisions,
 FOREIGN KEY (workspace_id,actor_id) REFERENCES actors(workspace_id,id)
);
CREATE TRIGGER immutable_document_relation BEFORE UPDATE OR DELETE ON document_relations FOR EACH ROW EXECUTE FUNCTION protect_revision();
-- +goose Down
ALTER TABLE document_relations ADD CONSTRAINT empty_before_downgrade CHECK(false);
DROP TABLE document_relations;
