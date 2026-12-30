<img src="assets/wumode-hub.svg" alt="WuMode Hub" height="76">

# WuMode Hub

Track a project from its first decision to a verified delivery. WuMode Hub keeps requirements, ticket ownership, agent progress and merge evidence together so the next person can see what changed and what still needs review.

[Run a preview](#run-a-preview) · [Install](install.md) · [API and configuration](api/README.md) · [Contribute](CONTRIBUTING.md)

## How it fits together

| Component | Role |
| --- | --- |
| [React PWA](apps/web/README.md) | Review tasks, decisions and delivery evidence in a browser. |
| [Go Core](api/README.md) | Serve the PWA, enforce permissions and persist owner-mode data in PostgreSQL. |
| [WuMode CLI](https://github.com/zxy920319/WuMode-Cli) | Connect a local agent session to an authorized project. |

## Run a preview

From the repository root, use Go 1.26.8, Node.js 24 or 26 and Python 3.

```sh
npm ci --ignore-scripts
npm run dev
```

With owner configuration unset, open [the local preview](http://127.0.0.1:8080). Check [readiness](http://127.0.0.1:8080/api/v1/health/ready) if the page does not load. The preview stores data in memory. Configure [owner mode, HTTPS and PostgreSQL](api/README.md) before relying on persistent storage.

## Connect and operate

- [Build for Raspberry Pi](deploy/pi/README.md)
- [CLI and native session access](docs/external-agent-login.zh-CN.md)
- [Project guidance and historical records](docs/README.md)
- [Offline SQLite migration](cmd/legacy-import/README.md)
- [Isolated Hub database restore](deploy/pi/workspace-transfer.sh)
- [Pi recovery including private files](deploy/pi/recovery.sh)

## Verification

Run the default suite from the repository root.

```sh
npm run check
```

`npm run check` builds the PWA and Go packages, runs Go, web, migration and MagicMirror tests, then checks the historical specification.

### Optional integration tests
 Use a disposable PostgreSQL 17 database via `WUMODE_TEST_POSTGRES`. During upgrade, `WITCHUP_TEST_POSTGRES` is still accepted. See [CI](.github/workflows/go-core.yml) for browser, migration and restore flags.

The Windows remote CLI test lives in WuMode-Cli and runs with Docker Linux containers, `WUMODE_TEST_REMOTE=1` and `WUMODE_TEST_HUB_ROOT` pointing at this checkout.

Memory archive acceptance with `MI_ACCEPTANCE` also requires `WUMODE_TEST_CLIENT_ROOT` as an absolute path to a WuMode-Cli checkout that contains `cmd/wumode`, or a legacy client checkout that contains `cmd/witchup`. During upgrade, `WITCHUP_TEST_CLIENT_ROOT` is still accepted.

## Reference the former desktop product

[witchup-legacy-final](https://github.com/zxy920319/WuMode-Hub/tree/witchup-legacy-final) preserves the complete tree at `9a44915`, including the Node API, Electron installer, CLI, design prototypes and historical tests. Inspect files without changing branches.

```sh
git fetch origin tag witchup-legacy-final
git show witchup-legacy-final:apps/api/src/local/store.ts
git ls-tree -r --name-only witchup-legacy-final -- apps/desktop
git grep -n "parent_ticket_id" witchup-legacy-final -- apps/api/src
```

Use current WuMode instructions for behavior. Keep the archived code available for design comparisons and migration investigation. The tag contains tracked files only. Installed databases, credentials and user files stay on their original machines.

## License

First-party work in this version is available under the [MIT + No Capture License 1.1](LICENSE) (`LicenseRef-MITNC-1.1`), a source-available license. Third-party materials retain their own licenses. For earlier versions, see the license shipped with that version. See [third-party notices](THIRD_PARTY_NOTICES.md).
