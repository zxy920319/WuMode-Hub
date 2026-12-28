# WuMode Hub PWA

From the repository root run `npm ci --ignore-scripts`, then `npm run build -w @wumode/web`. Vite builds the React entry in `src/calendar.tsx` and the service worker into `calendar-dist/`. Core serves the owner board at `/app/`. Run `npm test -w @wumode/web` for model tests.

Browser tests exercise the Go handler with disposable PostgreSQL. Set `WUMODE_TEST_POSTGRES`, `WUMODE_TEST_OWNER_BROWSER=1` and `WUMODE_TEST_CALENDAR_BROWSER=1`, then run `go test -count=1 ./cmd/core`. Matching `WITCHUP_*` names remain accepted during upgrade. Install Edge on Windows or Chrome on Linux.

The [archived desktop web client](https://github.com/zxy920319/WuMode-Hub/tree/witchup-legacy-final/apps/web) includes the old host and prototype build instructions.

### Comparing the two views

Open `/app/` for the new workspace or `/app/classic/` for the previous layout. The switch in the desktop sidebar, mobile More menu and task detail opens a separate tab. On a task it preserves the project and ticket. The new pending queue links to the classic inbox. Both views use the same signed-in session and records. Edits affect both views. Save unfinished work in its original tab before comparing and refresh the other tab to see changes.

After building, run `node apps/web/test/home.browser.mjs` with `WUMODE_COMPARE_TEST=1` for the isolated comparison and pending-queue fixtures. Set `HOME_SHOTS` to an existing directory to save sample screenshots.

### Recovering a pending ticket edit

After a reload, retry sends the original request. The editor compares the returned card against the version in that request. A single increment confirms the save. A higher version also clears the pending draft and displays the latest card with a notice about subsequent changes. An unconfirmed response keeps the original request available for retry.
