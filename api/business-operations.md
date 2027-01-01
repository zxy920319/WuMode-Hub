# 日常业务命令

先核对 `status` 与 `capabilities` 的项目、设备、操作和前提。保持当前设备和项目参数，运行 `wumode business <operation>`。读取时标准输入传 `{}` 或 `{"input":{...}}`，写入时另传唯一 `request_id`（UUID）。例如：

```powershell
'{}' | wumode @w business board.stream
'{"input":{"From":"2027-01-01","Days":7}}' | wumode @w business calendar.personal.agenda
```

对应 `POST /remote/v1/manage`，kind 为 business，task 含 operation 和 input。平台从真实设备、目标和当前对话取得身份。context 返回查询结果或写入回执。每次读取、写入和重试都校验当前工作区授权。

## 直接写入与恢复

日常操作使用已有工作区授权。仓库绑定只关联 GitHub 已可访问的仓库，不会扩大 GitHub App 的访问范围。例如，把项目绑定到已经可读的仓库并核对结果：

```powershell
$body = @{request_id=[guid]::NewGuid(); input=@{ID=[guid]::NewGuid(); Name='id:4711'}} | ConvertTo-Json -Compress
$body | wumode @w business workspace.bind
'{}' | wumode @w overview
```

写入返回实际结果。送达未知时先回读目标，必要时在原会话以相同操作、输入与 request_id 重试。内容不同或版本冲突返回 409，先核对当前状态。400 表示输入无效，401 或 403 时停止，不能切换身份重试。

升级时先迁移并更新 Hub，再更新 CLI。迁移删除旧的临时请求内容，已完成的业务成果保持不变。旧请求号不能触发新写入，旧客户端的查询参数也不会被当成写入。

## 操作和回归证据

