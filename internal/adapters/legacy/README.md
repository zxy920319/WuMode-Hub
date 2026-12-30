# Frozen SQLite compatibility adapter

The snapshot at [Archived source](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f/apps/api/src/local) supplies the original SQLite migrations and export semantics. Keep SQL bytes stable because the source database stores migration checksums. The adapter runs from an offline checkout with locked npm dependencies. Fastify validates the historical schemas in memory. This package has no service launcher.

The offline checkout must include [the local OpenAPI contract](../../../AI-Collaboration-Board-Docs/contracts/openapi.json). The codec resolves 97 schema2 definitions from eight roots and converts document references to local Fastify IDs. It checks the ordered JSON against the frozen schema2 digest before accepting any input. A mismatch stops the codec. Restore the matching checkout and verify migration parity before changing the contract.

The synthetic [rows](../../../cmd/legacy-import/testdata/rows.json) came from the archived export fixture, omitting session secrets, grants, token tables, idempotency records, local paths and generated columns. The test reconstructs SQLite and generates corrupt variants separately. Never replace these rows with an installation backup.

Run `npm run test:migration` and the [offline import test](../../../cmd/legacy-import/README.md). Historical attachments and decisions are evidence only. Preserve them on import.
