-- +goose Up
-- Sequence covers every edit or permission change. Revision counts goals only.
CREATE TABLE wish_events (
 workspace_id uuid NOT NULL REFERENCES workspaces,
 owner_id uuid NOT NULL,
 wish_id uuid NOT NULL,
 seq bigint NOT NULL CHECK(seq>0),
 revision bigint NOT NULL CHECK(revision>0),
 request_id uuid NOT NULL,
 kind text NOT NULL,
 project_id uuid,
 payload jsonb NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,owner_id,wish_id,seq),
 UNIQUE(workspace_id,owner_id,request_id),
 FOREIGN KEY(workspace_id,owner_id) REFERENCES actors(workspace_id,id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id)
);
CREATE INDEX wish_project ON wish_events(workspace_id,project_id,owner_id,wish_id,seq DESC) WHERE project_id IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM wish_events) THEN
  RAISE EXCEPTION 'Export private Wish history before downgrade';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE wish_events;
