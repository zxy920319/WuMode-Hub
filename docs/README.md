# Documentation map

## 任务启动、接续与完成

1. 安装版从 [ownerServer.remote](../cmd/core/remote.go) 的 `start` 查起。核对设备、会话、权限、快照和工作区。接续还要走 [ContinueRun](../internal/adapters/postgres/run_events.go)，在同一事务交接旧执行，再调用 [StartExecution](../internal/adapters/postgres/work.sql)。改 SQL 源文件，生成物是 work.sql.go。CheckRun 用最新确认快照校验活跃执行。
2. 完成沿 `complete` 看交付核验和 [CompleteRemote](../internal/adapters/postgres/imported.go)。写入沿 [ExecuteChecked](../internal/adapters/postgres/commands.go) 看 guard、findCommand、apply、saveCommand 与提交。重放检查权限及请求摘要，避免重复执行。work.sql 的 RecordReceipt 只有数据库测试直接调用。
3. [previewHandler](../cmd/core/preview.go) 仅在配置 WUMODE_CORE_FIXTURE_TOKEN 时装配 [ProjectPreview](../internal/core/project_http.go)。它用 [board.Project](../internal/core/board/project.go) 的 NewProject、Details、UpdateProject 和错误分类，项目与回执只在内存，Storage 仅供健康检查。默认 PATCH 返回 401。board 的任务执行、交付、闭环与策略模型由包内测试覆盖，不驱动安装版。
4. [completion.go](../internal/adapters/postgres/completion.go) 的 CompletionReader、Owners.Confirm 当前未找到调用方。保留证据适配器及其 CompletionEvidence、Submission、SubmissionDigest，避免丢失历史证据的读取与摘要规则。核查用 `git grep -nE 'core/board"|CompletionReader|[.]Confirm[(]|SubmissionDigest|RecordReceipt[(]' -- '*.go'`。

仅将 WUMODE_TEST_POSTGRES 指向可丢弃的临时库。逐项检查 RUN 和 PASS，跳过或未命中不算通过。

```sh
go test -count=1 -v ./cmd/core -run '^TestDeviceTicketMatrix$/(duplicate_start|competing_continuations_and_replay|failed_start_rolls_back_handoff)$'
go test -count=1 -v ./cmd/core -run '^TestPreviewClient$'
go test -count=1 ./internal/core ./internal/core/board
```

## 其他入口

[Hub 网页与 PWA 统一交互规范](interaction-standard.zh-CN.md) 是设计、开发、评审和回归验证的必读依据，涵盖草稿、批量操作、服务状态、恢复和无障碍。

[AI installation prompts / AI 安装提示词](../install.md) covers device selection, service dependencies, private handoff and release checks.

[自托管安装维护手册](self-hosted-install-maintenance.zh-CN.md) 串联官网接入、提示词与版本清单、离线套件构建、隔离部署、验收和恢复。

[安装与维护指南](install-guide.zh-CN.md) 区分本机 ZIP 和私有服务器，说明配置、脱敏诊断、备份恢复与验收范围。

[Docker 离线初始化与中断恢复](offline-setup.zh-CN.md) 说明新实例的输入、数据卷、首个 Owner 和验证范围。[发行物检查](distribution-audit.zh-CN.md) 记录个人环境隔离及跨组件边界。

Current development starts with [WuMode Hub](../README.md), [Core and deployment contracts](../api/README.md), and [remote CLI access](external-agent-login.zh-CN.md). Current published requirements and task records live in WuMode.

[项目级 Ticket Key](ticket-keys.zh-CN.md) 说明编号、无界面精确查询、只读迁移预览与恢复。

[Read-only receipt inventory](receipt-inventory.md) covers ticket definitions, replay and delivery references.

[交付物与发布门禁](../api/delivery.zh-CN.md) 说明交付影响判断、批量授权、完成和归档。

[个人记忆与项目经验](memory-work.zh-CN.md) 说明使用方式、接口、本地 Git 切换和恢复演练。

[已授权用户的六条核心流程](core-journeys.zh-CN.md) 汇总跨端交付、持续使用、换人接续、记忆和异常恢复的复跑步骤与证据边界。

## Historical product records

The sections below describe prior releases and decisions. Resolve archived code, prototype and evidence paths in the [pre-retirement tree](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f). Earlier execution boundaries apply to the historical rounds they describe.

## Desktop baseline sources

