# Windows trial guide

The current delivery is an unsigned Windows x64 candidate, with no public release. Use the complete ZIP identified in the separately supplied candidate record, which lists its archive checksum and acceptance scope. The included `package-manifest.json` and `SOURCE.md` identify the files and exact build sources. The package includes `LICENSE`, `THIRD_PARTY_NOTICES.md`, `DEPENDENCIES.json` and original dependency licenses. [中文指南](windows-user-guide.zh-CN.md).

## Install and create your first task

1. Extract the complete ZIP on Windows x64, keeping its directory structure. Microsoft Edge or Google Chrome is required. You do not need to install Node, PostgreSQL or Docker.
2. Open `Install.cmd` in the extracted directory. Installation uses the current Windows user. Default program files are in `%LOCALAPPDATA%\Programs\wumode`; business data is in `%LOCALAPPDATA%\wumode\data`. Existing owned installations and data keep their original location. The workbench opens after installation. Check the candidate record for actual double-click and download-security acceptance; a developer command does not establish that acceptance.
3. Choose **Create project**, enter a name and a unique project key, then create a task with its description and acceptance requirements. Creating projects and ordinary tasks does not require an AI account.
4. Switch between Chinese and English using the language control. Use Tab / Shift+Tab to move focus and Enter or Space to operate controls. External screen-reader acceptance is recorded separately.
5. Submit evidence against the task's acceptance requirements. Use the retrospective attached to the task or board to record observations and follow-up work. An AI turn ending does not complete the task automatically.

Use `Launch.cmd` in the installed directory to reopen the workbench. Closing and reopening should retain the same projects and tasks. If a workbench already uses this data, return to its existing window. The default installation has separate data from older Preview versions; old data is neither moved nor deleted automatically.

## AI sign-in and decision recovery

To use embedded Codex, follow its sign-in flow with your own account and confirm the project working directory. Provider sign-in is needed when using that provider. Keep tokens out of task descriptions, shared instructions and exports.

If an approval or answer has an **unknown** result, inspect the original request and saved decision or answer, then use the available read-only reconciliation path. The original decision remains available after reopening. When the native protocol only proves a local write, delivery remains unknown. Do not submit a second approval to guess at recovery or record provider adoption without evidence.

## Upgrade, rollback and backup

Before upgrading, open **Encrypted backup and recovery** on the projects page. Enter and confirm a passphrase of at least 12 characters, choose a new backup file and wait for confirmation. Keep your passphrase: recovery requires it. Cancelling file selection creates no backup.

Close the workbench, extract the new candidate and run its `Install.cmd`, keeping the installation and data locations. The manager verifies staged files before selecting the new version. It refuses to switch while the workbench is running or verification fails. Reopen with `Launch.cmd` and check the original projects and tasks.

`Rollback.cmd` verifies and selects the retained previous program version. It preserves current business data; **it does not downgrade the database**. If data requires a newer application, use a matching or newer version, or open an isolated recovery copy.

To restore, enter the backup passphrase in **Encrypted backup and recovery**, select the backup and wait for an isolated recovery copy. Open that copy to inspect the original records. Recovery leaves the current workspace in place. Old session grants become inactive, old executions stop, and pending drafts are available read-only without automatic sending. New execution requires deliberate authorization and action.

## Uninstall and report a failure

Close the workbench and run `Uninstall.cmd` to remove program files while keeping business data and its location settings. Reinstalling at the same location can reopen that data. `Uninstall-And-Delete-Data.cmd` separately confirms permanent removal of the selected managed business data. Back up before confirming. Sibling browser caches remain.

For startup failures, keep the original data and recovery points. Record the candidate checksum, Windows version, displayed error code and reproduction steps. Do not delete keys, databases or lock files as an experiment. Exclude passphrases, tokens, sign-in files and private project content from reports.

## Acceptance scope

Actual clean Windows standard-user installation, the bundled runtime, first-task creation, reopening and uninstall with retained data have evidence. Performance, upgrades and provider results are tied to exact candidate identities. Public downloads, production signing, actual download warnings, physical double-click, native file selection, external screen readers and final user trials are not all accepted. Refer to the candidate record and ticket ledger for their individual states.

### Authorize a project MCP

