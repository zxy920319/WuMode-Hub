-- +goose Up
CREATE TABLE waza_effects (
 workspace_id uuid NOT NULL REFERENCES workspaces,
 id uuid NOT NULL,
 version bigint NOT NULL CHECK (version > 0),
 name text NOT NULL,
 sha256 text NOT NULL,
 archive bytea,
 PRIMARY KEY (workspace_id, id, version)
);
ALTER TABLE waza_prompts ADD COLUMN effect_id uuid, ADD COLUMN effect_version bigint,
 ADD CONSTRAINT waza_binding_pair CHECK ((effect_id IS NULL) = (effect_version IS NULL)),
 ADD CONSTRAINT waza_binding_fk FOREIGN KEY (workspace_id, effect_id, effect_version)
 REFERENCES waza_effects (workspace_id, id, version);

CREATE TABLE waza_uploads (
 workspace_id uuid NOT NULL REFERENCES workspaces,
 upload_id uuid NOT NULL,
 part integer NOT NULL,
 data bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (workspace_id, upload_id, part)
);
CREATE INDEX waza_upload_expiry ON waza_uploads (workspace_id, created_at);

-- +goose Down
ALTER TABLE waza_prompts DROP CONSTRAINT waza_binding_fk, DROP CONSTRAINT waza_binding_pair,
 DROP COLUMN effect_id, DROP COLUMN effect_version;
DROP TABLE waza_uploads;
DROP TABLE waza_effects;
