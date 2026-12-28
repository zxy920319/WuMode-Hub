# Codex 会话观察

旧版 [本地探针](capture_event.py) 仍然只做本地记录。需要联通 Hub 时，使用支持
[活动快照](../../api/session-activity.md) 的 Hub 和带有 `activity` 命令的 Windows WuMode CLI。
启动时的项目绑定保持独立，未授权的设备或项目不能通过观察命令获得权限。

## 按项目选择接入

1. 用现有 `wumode projects --access` 核对设备和项目。上报需要 execution:report，读取需要 read。
2. 执行 `python observer_example.py --device DEVICE_UUID --project PROJECT_UUID`。
   替换两个 UUID。脚本只打印示例，不安装、不覆盖配置。
3. 在对应项目审查需要的事件和命令路径，合并到该项目的 Codex Hooks 配置并按客户端流程信任。
   不要将固定项目的命令放入全局配置。不要重复注册同一事件。
4. 将下面的占位符替换为同一会话和授权。status 只读本机，sync 仅补送未确认的观察。

```text
wumode --session SESSION_UUID --device DEVICE_UUID --project PROJECT_UUID activity status
wumode --session SESSION_UUID --device DEVICE_UUID --project PROJECT_UUID activity sync
```

| 证据 | 可以确认的事 |
| --- | --- |
| 接入清单或示例 | 存在适配方案 |
| 客户端列出命令且已信任 | 当前配置已注册 |
| last_observed 非零 | 本机至少收到过一次符合条件的事件 |
| last_receipt 非零 | Hub 至少确认过一次，pending 才是剩余待补数 |
| Hub 快照 | 当前授权内的汇总与最近状态 |

## 2026-12-25 隔离联验

Codex CLI 0.175.0，两条真实的临时 exec 会话、各自独立的 CODEX_HOME、同一临时授权，
Windows WuMode CLI、回环 HTTPS Hub、一次性 PostgreSQL 17。模型端使用本地 Responses
模拟服务。测试包装器等待新会话绑定，随后把 Hook 输入经管道交给 CLI，未记录原始输入。
B 的 Stop 回调在上报后额外等待 5 秒以便取样。全程未安装全局 Hook，未连接生产环境。

| 按顺序读取同一项目 | A | B | 汇总 |
| --- | --- | --- | --- |
| 仅收到提交 | unknown | unknown | unknown 2 |
| A 工具开始，B 本轮停止 | running | idle | running 1，idle 1 |
| A 第二次模型请求未返回，B 已退出 | running | ended | running 1，ended 1 |
| A 超过 60 秒无新事实 | unknown，expired | ended | unknown 1，ended 1 |
| 放行 A 收尾 | ended | ended | ended 2 |

A 收到 SessionStart、UserPromptSubmit、PreModelRequest、PreToolUse、PermissionRequest、
PreModelRequest、Stop、SessionEnd。B 收到 SessionStart、UserPromptSubmit、PreModelRequest、
Stop、SessionEnd。A 第六条和 B 第五条时各自 pending 为 0。最终序号分别为 8、5。
TestLocalTwoCodexSessions 通过，耗时 70.75 秒。

提交仅表示联系，下一次模型请求或工具活动才表示正在工作。权限请求映射为等待批准。
Stop 和 Interrupt 只停止当轮。SessionEnd 只记录这一代观察结束。
长轮次没有新的可信观察时按时过期，不用进程存活或心跳延长活动。

## 回放与缺口

- CLI 的 TestCodexActivitySignals 覆盖 11 种映射和字段过滤。PostToolUse、Interrupt、
  SubagentStart、SubagentStop 只做了映射回放。本轮未实测恢复、桌面客户端及中断操作。
  本机未发现 PostToolUseFailure，未推导用户等待、工具成功或任务完成。
- TestActivityReceiptReplay 用回环 HTTPS 模拟丢失和错误回执，确认同号补送和授权隔离。
  每次 SessionStart 建立新代次。已经采集的旧事件补送时不改变原代次。
  若客户端本身把旧回调推迟至新代次后首次发出且未提供原代次，无法可靠识别其原属。
- Hub 的 [TestSessionActivityPostgres](../../cmd/core/session_activity_test.go) 覆盖会话去重、
  等待、阻碍、撤权、无票与跨项目等场景。下面是供消费端回放的字段子集。
  正式阻碍来自工单绑定，不能仅凭等待或失联推断。摘要和详情按各自权限重新读取。

```json
[
  {"activity":"running","connection":"connected","last_event":{"kind":"turn_start"}},
  {"activity":"waiting","waiting_for":"user","connection":"connected"},
  {"activity":"idle","bindings":[{"tickets":[{"current":true,"ticket_state":"blocked","block":{"version":1,"at":"2026-12-25T10:00:00Z"}}]}]},
  {"activity":"unknown","connection":"unknown","expired":true,"last_contact":"2026-12-25T10:00:00Z"},
  {"activity":"ended","availability":"ended","last_event":{"kind":"session_end"}}
]
```
