# WuMode Hub PWA

From the repository root run `npm ci --ignore-scripts`, then `npm run build -w @wumode/web`. Vite builds the React entry in `src/calendar.tsx` and the service worker into `calendar-dist/`. Core serves the owner board at `/app/`. Run `npm test -w @wumode/web` for model tests.

Browser tests exercise the Go handler with disposable PostgreSQL. Set `WUMODE_TEST_POSTGRES`, `WUMODE_TEST_OWNER_BROWSER=1` and `WUMODE_TEST_CALENDAR_BROWSER=1`, then run `go test -count=1 ./cmd/core`. Matching `WITCHUP_*` names remain accepted during upgrade. Install Edge on Windows or Chrome on Linux.

The [archived desktop web client](https://github.com/zxy920319/WuMode-Hub/tree/witchup-legacy-final/apps/web) includes the old host and prototype build instructions.

### Workspace and navigation

The owner workspace lives at `/app/`. Old workspace bookmarks redirect to the current shell and keep their project and ticket fragment. The standalone calendar preview and access management remain separate. Use Ctrl+K or Cmd+K to search pages and loaded items. Use the arrow keys to select a result and Enter to open it.

After building, run `node apps/web/test/home.browser.mjs` with `WUMODE_QUEUE_TEST=1` for the isolated pending queue and deep links. Set `HOME_SHOTS` to an existing directory to save sample screenshots.

Project links open the three-column board. On phones the same statuses are tabs. Use Overview for setup and project summaries, or link directly with `#board?project=…&overview=1`.

Run `node apps/web/test/board-navigation.browser.mjs` and `node apps/web/test/calendar-workspace.browser.mjs` to exercise return navigation at five viewport widths. Set `WUMODE_SCREENSHOTS` to a local output directory when running `node apps/web/test/home.browser.mjs` for the workspace screen sweep.

### Recovering a pending ticket edit

After a reload, retry sends the original request. The editor compares the returned card against the version in that request. A single increment confirms the save. A higher version also clears the pending draft and displays the latest card with a notice about subsequent changes. An unconfirmed response keeps the original request available for retry.
