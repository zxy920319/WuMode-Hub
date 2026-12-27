-- Run over the isolated Unix socket as the cluster administrator.
SELECT 'CREATE DATABASE wumode' WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname='wumode')
\gexec
\connect wumode
BEGIN;
DO $$
BEGIN
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='nobody') THEN
    CREATE ROLE nobody LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS;
  END IF;
  IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='nobody' AND rolcanlogin AND NOT
    (rolsuper OR rolcreatedb OR rolcreaterole OR rolinherit OR rolreplication OR rolbypassrls))
    OR EXISTS (SELECT FROM pg_auth_members WHERE member='nobody'::regrole)
  THEN RAISE EXCEPTION 'unexpected application role'; END IF;
END $$;
REVOKE ALL ON DATABASE wumode FROM PUBLIC;
GRANT CONNECT ON DATABASE wumode TO nobody;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT USAGE, CREATE ON SCHEMA public TO nobody;
COMMIT;
