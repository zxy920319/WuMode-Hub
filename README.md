<img src="assets/wumode-hub.svg" alt="WuMode Hub" height="76">

# WuMode Hub

**English** · [简体中文](README.zh-CN.md) · [Getting started](#getting-started) · [Website](https://wumode.com/)

**The coordination layer of WuMode.**

WuMode Hub is a self-hosted workspace for projects, requirements, decisions and AI-assisted work. It keeps the original goal, the people and agents responsible, and the evidence of delivery together.

A new conversation can start from the decisions already made, the work delivered and the gaps still open. You can trace a result back to the requirement it was meant to satisfy.

## About WuMode

**WuMode is a personal, model-independent AI operating environment.** Your knowledge, decisions, working methods, project history and ability to run tasks should stay with you when you change models, computers or conversations.

### Intelligence beyond the model

**The AI can change while your accumulated intelligence remains.** You can develop an idea with one agent, delegate work to another on your computer, review the result from your phone and save a lesson in Memory. Months later, a different model can pick up the work from the records you share.

| Principle | Meaning |
| --- | --- |
| **Models are replaceable** | Change providers while keeping your work. |
| **Roles persist** | The next agent can see its responsibilities and the criteria for success. |
| **Skills are versioned** | Save, test and refine working methods over time. |
| **Knowledge is shared within authorization** | Agents can reuse experience within the access you grant. |
| **Decisions are auditable** | Trace a decision back to its reasons, evidence and consequences. |
| **Autonomy is earned** | You decide what to delegate based on demonstrated performance. Agents cannot grant themselves more access. |

### Headless operation

WuMode is designed so authorized agents can discover capabilities, read context, act, track progress, recover from interruptions and verify results through supported APIs and command-line tools. Daily work should continue with the browser closed, without simulated clicks. You control access and can revoke it.

## Core capabilities

- **Ideas and specifications.** Capture an idea and publish requirements when the work needs a shared reference.
- **Task ownership.** Assign work and follow individual executions, blockers and handoffs.
- **Project knowledge.** Bring relevant records from Memory into an authorized session.
- **Delivery evidence.** Review test results, changes and merge records against the agreed criteria. Track deployment separately.

## Architecture

```mermaid
flowchart LR
    Web[React PWA] --> Core[Go Core]
    Agents[AI agents] --> Client[WuMode Client] --> Core
    Core --> DB[(PostgreSQL)]
    Core <--> Memory[Memory index and Git]
    Core <--> Deck[WuMode Deck]
    Core --> Messenger[WuMode Messenger]
```

The [web workspace](apps/web/README.md) and authorized clients use the [Core service](api/README.md). Core enforces permissions and stores project state in PostgreSQL in owner mode.

The context compiler selects the requirements, decisions and execution records a caller may read. For code delivery, Hub checks the reported repository and integration target so a reviewer can distinguish a proposed change from a merged one.

## Getting started

For a self-hosted installation, follow the [installation guide](install.md). To try a local preview from the repository root, use Go 1.26.8, Node.js 24 or 26 and Python 3.

```sh
npm ci --ignore-scripts
npm run check
npm run dev
```

Leave owner configuration unset and open [the preview](http://127.0.0.1:8080). Check [readiness](http://127.0.0.1:8080/api/v1/health/ready) if the page does not load. The preview stores data in memory. Configure [owner mode, HTTPS and PostgreSQL](api/README.md) for persistent work.

<details>
<summary>Verification and optional integration tests</summary>

`npm run check` builds the PWA and Go packages, runs Go, web, migration and MagicMirror tests, and checks the historical specification.

- Use a disposable PostgreSQL 17 database via `WUMODE_TEST_POSTGRES`. See [CI](.github/workflows/go-core.yml) for browser, migration and restore flags.
- The Windows remote CLI test runs in WuMode-Cli with Docker Linux containers, `WUMODE_TEST_REMOTE=1` and `WUMODE_TEST_HUB_ROOT` pointing at this checkout.
- Memory archive acceptance with `MI_ACCEPTANCE` also needs `WUMODE_TEST_CLIENT_ROOT` set to an absolute WuMode-Cli path containing `cmd/wumode`.

</details>

## WuMode Ecosystem

![Hub coordinates work across Deck, Client, Memory and Messenger](assets/wumode-ecosystem.svg)

| Component | Role | Responsibility |
| --- | --- | --- |
| **WuMode Hub** | Coordination | Track projects, requirements, decisions and delivery evidence. |
| [WuMode Deck](https://github.com/zxy920319/WuMode-Deck) | Execution | Connect computers, local resources and AI agents. |
| [WuMode Client](https://github.com/zxy920319/WuMode-Cli) | Integration | Give agents a command-line interface and official Skills. |
| WuMode Memory | Knowledge | Preserve knowledge, experience and working methods. |
| [WuMode Messenger](https://github.com/zxy920319/WuMode-Messenger) | Communication | Deliver notifications and synchronize device state. |

---

**Documentation and contributions** · [Documentation map](docs/README.md) · [Agent access](docs/external-agent-login.zh-CN.md) · [Raspberry Pi](deploy/pi/README.md) · [Contributing](CONTRIBUTING.md)

**Recovery and migration** · [Database restore](deploy/pi/workspace-transfer.sh) · [Pi recovery including private files](deploy/pi/recovery.sh) · [Offline SQLite migration](cmd/legacy-import/README.md) · [Archived desktop source](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f)

First-party work in this version is available under the [MIT + No Capture License 1.1](LICENSE) (`LicenseRef-MITNC-1.1`), a source-available license. Third-party materials retain their own licenses. For earlier versions, see the license shipped with that version. See [third-party notices](THIRD_PARTY_NOTICES.md).
