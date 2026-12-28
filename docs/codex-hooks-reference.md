# Codex Hooks：事件、能力与本项目接入边界

核查日期：2026-11-30。依据当前官方文档；本机只读查询得到 CLI `0.167.0`。文档能力与本机实际接通情况分别陈述，不据此宣称所有桌面版本都已验证。

## 官方文档

- [Hooks 完整说明](https://learn.chatgpt.com/docs/hooks)：配置位置、信任、事件输入输出、命令及 MCP handler。
- [事件列表](https://learn.chatgpt.com/docs/hooks#hooks)。
- [项目／用户配置位置](https://learn.chatgpt.com/docs/hooks#where-codex-looks-for-hooks)。
- [审核并信任 hooks](https://learn.chatgpt.com/docs/hooks#review-and-trust-hooks)。
- [MCP tool hooks](https://learn.chatgpt.com/docs/hooks#mcp-tool-hooks)。
- [App Server](https://learn.chatgpt.com/docs/app-server)：另一个集成接口，提供线程和轮次状态，不是 hook 配置文件。
- [生成的 schema](https://github.com/openai/codex/tree/main/codex-rs/hooks/schema/generated)：main 分支可能超前于发布版本，应以发布文档和实际支持版本为准。

## 当前官方列出的 14 种事件

| 事件 | 触发时机 | 能做什么／限制 |
|---|---|---|
| `SessionStart` | 会话启动、恢复、清空、压缩后恢复或 fork；source 区分来源 | 可提供模型可见的附加上下文，适合装载项目指令或恢复提示 |
| `SessionEnd` | 主线程会话真正结束，例如正常关闭、归档／删除仍打开的会话，或满足文档中的空闲关闭条件 | 可保存状态、清理；只是切换聊天不会立即触发；不用于 subagent，不支持 MCP handler，不能阻止结束 |
| `SubagentStart` | 子 agent 开始 | 可向子 agent 提供上下文；包含 agent 标识 |
| `SubagentStop` | 子 agent 停止 | 可给出继续工作的反馈；有专门输出约定，勿映射成业务任务完成 |
| `UserPromptSubmit` | 用户提示提交、即将处理 | 可加入上下文或阻止该提示；适合每轮核对项目最新要求；含 turn_id |
| `PreToolUse` | 支持的工具执行前 | 可检查、拒绝、改写工具输入或补充上下文；覆盖 shell、apply_patch、MCP 及多数本地函数工具，不覆盖全部工具路径 |
| `PermissionRequest` | 即将请求操作批准时 | 可允许、拒绝或交回通常审批流程；无须审批的调用不会触发 |
| `PostToolUse` | 支持的工具产生输出后，包括 shell 非零退出 | 可提供检查反馈或停止后续正常处理；不能撤销已发生的工具副作用 |
| `PreModelRequest` | 每次模型请求尝试前，包含重试 | 诊断事件；不能修改模型上下文或阻止请求 |
| `PostModelRequest` | 每次模型请求尝试有结果后 | 记录 completed／failed／cancelled、错误及可取得的 token usage；诊断用途，不能修改上下文或阻止请求 |
| `PreCompact` | 上下文压缩前 | 可检查手动／自动压缩阶段并通过支持的输出停止；不应把压缩视为任务结束 |
| `PostCompact` | 上下文压缩后 | 可做压缩后处理；重新提供上下文可结合 source 为 compact 的 SessionStart |
| `Stop` | 主线程准备停止本轮时 | 可检查收尾并请求继续；block 在这里表示继续工作，不是拒绝任务；不会证明 Ticket 验收通过 |
| `Interrupt` | 用户中断正在执行的主线程轮次 | 可记录中断、清理；不在 idle 或 subagent 上触发，不能阻止中断或重新启动轮次 |

以上能力是对 [官方 Hooks 文档](https://learn.chatgpt.com/docs/hooks) 的中文归纳。各事件可用字段和输出格式不同，不应把一种事件的输出直接套到其他事件。

## Hook 是如何关联 session 的

配置通常按系统、用户、可信项目及插件等来源加载，不要求为每个聊天手写一份。命令 handler 从 stdin 接收 JSON，共同字段通常包括 session_id、cwd、hook_event_name 等，轮次事件另列 turn_id；子 agent 事件还需使用 agent_id，因为子 agent 的 session_id 是父会话 ID。[字段说明](https://learn.chatgpt.com/docs/hooks#common-input-fields)

本项目应把工具 session／agent、turn 与平台 project／collaboration session／execution 显式绑定。不能只用工具名称或 cwd 决定更新哪张任务卡，也不应直接上传事件中可取得的 prompt、完整工具载荷或聊天正文。

## 配置与 handler

可信项目可使用 `.codex/hooks.json`；Windows 用户级为 `%USERPROFILE%\.codex\hooks.json`（CODEX_HOME 未自定义时）。也支持配置文件内联定义。项目 hook 需要对应目录受信任；非托管 hook 的具体定义／变更须经过审核信任。CLI 可通过 `/hooks` 检查；官方同时说明桌面端的 Review hooks 或 Settings > Hooks 入口。[配置与审核](https://learn.chatgpt.com/docs/hooks#review-and-trust-hooks)

`command` handler 执行脚本；`mcp_tool` handler 调用已连接 MCP 服务的工具。MCP hook 不负责启动或重连服务；MCP handler 是同步调用，SessionEnd 不支持它。文档中的 prompt／agent handler 当前会被解析但跳过，不能当作已支持能力。[handler 配置](https://learn.chatgpt.com/docs/hooks#config-shape)

Interrupt 与 SessionEnd 的 command handler 默认约 1 秒，配置上限 3 秒，宜快速保存最小事件，再由本地组件可靠转发。不要在其中做耗时下载或完整复盘。[超时规则](https://learn.chatgpt.com/docs/hooks#config-shape)

## 对witchup的建议映射（设计建议，非已实现）

1. **指令核对**：SessionStart 与 UserPromptSubmit 获取平台当前 Instructions／工具清单版本，提供必要的上下文或明确要求读取；必要时结合 PreToolUse 检查受影响操作。不能用 PreModelRequest 注入指令，它是诊断事件。
2. **运行观察**：UserPromptSubmit 作为提交新轮次的信号；Interrupt 记录明确用户中断；Stop 记录收尾观察。UserPromptSubmit 可能被阻止，Stop hook 可能让轮次继续，因此这些信号不能独立证明持续 running 或最终结束。
3. **更精确的轮次状态**：如采用 App Server，可使用 turn/started、turn/completed 及 completed／interrupted／failed 结果，并通过 thread/status/changed 等读取 active／idle 状态。这些名称来自 [App Server 官方接口](https://learn.chatgpt.com/docs/app-server)，实际连接桌面现有会话仍需集成验证。
4. **业务完成**：平台按 Ticket 验收、证据、归属和已核对版本决定是否 Done。该门槛来自本项目设计，不是 Codex 生命周期事件自带的业务保证。
5. **缺失事件**：异常退出、接入断开或未收到终止信息时显示未知；不自动释放归属、不自动完成，也不自动唤醒外部 AI。

## 当前本地文件与验证状况

- 配置示例：[hooks.example.json](../experiments/codex-session-status/hooks.example.json)。
- 项目配置：[.codex/hooks.json](../.codex/hooks.json)。
- 事件过滤探针：[capture_event.py](../experiments/codex-session-status/capture_event.py)。

现有配置只注册 UserPromptSubmit、Stop、Interrupt、SessionEnd，不能据此推断 Codex 只支持四种事件。本轮未修改 hook 配置或探针，也未要求实际中断测试；本机 hook 信任、真实事件到达、服务端转发及云端接收的端到端链路仍未验证。mockup 中的连接、版本核对和运行状态均为模拟。

## 2026-12-25 追加验证

Codex CLI 0.175.0 已在隔离环境经 WuMode CLI 将两个真实会话的观察传至本机 Hub。
参见[按项目接入、脱敏快照与测试边界](../experiments/codex-session-status/README.md)。
仓库的项目配置和本机全局配置均保持原状。
