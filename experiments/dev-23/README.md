# DEV-23 真实 Codex 协议与单写者实验

2026-12-01；基线0.14；throwaway adapter 实验。**已取得真实 managed thread 往返、审批、输入、busy、恢复和本地协调证据；未认定完整软件票或发布完成。**

## 版本矩阵

| 候选/运行条件 | 实际结果 | 使用决定 |
|---|---|---|
| 桌面附带 CLI 0.167.0，继承桌面启动环境 | initialize/start/start-turn/history/resume 通过；Default 输入工具不可用；审批 request 到达并正确响应，但命令启动报 `registered Core launch requires an installed app` | 不接受为完整能力组合 |
| 官方 npm `@openai/codex@0.172.0`，继承桌面启动环境 | managed 往返通过；子进程启用 `default_mode_request_user_input` 后真实输入 request 返回 `SHAPE=Circle`；命令启动报 runtime provisioning 不可用 | 环境配置需区分独立进程与桌面 Core |
| 0.172.0，独立子进程不继承 `CODEX_WINDOWS_REGISTERED_CORE` | 保留 read-only sandbox、untrusted/user 审批，实际 request ID 0 返回 accept，命令输出 `WUMODE_APPROVAL_TEST`、exitCode 0 | 支持矩阵的已证实组合；不修改用户持久配置 |

Node 为26.13.1；模型为用户现有配置返回的 `gpt-6.1-sol`，effort low；不是本产品已绑定模型。实验只使用 `experiments/dev-23/workspace`，没有读取或续写用户已有聊天。CLI 自身在用户 Codex home 写入运行状态；这需要超出工作区执行沙箱，未改变 CLI 的 thread sandbox。

## 官方依据与实际差异

