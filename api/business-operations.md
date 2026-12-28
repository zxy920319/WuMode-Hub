# 日常业务命令

先核对 `status` 与 `capabilities` 的项目、设备、操作和前提。保持当前设备和项目参数，运行 `wumode business <operation>`。读取时标准输入传 `{}` 或 `{"input":{...}}`，写入时另传唯一 `request_id`（UUID）。例如：

```powershell
'{}' | wumode @w business board.stream
'{"input":{"From":"2027-01-01","Days":7}}' | wumode @w business calendar.personal.agenda
```

对应 `POST /remote/v1/manage`，kind 为 business，task 含 operation、input 及可选 decision。平台从真实设备、目标和当前对话取得身份。context 返回查询结果、写入回执或待决定请求。Agent 不提交 Owner Cookie、身份、角色或任意路由。无操作权限时不提供历史回执。

## 本人决定与恢复

遇到 `pending`，将 `owner_path` 交给本人。本人登录后核对项目、操作、对象、版本和影响，再批准或拒绝。链接只定位请求。单次确认不会改变设备授权或开启后台执行。

1. 在原登记、原对话和原项目中保留 `request_id`、操作和原始 `input`，包括字段顺序与版本。把 `context.decision` 作为标准输入的 `decision`，运行 `wumode business <operation> --check`。新对话只引导用户回原会话，不借用身份。请勿把不带决定的创建请求当作只读查询。
2. 只读查询仍走 `manage` 的 `business`，CLI 将决定引用序列化为 `task.check_decision`，不发送执行字段 `task.decision`。二者互斥。Hub 先核验实时权限，再按工作区、项目、设备、Agent、会话、请求号、决定引用、操作与输入匹配原记录。查不到或不匹配返回 403，不透露请求内容。查询不创建、消耗或延期。旧 Hub 拒绝未知字段时停止，禁止降级成写入。
3. 十分钟窗口内仅在 `approved` 后核对实时授权、操作能力、目标和版本，再将同一输入去掉命令行的 `--check` 提交一次。服务端在事务中复核并记录执行。`cancelled`、`expired`、撤销及身份变化均停止。
4. 已持有决定引用但执行回执丢失时先用 `--check` 核对。`applied` 表示已执行，回读目标。需要原回执时，仅用相同登记和会话重放完整已批准请求（含原决定），不得换请求号。执行与读取回执都要重新核验有效授权。

输入不合法返回 400，失效身份返回 401，拒绝或确认不匹配返回 403，目标不存在可能返回 404。409 时重读状态和版本，禁止盲目覆盖。通信中断或 503 后以原键和原内容重试。读取中断时重新认证再查询。收到撤销立即停止。外部调用按自身回执核对。

## 操作和回归证据

每行列出同一组入口的验证位置。测试位于 `cmd/core`，其中 testWorkspaceBusiness、testBusinessAssistant 和 testBusinessProject 由 TestBusinessAccess 调用，testBusinessCLI 由 TestBusinessSessionCLI 调用。前者逐入口校验旧授权与撤销后拒绝，另验证重查和原键重放。后者需 WUMODE_TEST_BUSINESS_EXE 及 WUMODE_TEST_BUSINESS_PARITY=1。数据库使用独立 WUMODE_TEST_POSTGRES。外部 GitHub 服务使用测试替身。

