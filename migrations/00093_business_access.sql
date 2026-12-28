-- +goose Up
-- Deliberately empty on upgrade. Neither a device alias nor a collection of
-- existing scopes constitutes a decision by the owner.
CREATE TABLE business_access (
 workspace_id uuid NOT NULL, device uuid NOT NULL, profile uuid NOT NULL, actor uuid NOT NULL,
 owner_session uuid NOT NULL, authorized_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 revoked_at timestamptz,
 PRIMARY KEY (workspace_id,device),
 UNIQUE (workspace_id,actor),
 FOREIGN KEY(workspace_id,device,profile,actor) REFERENCES agent_instances(workspace_id,device_id,id,actor_id),
 FOREIGN KEY(workspace_id,owner_session) REFERENCES owner_sessions(workspace_id,id)
);
-- +goose Down
-- Refuse to discard a recorded decision, including a revocation.
ALTER TABLE business_access ADD CONSTRAINT preserve_business_decision CHECK (false);
DROP TABLE business_access;
