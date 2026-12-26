# 日常业务命令

先核对 `status` 与 `capabilities` 的项目、设备、操作和前提。保持当前设备和项目参数，运行 `wumode business <operation>`。读取时标准输入传 `{}` 或 `{"input":{...}}`，写入时另传唯一 `request_id`（UUID）。例如：

```powershell
'{}' | wumode @w business board.stream
'{"input":{"From":"2027-01-01","Days":7}}' | wumode @w business calendar.personal.agenda
```

对应 `POST /remote/v1/manage`，kind 为 business，task 含 operation、input 及可选 decision。平台从真实设备、目标和当前对话取得身份。context 返回查询结果、写入回执或待决定请求。Agent 不提交 Owner Cookie、身份、角色或任意路由。无操作权限时不提供历史回执。

## 本人决定与恢复

遇到 pending，将 owner_path 交给本人。本人登录后核对项目、操作、对象、版本和影响，再批准或拒绝。链接只定位请求。十分钟内使用相同会话、原请求号和原始输入查询状态。仅在 approved 后给原请求添加 decision 再提交。系统复查授权、目标和内容，并在同一事务中记录执行。拒绝、过期和已执行分别显示。重复提交已执行请求会返回原回执。单次确认不会授予设备访问权，也不会给助手启用后台权限。

输入不合法返回 400，失效身份返回 401，拒绝或确认不匹配返回 403，目标不存在可能返回 404。409 时重读状态和版本，禁止盲目覆盖。通信中断或 503 后以原键和原内容重试。读取中断时重新认证再查询。收到撤销立即停止。外部调用按自身回执核对。

## 操作和回归证据

每行列出同一组入口的验证位置。测试位于 `cmd/core`，其中 testWorkspaceBusiness、testBusinessAssistant 和 testBusinessProject 由 TestBusinessAccess 调用，testBusinessCLI 由 TestBusinessSessionCLI 调用。前者逐入口校验旧授权与撤销后拒绝，另验证重查和原键重放。后者需 WUMODE_TEST_BUSINESS_EXE 及 WUMODE_TEST_BUSINESS_PARITY=1。数据库使用独立 WUMODE_TEST_POSTGRES。外部 GitHub 服务使用测试替身。

| 操作 | 成功路径 | 拒绝路径 | 恢复与回读 | 输入与约束 |
|---|---|---|---|---|
| home.health pending.list board.stream board.properties workspace.project_get workspace.records workspace.timeline workspace.archives workspace.retro_list workspace.changes reviews.list reviews.get board.launch | testWorkspaceBusiness | testWorkspaceBusiness | testBusinessCLI | 只读。pending.list 可传 Today。reviews.get 传 Ticket，board.launch 传关联本设备的 Ticket 和 Session。board.stream 每次取项目完整快照，按 id 比较各卡 row_version。 |
| board.save_properties workspace.retro workspace.record | testWorkspaceBusiness | testBusinessCLI | testWorkspaceBusiness | 属性使用 Version、Data。复盘与记录使用 ID、Version、Title、Body 和来源 Note。记录 Kind 为 approved、rejected 或 deferred 时需本人决定。 |
| workspace.project workspace.archive_file workspace.fact workspace.annotate workspace.sync workspace.import workspace.bind | testBusinessProject | testBusinessProject | testBusinessProject | 项目以 project_get 为基线编辑，传完整项目字段和 Version。归档文件用 ID、TargetRef（当前版本）和 Archived。导入 PR 传 ID 与 Body，备注用 Note，事实传 ID、TargetRef 和 Body。绑定 Name 需本人决定。按 changes 或 archives 回读。 |
| assistant.list assistant.presence assistant.project-summary assistant.history assistant.projectHealth assistant.projectHealth.record assistant.projectHealth.repository assistant.projectHealth.manual assistant.projectHealth.hook assistant.projectHealth.development | testBusinessAssistant | testBusinessAssistant | testWorkspaceBusiness | 只读。history 传 TicketID，projectHealth 传 Operation 和 DeviceID，或使用末尾带具体检查项的命令。检查项沿用网页前提。 |
| assistant.review assistant.develop assistant.cancelDevelopment assistant.answerDevelopment assistant.controlDevelopment | testBusinessAssistant | testBusinessAssistant | testBusinessAssistant | 评审或派发需本人确认 TicketID、SnapshotID、DeviceID、LeaseID，开发另传 TicketVersion 和 Agent。取消、回答和控制以 input.RequestID 指向原派发，外层 request_id 标识这次命令。回答和控制带当前 Sequence。 |
| calendar.personal.agenda calendar.personal.create calendar.personal.edit calendar.personal.delete calendar.personal.move calendar.personal.complete calendar.personal.skip calendar.personal.reopen calendar.personal.future calendar.personal.due calendar.personal.rename calendar.personal.remind calendar.personal.notify | TestBusinessCalendar | TestBusinessCalendar | TestBusinessCalendar | agenda 传 From（日期）及 Days（1–42），读取个人和当前项目。新增传 Kind、Title、Start、Zone，Project 布尔值选择当前项目。更新传 ID 和 Version，重复项另带 Occurrence 和 SlotVersion。due 只改当前项目。remind 为预览，notify 需本人核对 Messenger 和计划时间。测试只验证调度数据、停用拒绝及事务回退，不向外发送。 |
