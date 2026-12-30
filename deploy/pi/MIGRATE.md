# WuMode deployment cutover

The server uses the configured database and the current WuMode names only. Check the existing stack before starting a release. Never initialize an empty database or replace a missing mount during an upgrade.

1. Inventory the active Compose project, named volumes, database, DSN, systemd units, encrypted staging mount, NAS marker, feed consumers and notification producers. Verify the last encrypted backup using the version that created it. Keep the matching recovery tools and keys offline.
2. Rehearse on an isolated copy. Set `COMPOSE_PROJECT_NAME` explicitly when reusing an existing stack. Match `POSTGRES_DB` and the Core DSN to the restored database. Verify volume IDs and row counts. Use `WUMODE_*` variables and remove any shadow settings.
3. Check `/opt/wumode`, `/etc/wumode/backup.env`, `/mnt/wumode-stage`, the dedicated `wumode/` NAS folder and the `.wumode-volume` marker. Validate the marker against the actual volume identity. Do not copy it to an unverified location. Install and test the current timer and service. Keep the authoritative Memory repository mounted at its existing host path.
4. Save browser drafts before switching. Schedule login renewal, calendar feed reissue and the matching notification producer and consumer updates. Upgrade the Client and Deck together for context packages and deep links. Do not mix builds across a running operation.
5. Stop writes for the authorized cutover. Apply migrations with the matching Core, check `wumode_live` notifications, HTTPS assets, owner access, Memory index and attachments. Take and restore a fresh backup with this release before reopening writes.
6. If any check fails, keep writes stopped. Recover the previous image, configuration and compatible snapshot as a set. Reconcile any intervening writes before restore. See [recovery](RECOVERY.md).