每行列出同一组入口的验证位置。测试位于 `cmd/core`，其中 testWorkspaceBusiness、testBusinessAssistant 和 testBusinessProject 由 TestBusinessAccess 调用，testBusinessCLI 由 TestBusinessSessionCLI 调用。前者逐入口校验旧授权与撤销后拒绝，另验证重查和原键重放。后者使用 WUMODE_TEST_BUSINESS_EXE 指定的当前 Client，默认核对跨会话目标、读写、冲突及撤权。见[联验步骤](../docs/external-agent-login.zh-CN.md#跨端联验)。数据库使用独立 WUMODE_TEST_POSTGRES。外部 GitHub 服务使用测试替身。

| 操作 | 成功路径 | 拒绝路径 | 恢复与回读 | 输入与约束 |
|---|---|---|---|---|
| deck.receiver | testWorkspaceBusiness | testWorkspaceBusiness | testWorkspaceBusiness | Deck 用当前工作区授权恢复本机接收。传 registration、workspace 和本机生成的凭据指纹 fingerprint，外层 request_id 在重试时保持不变。只返回本设备及根项目，不返回密钥。撤销、身份不符或另一实例仍在线时拒绝接管。 |
| workspace.link_pull workspace.pull_links workspace.recheck_pulls | testBusinessProject | testBusinessProject | testBusinessProject | 关联时传 ID、TicketID 和 Body（同仓 PR 网址），补录必须有 Note。pull_links 读历史，recheck_pulls 复查开放 PR。写入需外层 request_id。详见 [验票](code-delivery.md#ticket-links)。 |
| home.health pending.list board.stream board.properties workspace.project_get workspace.records workspace.timeline workspace.archives workspace.retro_list workspace.retro_get workspace.changes reviews.list reviews.get board.launch | testWorkspaceBusiness | testWorkspaceBusiness | testBusinessCLI | 只读。pending.list 可传 Today，按优先级列出待发布审批（kind=3，含已完成任务）、待回答（0）、受阻（1）、到期（2），隐藏纯依赖等待与在线恢复中的任务。reviews.get 传 Ticket，board.launch 传关联本设备的 Ticket 和 Session。board.stream 每次取项目完整快照，按 id 比较各卡 row_version。 |
| board.save_properties workspace.retro workspace.record | testWorkspaceBusiness | testBusinessCLI | testWorkspaceBusiness | 属性使用 Version、Data。复盘与记录使用 ID、Version、Title、Body 和来源 Note。如实记录用户已作出的采纳、拒绝或暂缓决定，保持原建议标题、来源和版本。 |
| workspace.project workspace.archive_file workspace.fact workspace.annotate workspace.sync workspace.import workspace.bind | testBusinessProject | testBusinessProject | testBusinessProject | 项目以 project_get 为基线编辑，传完整项目字段和 Version。归档文件用 ID、TargetRef（当前版本）和 Archived。导入 PR 传 ID 与 Body，备注用 Note，事实传 ID、TargetRef 和 Body。绑定传 ID 与 Name，通过 overview 核对。按 changes 或 archives 回读。 |
| assistant.list assistant.presence assistant.project-summary assistant.history assistant.projectHealth assistant.projectHealth.record assistant.projectHealth.repository assistant.projectHealth.manual assistant.projectHealth.hook assistant.projectHealth.development | testBusinessAssistant | testBusinessAssistant | testWorkspaceBusiness | 只读。history 传 TicketID，projectHealth 传 Operation 和 DeviceID，或使用末尾带具体检查项的命令。检查项沿用网页前提。 |
| assistant.review assistant.develop assistant.cancelDevelopment assistant.answerDevelopment assistant.controlDevelopment | testBusinessAssistant | testBusinessAssistant | testBusinessAssistant | 评审或派发传 TicketID、SnapshotID、DeviceID、LeaseID，开发另传 TicketVersion 和 Agent。云端评审用 ConfirmCodex 或与当前模型匹配的 ConfirmEndpoint 指明发送目标。取消、回答和控制以 input.RequestID 指向原派发，外层 request_id 标识这次命令。回答和控制带当前 Sequence。 |
| calendar.personal.agenda calendar.personal.create calendar.personal.edit calendar.personal.delete calendar.personal.move calendar.personal.complete calendar.personal.skip calendar.personal.reopen calendar.personal.future calendar.personal.due calendar.personal.rename calendar.personal.remind calendar.personal.notify | TestBusinessCalendar | TestBusinessCalendar | TestBusinessCalendar | agenda 传 From（日期）及 Days（1–42），读取个人和当前项目。新增传 Kind、Title、Start、Zone，Project 布尔值选择当前项目。更新传 ID 和 Version，重复项另带 Occurrence 和 SlotVersion。due 只改当前项目。remind 为预览，notify 使用已启用的 Messenger，返回通知编号、渠道和计划时间。测试只验证调度数据、停用拒绝及事务回退，不向外发送。 |

## 复盘的按版本回读

设备沿用当前项目的 business 授权。通过 `workspace.retro_get` 查询时，input 只传 ID（报告 UUID）或 TicketID（原票 UUID），可附 Revision，省略或零取最新版本。未找到返回 404。history 按版本升序，report.runs 提供提交当时的 execution、snapshot、result、merges 和 evidence，不返回 checkout。早期报告没有关联或证据时按原 ID 查阅，不从标题推断。

records 只列所选版本的 candidate 和同一记录 ID 的后续版本。分别核对批准、行动、落实、效果验证，允许空数组。修订不会把旧决定转到新版。写入沿用网页共用的 workspace.retro，使用稳定 request_id 和完整的 ID、TicketID、RetroKind（success、failure 或 comparison）、Title、Body、Version（新建为零）。网页支持仅项目和一般类型。绑定工单后不可省略或更换工单，选定类型后不可省略类型。非最新基线返回 409。重试保留原请求，冲突时核对历史。

新版 Client 的 review get、review create、review revise 使用相同 JSON 信封。写入先查 capabilities，再按确切版本回读。缺查询能力时不写。无数据迁移。用临时 PostgreSQL，设置 WUMODE_TEST_BUSINESS_EXE 为已编译客户端绝对路径并设置 WUMODE_TEST_REVIEW=1，运行 `go test ./cmd/core -run TestBusinessSessionCLI -count=1`。
