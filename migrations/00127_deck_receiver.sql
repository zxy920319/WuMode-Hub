-- +goose Up
-- A receiver never owns its parent consent. The device id comes from the authenticated session.
ALTER TABLE assistant_devices ADD COLUMN registration uuid,
 ADD CHECK (registration IS NULL OR registration=device_id),
 ADD FOREIGN KEY (workspace_id,registration) REFERENCES business_access(workspace_id,device);

CREATE VIEW live_deck_projects AS
 SELECT c.workspace_id,c.device,c.project_id,b.owner_session
 FROM consent_projects c
 JOIN business_access b USING(workspace_id,device)
 JOIN execution_devices d ON (d.workspace_id,d.id)=(c.workspace_id,c.device)
 JOIN projects p ON (p.workspace_id,p.id)=(c.workspace_id,c.project_id)
 JOIN agent_grants g ON (g.workspace_id,g.id,g.project_id)=(c.workspace_id,c.grant_id,c.project_id)
 JOIN collaboration_sessions s ON (s.workspace_id,s.project_id,s.id,s.device_id,s.actor_id,s.profile_id)
    =(g.workspace_id,g.project_id,g.session_id,c.device,b.actor,b.profile)
 JOIN actors a ON (a.workspace_id,a.id)=(b.workspace_id,b.actor)
 WHERE b.revoked_at IS NULL AND d.revoked_at IS NULL AND g.revoked_at IS NULL
 AND g.codex_device AND g.expires_at>clock_timestamp() AND NOT a.disabled AND NOT p.archived;

-- +goose Down
-- A downgrade must never turn a dependent receiver into an independent grant.
UPDATE assistant_devices SET revoked_at=coalesce(revoked_at,clock_timestamp()), expires_at=NULL, model=''
 WHERE registration IS NOT NULL;
DROP VIEW live_deck_projects;
ALTER TABLE assistant_devices DROP COLUMN registration;
