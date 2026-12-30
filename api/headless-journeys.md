# Hub 无界面验收记录

2026-12-14，按宪章 P12 核对。服务端支持某项操作，不代表当前设备获得了相应授权。先用新版 witchup status 核对项目与有效范围。以下流程不依赖旧桌面 Client，也不需要启动浏览器。

| 网页业务 | 新版 CLI 与服务端操作 | 验证与边界 |
| --- | --- | --- |
| 选择项目、创建、修改、归档、恢复 | projects、--project、manage | 本机隔离配置与 PostgreSQL 测试。只列已配置的授权项目，不自动授予新项目权限 |
| 看板建卡、排序、调整层级、取消、归档与恢复 | manage task、history、context | 实机建卡须传 Tags，空数组有效。已启动或已完成卡不可直接改父级。已完成祖先受保护 |
| 项目 Instructions、规格、参考资料、消息与回执 | manage、history | 草稿、发布历史和版本冲突在隔离数据库验证。发布需独立权限。读取草稿不等于已发布 |
| 任务归属、执行、进度、阻塞与恢复 | claim、start、report、block、resume、ack、handoff | 实机验证归属、冲突、执行和进度。变更后回读 context。传输失败先对账，重试保留原请求体和 request_id |
| 交付与验收 | evidence、complete、context | 实机隔离验证普通任务证据、重放和最终状态。代码任务另需真实合并记录。人工验收不由 Agent 代签 |
| 设备、会话与授权 | status、manage request_access、history | 本人客户端通过 /owner/access 决策。没有代替本人同意的命令，聊天客户端接入未验证 |
| 项目日历、提醒 | manage calendar 及 entry、reminder 操作 | Windows CLI 与隔离服务验证项目重复实例查询、首次 local-preview 提醒、单次改期、完成、跳过和重放。未验证外部送达，不开放私人日历 |
| Vault 配对、派发、控制、回读 | manage vault_pair、vault_dispatch、vault_control、vault_status | 隔离验证 Hub。只派发既有 Codex 读操作，实际设备确认、执行及后台缓存另属 Vault。历史事件不含文件正文 |

## 复验方式

在 Windows 且 Docker 可用时设置 WUMODE_TEST_REMOTE=1，运行
在 WuMode-Cli 中设置 `WUMODE_TEST_HUB_ROOT` 后运行 `go test ./cmd/wumode -run '^TestRemoteWindows$' -count=1 -v`。
测试编译 Windows CLI 和 Linux Hub，通过本地 TLS 连接一次性 PostgreSQL。
建卡回读与执行使用两个独立样本。执行样本预置普通叶子任务和验收条件。
首次 report 已提交后主动断开连接，随后重试，核对仅一条记录。
同机不同会话、独立设备、撤销、缺少授权和验收证据均有断言。
不使用真实项目令牌。对一次性测试库设置 WUMODE_TEST_POSTGRES 后运行
`go test ./cmd/core -run 'TestOwnerSessions|TestVaultPostgres' -count=1`
可复验迁移、规划和设备事件。设备状态变化由测试夹具模拟。

## 线上只读核对与已授权整理

本次回读 Hub Instructions 发布版为 4，历史桌面材料中的第 5 版附加条款尚未确认迁入，未以旧稿覆盖。宪章发布版为 2，含 P12。仓库改名后 GitHub 数字身份不变，旧 URL 缺少有效绑定修订，重新关联后代码任务准备成功。

本批 12 张卡中，4 张待办已通过新版 CLI 移到改进待办表，并逐一核对父卡、描述、标题、标签、优先级和状态。其余 8 张已开工或完成，保留原层级。未部署、未修改生产授权、未连接真实 Vault。不能据此认定当前线上版本与主分支一致，或所有网页操作已经具备等价的无界面入口。

## 提醒投递状态

`manage calendar` 的每条提醒保留队列状态和尝试次数。`delivery.channel` 区分仅测试的 local-preview 和正式 Messenger。创建或修改测试提醒时，命令回执直接返回通道和入队状态，重放仍是原回执。查询当前状态请重新读取日历。

`delivery.consumer` 为 none、messenger_running 或 not_running_here，仅说明当前 Core 进程的消费循环，不能证明下游健康。`last_attempt` 为空表示尚无尝试，非空时列出时间、结果和可用的收据。队列 delivered 表示服务受理，收据用于关联。`device_visibility` 为 unknown，无法证明手机已显示。发送后失联须先核对收据，勿据此新建提醒重发。沿用已有幂等投递策略，不增加发送方。

## 项目重复任务的单次操作

通过 `witchup manage` 从标准输入传 JSON。`object_id` 为当前项目的重复任务 ID。使用日历读取权限查询本地日期起的 1 至 366 天，按改期后的日期返回实例。首次读取会按网页规则生成实例。

```json
{"kind":"occurrences","object_id":"<series>","task":{"From":"2030-07-12","Days":7}}
```

写入需要日历写入权限。使用返回的 `row_version` 和实例的 `id`、`slot_version`。每次新操作使用新的 UUID，重试原样重发。示例中的 Start 沿用条目协议，以 Z 编码日历所在时区的墙上时间。Due 表示绝对时刻。

```json
{"kind":"create_reminder","object_id":"<series>","row_version":1,"request_id":"<uuid>","task":{"Occurrence":"<id>","SlotVersion":1,"Due":"2030-07-12T08:30:00Z"}}
{"kind":"move_occurrence","object_id":"<series>","row_version":1,"request_id":"<new-uuid>","task":{"Occurrence":"<id>","SlotVersion":1,"Start":"2030-07-12T12:00:00Z"}}
```

`complete_occurrence` 和 `skip_occurrence` 使用相同版本字段，无需 Start。单次操作保留 ID 并推进实例版本。返回 `previous_reminders_invalidated=true` 和 `reminders_created=0`，旧版待发送提醒失效，不撤回已经派发的消息。改期后按需用新版本重新设置提醒。

### 浏览器按编号找任务

已登录的工作区所有者通过带 CSRF 的 POST /app/board/find 发送 `{"query":"WU-21"}`。编号不区分大小写，短序号补齐三位。只返回当前工作区可见、未归档任务的 id、title、key、state、project、name。转移后按当前项目定位。成功未命中返回空数组，客户端不得在请求失败时改用旧缓存跳转。

同一入口也接受 1 至 200 字符关键词。关键词匹配当前项目名、编号、介绍以及任务标题和描述，最多返回 16 条，kind 区分 project 与 ticket。想法和笔记各走原有独立授权接口，各限八条。输入仅用于当前检索，返回时在同标签会话临时恢复。
