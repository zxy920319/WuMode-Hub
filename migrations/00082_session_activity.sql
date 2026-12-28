-- +goose Up
-- A source observation is neither a command nor an execution report.
-- Keep the issuing grant so that revocation also removes prior observations
-- from projections. The keys are scoped to a single bound collaboration session.
CREATE TABLE session_activity (
    workspace_id uuid NOT NULL,
    project_id uuid NOT NULL,
    session_id uuid NOT NULL,
    grant_id uuid NOT NULL,
    event_id uuid NOT NULL,
    child_id text NOT NULL,
    generation bigint NOT NULL CHECK (generation > 0),
    sequence bigint NOT NULL CHECK (sequence > 0),
    received_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    observation jsonb NOT NULL CHECK (jsonb_typeof(observation) = 'object'),
    PRIMARY KEY (workspace_id,project_id,session_id,event_id),
    UNIQUE (workspace_id,project_id,session_id,child_id,generation,sequence),
    FOREIGN KEY (workspace_id,project_id,session_id) REFERENCES collaboration_sessions,
    FOREIGN KEY (workspace_id,grant_id) REFERENCES agent_grants
);
CREATE TRIGGER hub_change AFTER INSERT ON session_activity
 FOR EACH ROW EXECUTE FUNCTION hub_changed('activity');
CREATE TRIGGER activity_grant AFTER UPDATE OF revoked_at ON agent_grants
 FOR EACH ROW EXECUTE FUNCTION hub_changed('activity');
CREATE TRIGGER activity_device AFTER UPDATE OF revoked_at ON execution_devices
 FOR EACH ROW EXECUTE FUNCTION hub_changed('activity');
-- +goose Down
DROP TRIGGER activity_device ON execution_devices;
DROP TRIGGER activity_grant ON agent_grants;
DROP TABLE session_activity;
