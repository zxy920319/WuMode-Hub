-- +goose Up
-- At most one unacknowledged encrypted response per authenticated anchor.
CREATE TABLE business_pickup (
 workspace_id uuid NOT NULL, device uuid NOT NULL, anchor uuid NOT NULL,
 receipt uuid NOT NULL, sealed bytea NOT NULL,
 PRIMARY KEY (workspace_id,anchor),
 FOREIGN KEY(workspace_id,device) REFERENCES business_access(workspace_id,device),
 FOREIGN KEY(workspace_id,anchor) REFERENCES agent_grants(workspace_id,id)
);
-- +goose Down
-- Finish pickup or revoke first. Do not silently strand issued credentials.
ALTER TABLE business_pickup ADD CONSTRAINT preserve_pending_pickup CHECK (false);
DROP TABLE business_pickup;