- [官方 App Server 文档](https://learn.chatgpt.com/docs/app-server)：initialize/initialized、thread/start/read/resume、turn/start/steer、审批响应；`expectedTurnId` 是 steer 前置条件。
- [官方输入 request 测试](https://github.com/openai/codex/blob/main/codex-rs/app-server/tests/suite/v2/request_user_input.rs) 与[官方工具配置](https://github.com/openai/codex/blob/main/codex-rs/tools/src/tool_config.rs)：Default 模式输入能力与 feature 有关，不能仅凭 RPC 类型存在宣称可用。
- 本机分别运行 `codex app-server generate-ts` / `generate-json-schema`，0.172.0 再导出 TS。关键类型快照和 SHA-256 在 `evidence/protocol-*` 与 `evidence/provenance.json`；完整生成物不纳入 git，可按命令重建。
- 两版 thread 为 paginated；空 thread 上 `thread/read(includeTurns=true)` 返回 `-32601 list_turns is not supported yet`。首轮完成后可读，断线对账采用 `thread/items/list`，不能用空历史错误删除绑定或重建 thread。
- `clientUserMessageId` 在真实历史中体现为 userMessage.clientId；只作为关联证据，**没有验证 provider 幂等去重，不允许以相同 ID 盲重发**。

## 可复核结果与关联

执行 [check-evidence.py](check-evidence.py) 检查真实 transcript，汇总为 [capability-results.json](evidence/capability-results.json)。它验证的是真实捕获，不生成模型 fixture。

主 thread：`01a23111-f510-7f92-9c7a-f03ffe0269e4`。

| 场景 | 输入/预期 | 实际观察 | 状态与证据 |
|---|---|---|---|
| 建 managed thread、接到问题 | 空目录提问颜色 | `Which colour should the test use?` | pass；`cli-0.172.0-transcript.jsonl` |
| idle 续接同 thread | 回答 blue | `COLOUR=BLUE`，新 turn 原 thread | pass；同上 |
| busy 正确/错误 turn ID | steer 指向活跃 turn / stale-turn | 正确接受且输出 `STEER_ACCEPTED`；错误返回 -32600 | pass；`recovery-transcript.jsonl` |
| idle steer | 已完成 turn ID | `no active turn to steer` | pass；同上 |
| 输入 request | Circle/Square 问题，按原 ID 返回 Circle | request ID 0，turn `01a23112-1372-7fb3-9419-170cb81a236a`，`SHAPE=Circle` | pass；主 transcript |
| 工具审批 | 固定 harmless shell 命令 | request ID 0，最终复验 turn `01a23117-a552-7280-be0c-280c61571237`，响应 accept，真实命令完成 exit 0 | pass；`standalone-approval-transcript.jsonl` |
| 过期审批 | 真实已消耗 request 再响应 | 本地拒绝 STALE_OR_MISMATCHED_REQUEST | pass；`recovery-results.json`，不是声称服务端会报错 |
| 双 adapter 进程 | 第二进程申请同 thread OS lease | THREAD_WRITER_CONFLICT，输入未发给 provider | pass；同上 |
| writer 崩溃 | 终止锁持有进程后重新申请 | 新进程取得 OS 锁 | pass；同上 |
| 已持久发送但调用者丢失确认 | 丢弃调用者确认，provider 完成后断线 | 新进程历史中准确找到一个 clientId，不再投递 | pass；同上 |
| 发送后立即硬断线 | item 开始后杀 server，期待历史可证实 | 匹配0条；不能判断未发送或已发未存 | fail（确定性假设）；`early-disconnect-results.json`，策略保持 unknown、不重发 |
| imported 写入 | 非 managed session | 本地明确拒绝 IMPORTED_THREAD_READ_ONLY | pass（本地策略）；不是外部桌面兼容性证明 |
| 外部桌面历史导入/指定 thread 原应用打开 | 需要单独真实桌面测试 | 未操作既有用户聊天，无已验证深链 | not_run；能力关闭 |
| 不支持 busy 的另一个 provider | 需真实负例版本 | 本轮未找到并运行此类版本 | not_run；未验证版本拒绝写入 |

完整原始事件已脱敏，实际 thread/turn/request ID 保留；用户目录替换为 `<USER>`，与实验无关的远程控制/账户通知移除。

## 能力声明和失败策略

供 DEV-24/25 接收的能力约束：managed create/read/start/resume、指定当前 turn 的 steer、按 request ID 的工具审批和输入响应，在上述0.172.0组合有证据。imported history/send/open-in-original 均默认关闭。无法确认版本/feature/环境时关闭对应写入能力并保留输入；不能把一次性成功外推任意版本。

所有应用写入要先验证 registry 中 managed 绑定、目录和身份，再取得跨进程 OS lease。示例 [writer.py](writer.py) 仅验证 Windows lease 与请求消费规则，**尚未接入产品，也不代表 App Server 原生提供单写者**。锁只协调遵守它的 adapter，不能阻止桌面或其他绕过本应用的客户端。实验使用用户现有 Codex home；生产需应用独立受管存储/认证与 writer 边界，或取得真实外部客户端协调证明，不能直接把共享桌面 home 当成已保证隔离。

request 注册必须含连接代次、thread、turn、item、request ID；本示例只做单连接待答表，产品须持久化或在重连失效旧待答表，再从 provider 对账。request ID 可复用为0，不能跨连接凭数字路由。busy 发新内容不能无条件 turn/start；明确 steer 或等待空闲。owner/execution/epoch 是看板领域，本实验未实现，也未因 provider 完成而将任务 Done。

断线后先查历史：唯一匹配可标 provider 接收；无匹配/多匹配/分页未全扫描/读取失败继续 unknown，不能标失败并自动重发。提前硬断线实验证实不能承诺任意时刻 exactly-once；DEV-25 的 durable outbox 必须处理这一边界。

## 验收边界与依赖

| 验收 | 当前状态 | 接收限制 |
|---|---|---|
| AT-070 | not_run（整体）；managed 子场景 pass | 外部导入/原应用打开未验证，能力关闭；产品任务绑定未实施 |
| AT-072 | not_run（整体）；本应用协调子场景 pass | 未验证绕过 adapter 的客户端隔离与不支持 busy 的真实版本；需产品 writer 边界 |
| AT-080 | pass（本票证据分层） | 官方协议、真实版本、失败、能力关闭与后续实现明确区分 |

保持原票 ready（可开始的排期状态），执行记录为“实验已运行，未完成接收”，不改 done。DEV-24/25 不能仅凭本实验脚本视为已实现；DEV-26 也仍有 DEV-07 前置。用户随后明确要求跳过干净机项，已按其指令进入DEV-22与DEV-01项目后端。DEV-23实验本身未修改业务代码；后续实现单独记录，不把这里的脚本当作生产能力。

## 复现入口

```powershell
npm install --prefix tmp/dev23-cli --no-save --ignore-scripts @openai/codex@0.172.0 --cache .npm-cache
$env:DEV23_CODEX_BINARY = (Resolve-Path tmp/dev23-cli/node_modules/@openai/codex-win32-x64/vendor/x86_64-pc-windows-msvc/bin/codex.exe).Path
$env:DEV23_INPUT_FEATURE = '1'
$env:DEV23_STANDALONE = '1'
$env:DEV23_TRANSCRIPT = 'rerun-transcript.jsonl'
python -u experiments/dev-23/probe.py
python -u experiments/dev-23/recovery.py
python -u experiments/dev-23/approval.py
python experiments/dev-23/check-evidence.py
```

真实请求需要用户现有 Codex 认证和模型网络；脚本不读取凭据文件。新建 thread 是实验 side effect，会留在 Codex 历史；未自动删除。`probe.py` 每次会创建新 thread，恢复脚本只使用本实验保存的 thread ID。固定历史证据检查使用本次的文件名；重跑应另归档再调整检查输入，不能混用不同 thread 的结果。