| 操作 | 成功路径 | 拒绝路径 | 恢复与回读 | 输入与约束 |
|---|---|---|---|---|
| workspace.link_pull workspace.pull_links workspace.recheck_pulls | testBusinessProject | testBusinessProject | testBusinessProject | 关联时传 ID、TicketID 和 Body（同仓 PR 网址），补录必须有 Note。pull_links 读历史，recheck_pulls 复查开放 PR。写入需外层 request_id。详见 [验票](code-delivery.md#ticket-links)。 |
| home.health pending.list board.stream board.properties workspace.project_get workspace.records workspace.timeline workspace.archives workspace.retro_list workspace.retro_get workspace.changes reviews.list reviews.get board.launch | testWorkspaceBusiness | testWorkspaceBusiness | testBusinessCLI | 只读。pending.list 可传 Today，按优先级列出待发布审批（kind=3，含已完成任务）、待回答（0）、受阻（1）、到期（2），隐藏纯依赖等待与在线恢复中的任务。reviews.get 传 Ticket，board.launch 传关联本设备的 Ticket 和 Session。board.stream 每次取项目完整快照，按 id 比较各卡 row_version。 |
| board.save_properties workspace.retro workspace.record | testWorkspaceBusiness | testBusinessCLI | testWorkspaceBusiness | 属性使用 Version、Data。复盘与记录使用 ID、Version、Title、Body 和来源 Note。记录 Kind 为 approved、rejected 或 deferred 时需本人决定。 |
| workspace.project workspace.archive_file workspace.fact workspace.annotate workspace.sync workspace.import workspace.bind | testBusinessProject | testBusinessProject | testBusinessProject | 项目以 project_get 为基线编辑，传完整项目字段和 Version。归档文件用 ID、TargetRef（当前版本）和 Archived。导入 PR 传 ID 与 Body，备注用 Note，事实传 ID、TargetRef 和 Body。绑定 Name 需本人决定。按 changes 或 archives 回读。 |
| assistant.list assistant.presence assistant.project-summary assistant.history assistant.projectHealth assistant.projectHealth.record assistant.projectHealth.repository assistant.projectHealth.manual assistant.projectHealth.hook assistant.projectHealth.development | testBusinessAssistant | testBusinessAssistant | testWorkspaceBusiness | 只读。history 传 TicketID，projectHealth 传 Operation 和 DeviceID，或使用末尾带具体检查项的命令。检查项沿用网页前提。 |
| assistant.review assistant.develop assistant.cancelDevelopment assistant.answerDevelopment assistant.controlDevelopment | testBusinessAssistant | testBusinessAssistant | testBusinessAssistant | 评审或派发需本人确认 TicketID、SnapshotID、DeviceID、LeaseID，开发另传 TicketVersion 和 Agent。取消、回答和控制以 input.RequestID 指向原派发，外层 request_id 标识这次命令。回答和控制带当前 Sequence。 |
| calendar.personal.agenda calendar.personal.create calendar.personal.edit calendar.personal.delete calendar.personal.move calendar.personal.complete calendar.personal.skip calendar.personal.reopen calendar.personal.future calendar.personal.due calendar.personal.rename calendar.personal.remind calendar.personal.notify | TestBusinessCalendar | TestBusinessCalendar | TestBusinessCalendar | agenda 传 From（日期）及 Days（1–42），读取个人和当前项目。新增传 Kind、Title、Start、Zone，Project 布尔值选择当前项目。更新传 ID 和 Version，重复项另带 Occurrence 和 SlotVersion。due 只改当前项目。remind 为预览，notify 需本人核对 Messenger 和计划时间。测试只验证调度数据、停用拒绝及事务回退，不向外发送。 |

## 复盘的按版本回读

设备沿用当前项目的 business 授权。通过 `workspace.retro_get` 查询时，input 只传 ID（报告 UUID）或 TicketID（原票 UUID），可附 Revision，省略或零取最新版本。未找到返回 404。history 按版本升序，report.runs 提供提交当时的 execution、snapshot、result、merges 和 evidence，不返回 checkout。早期报告没有关联或证据时按原 ID 查阅，不从标题推断。

records 只列所选版本的 candidate 和同一记录 ID 的后续版本。分别核对批准、行动、落实、效果验证，允许空数组。修订不会把旧决定转到新版。写入沿用网页共用的 workspace.retro，使用稳定 request_id 和完整的 ID、TicketID、RetroKind（success、failure 或 comparison）、Title、Body、Version（新建为零）。旧客户端省略绑定和类型时沿用原值。非最新基线返回 409。重试保留原请求，冲突时核对历史。

新版 Client 的 review get、review create、review revise 使用相同 JSON 信封。写入先查 capabilities，再按确切版本回读。旧 Hub 缺查询能力时不写。无数据迁移。用临时 PostgreSQL，设置 WUMODE_TEST_BUSINESS_EXE 为已编译客户端绝对路径并设置 WUMODE_TEST_BUSINESS_PARITY=1、WUMODE_TEST_REVIEW=1，运行 `go test ./cmd/core -run TestBusinessSessionCLI -count=1`。