Sync the pinned OAuth MCP, close the workbench, and open `MCP-Login.cmd` in the installation directory. Select the project, session and HTTPS resource, enter `login`, and supply the provider's authorization endpoint, same-origin token endpoint, registered native public client ID and scopes. The registration must allow a dynamic port on the `http://127.0.0.1/callback` loopback redirect and PKCE S256. Sign in through the system browser. Reopen the workbench and resume the idle thread to refresh its environment report.

Windows DPAPI protects the access token for the current user. Its scope includes the project, session, manifest revision and pinned content. Bearer tokens must have an explicit lifetime and can be used for up to one day. Sign in again after expiry. Select `revoke` in the same launcher to disable local use. Manage the provider-side grant in the provider's account settings.

## Todo capture and branch results

A title is enough to save a todo. Discuss details locally, then fill the description and acceptance; starting execution reports all missing fields together. New projects receive an independent workflow Instructions draft to edit and publish. Task context includes the shared defaults even before publication. Existing project drafts and publications are preserved. Explicitly ask the AI to update WuMode when confirmed decisions should be saved and read back; ordinary conversation is not continuously synchronized.

Code tickets use isolated work branches. A subproject's integration work branch is its children's target; the subproject itself merges upward. Code tickets default to the `merged` completion gate: completion requires acceptance and actual integration, including pushed remote evidence when a remote exists. If the owner explicitly changes the gate to `work_completed`, accepted local code results can complete and feed dependencies before integration. Repository, baseline, result commit, changed paths, tests and applicable human acceptance remain required; delivery stays `not_merged` / `not_deployed` without independent evidence. The ticket's Branch integration and PR results panel records PR summaries and checks and prepares/verifies Git evidence. Confirmed invalidation preserves history, records the reason and evidence, and reopens the original ticket.


## Configure a local AI once

Issue a tool credential in the project's AI connection panel. From the extracted distribution directory in PowerShell, run:

```powershell
.\runtime\node.exe .\apps\cli\dist\main.js --profile local-ai login
.\runtime\node.exe .\apps\cli\dist\main.js --profile local-ai status
```

Enter the tool credential in the hidden prompt. Windows DPAPI encrypts the saved authorization. Reuse this profile across sessions without manual registration or session credential issuance. New authorizations remain active until revoked in WuMode. MCP-Login.cmd signs into project MCP tools; it is a separate flow.

## Background service and Codex CLI

WuMode runs as a current-user tray app, with login startup enabled by default. Change it in Settings. Use your normal browser; closing all pages leaves the service and external Codex tasks running. Reopen to see synchronized progress. Use the tray Quit command before upgrading or uninstalling.

Settings detects an existing standalone Codex CLI and reuses its own model login. Connect once for all current and future WuMode projects; revoke there at any time. No port, token copying, profile or per-chat setup is needed. WuMode does not install or upgrade the external CLI. Phase one starts from an existing Codex CLI chat using the wumode-codex skill; launching new agent tasks from WuMode comes later. Legacy explicit-profile instructions remain available for compatibility.

Task pages show requirements, acceptance progress and a collapsible related-session area below the task. Tickets and sessions are many-to-many. Only linked sessions are recorded. Open uses the exact native session and original directory without sending a prompt. If unavailable, explicitly generate and copy an SSOT handoff. No whole-history import or remote Codex stop is provided. Old managed conversations remain on their separate chat page.

Passed and waived criteria are separate. Automatic leaf completion retains actual Git and human gates; early user closure is recorded truthfully. A brief outage allows already-authorized work to continue, with key reports reconciled later. Reconnection cannot overwrite newer requirements or revoked authority. Parent completion still requires explicit current-version user acceptance.

These instructions describe the candidate behavior. Consult its implementation record for exact tests and unverified installation, provider and OS-sign-in scenarios; older candidate evidence does not establish acceptance of this build.

An isolated recovery copy cannot replace the selected installation’s global Codex CLI authorization. CODEX_WORKSPACE_NOT_SELECTED preserves the original selected data directory and connection.

## Headless management permissions

Settings offers separate permissions to create projects, publish project Instructions, and review experience or improvement proposals. Save or withdraw each permission once for the connected CLI. Use `manage <project UUID> --capabilities` and `--from-file` for project operations. Mutations require the previously read object version and return readback. Retry unknown delivery with the original operation using `--retry`. See the [local AI guide](external-agent-login.zh-CN.md).