1. Root [PRODUCT.md](../PRODUCT.md) explains the current product boundaries.
   The [2026-12-01 local application and session design](2026-12-01-local-session-design.md) records the confirmed double-click installer, embedded Codex conversation and user-triggered continuation of the same AI session. These directions supersede historical hosted-service prerequisites; their implementation and remaining acceptance are tracked in the current ticket ledger and scope-freeze record.
2. Root [DESIGN.md](../DESIGN.md), the [prototype README](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f/prototypes/collaboration-hifi/README.md), [screens](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f/prototypes/collaboration-hifi/SCREENS.md) and [interactions](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f/prototypes/collaboration-hifi/INTERACTIONS.md) describe the archived desktop UI. Projects and nested boards use To do / In progress / Done; retrospective work remains attached to its source and indexed as documents.
3. [ADR-0006](../AI-Collaboration-Board-Docs/docs/adr/0006-scoped-retrospective-documents.md) and [ADR-0007](../AI-Collaboration-Board-Docs/docs/adr/0007-platform-project-instruction-authority.md) amend earlier retrospective and instruction-authority assumptions.
4. The [MVP source](../AI-Collaboration-Board-Docs/docs/15-collaboration-mvp.md), [UX design](superpowers/specs/2026-11-30-collaboration-workspace-ux-design.md), [architecture](../AI-Collaboration-Board-Docs/docs/06-architecture.md) and historical specification package supply the full context. Read older conflicting details as history, not as overrides of newer decisions.

The [FULL-SPEC](../AI-Collaboration-Board-Docs/FULL-SPEC.md) is a generated reading copy. Edit its source documents and run `npm run docs:build` to update it and the manifest.

## Implementation gates

The [0.14 tickets](../AI-Collaboration-Board-Docs/docs/tickets/) and [machine-readable ticket list](../AI-Collaboration-Board-Docs/contracts/implementation-tickets.json) are the reconciled development backlog. Ticket readiness is separate from completion. Implemented local capabilities and their evidence are listed below; tickets with remaining shared acceptance cases are not marked fully complete. No external issue tracker has been updated.

- [DEV-19](../AI-Collaboration-Board-Docs/docs/tickets/dev-19.md) and [DEV-20](../AI-Collaboration-Board-Docs/docs/tickets/dev-20.md) retain explicit contract-review responsibility, with implementation assigned to dependent tickets rather than left undefined.
- Follow the ticket dependency graph for installer and Codex adapter compatibility evidence, then local persistence and the conversation/decision loop. See the [development readiness review](2026-12-01-development-readiness-review.md).
- The local-install decision supersedes hosted or dual-deployment prerequisites. No public hosted service is required or claimed.

## Foundation

See the [implementation plan](superpowers/plans/2026-11-30-repository-foundation.md) and [verification record](foundation-status.md).

## 2026-12-01 执行进展

[DEV-21/23实证与依赖记录](2026-12-01-dev21-dev23-evidence.md)及[DEV-22/项目后端报告](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f/experiments/dev-22/README.md)记录本轮真实执行。干净机验证按用户要求跳过；本地SQLite与项目服务已运行，完整产品UI、安装整合和provider业务连接仍未完成。

Projects、嵌套卡与owner任务准备已连接实际SQLite；运行 `npm run dev` 打开原生入口。实际运行状态与未完成验收见[当前证据](2026-12-01-dev21-dev23-evidence.md)。


## Current development snapshot · 2026-12-03

[Implemented scope, verification and remaining acceptance gates](2026-12-03-development-snapshot.md) supersede earlier foundation-only implementation statements. Preserved [phase execution records](implementation-records/) distinguish local implementation evidence from live provider, clean-machine and release acceptance. The user explicitly requested committing this development snapshot and merging it locally into main; this does not change incomplete ticket/release gates.

## Current acceptance work · 2026-12-07

[Candidate identity and measured limitations](2026-12-07-candidate-handoff.md), [per-ticket acceptance ledger](implementation-records/2026-12-07-acceptance-ledger.md) and [reference performance diagnosis](implementation-records/2026-12-07-reference-performance.md) supersede earlier unexecuted-installation/provider statements. The candidate contains a bundled runtime and bilingual user guides; actual standard-user clean Windows installation and real host Codex have evidence. Publication, combined acceptance and remaining latency/accessibility gaps remain explicit.


## Explicit local code acceptance · 2026-12-10

[Local completion gate semantics and verification boundary](implementation-records/2026-12-10-local-completion-gate.md) records the explicitly configured work_completed exception; merged defaults and truthful integration/deployment evidence remain.
