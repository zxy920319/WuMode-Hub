# #206 首次使用与恢复验证

2026-12-27 在 Windows 使用 Hub 基线 7d5441f 和独立临时 PostgreSQL、HTTPS Hub、无头 Edge。服务通过正常 Bootstrap 初始化工作区，未预置项目或任务。测试用一次性 Owner 登录，未使用生产凭据。模拟的故障只在真实请求成功之后丢弃浏览器回执。

## T1 记录并找回目标

| 布局 | 登录成功 | 无仓库项目创建 | 丢回执后重试完成 | 新页面找回目标并核对 README |
| --- | ---: | ---: | ---: | ---: |
| 1440 × 900 | 918 ms | 1,072 ms | 1,153 ms | 1,391 ms |
| 390 × 844 触屏模拟 | 694 ms | 855 ms | 932 ms | 1,184 ms |

时间从浏览器就绪后开始，单次累计值，不代表真人操作时长。每次只填登录密码、项目名和目标，额外表单 0。通过设置向导建项目，切换到概览，记录核对 README 安装步骤的目标。保存后尝试核对并重试，关闭页面再打开原概览。核对网页及看板查询返回同一 ID、原始标题与 todo 状态。每个工作区只发送一次建票写入，无受管派发。手动入口可以打开只读要求。核对实际 README 中的安装、检查和启动命令，未执行安装。

在独立测试库设置 WUMODE_TEST_POSTGRES 并安装工作区依赖后运行以下命令。浏览器按 Windows Edge 或 Linux Chrome 选择。临时账号与证书仅供测试。

```powershell
npm run build -w @wumode/web
$env:WUMODE_TEST_FIRST_GOAL='1'
go test -count=1 -v ./cmd/core -run '^TestFirstGoalBrowser$'
```

## 其他入口的证据边界

- T2 和 T3 需要隔离的 Deck 单装与全新电脑。WI-121 记录本机 0.1.58，在线 Hub 摘要曾返回 404。没有用本机已绑定环境替代全新配对。
- T4 在 Client 27d3ad2 执行 `go test ./cmd/wumode -count=1 -run '^Test(Cursor|Hook|MultiRoot|OfflineNote|SummarizeNext|DSHHook|RoundBound)'`，18 项通过。含旧 Cursor 迁移、会话前缀、无配置写入、选票过滤、断线同键恢复。WI-092 的实机部分由用户接手，未重新操作编辑器。
- T5 在临时数据库运行 `go test -count=1 ./cmd/core -run '^TestAssistant$'`，含 operation_health 通过。测试用设备和授权数据，未派发真实模型任务。
- T6 参考 WI-117 的协议与进程模拟记录。真实工具、端到端撤权、真人操作、复杂多 Agent 交付与最终成果使用未验证。T7–T10 按 #388 和 #346 的独立证据核对，不计入 T1 结果。

本次不操作 #467 的安装验收，不将以上分项合计为六类场景的连续实机验收。
