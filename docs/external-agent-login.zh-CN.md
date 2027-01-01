# WuMode Hub 外部会话接入

## Windows Go CLI

当前独立仓库为 [WuMode-Cli](https://github.com/zxy920319/WuMode-Cli)。命令使用 `wumode`。用 `Get-Command wumode` 检查用户 bin 路径，用 `go version -m` 加可执行文件路径核对构建来源。每次通过 Shell 调用，命令结束后退出。外部 Agent 使用自己的 `--session` 或 `WUMODE_SESSION_ID`，无需设置 CODEX_THREAD_ID。可用 `wumode skill list` 检查随附技能。复用现有设备前先核对项目和操作权限。

- 仅 Hub 时，按项目读取 context，核对身份后进行正式写入。重试保留原始请求和会话。
- 仅本机时，按 Deck 仓库 desktop/CLIENT.md 使用受控摘要和已有作业查询。Client 的 desktop check-binding 只比较本机绑定指纹，不能证明宿主运行或获得远程权限。
- 共存时分别核对项目、设备、执行和快照。上报方只有一个。Desktop 原生配对和本人确认保留在本机。

升级前在独立目录验证候选程序，保留原二进制和加密配置。回退时使用原程序复查同一票和会话，撤销后旧程序也必须拒绝。不要将密文或令牌复制到仓库。复测时用临时 PostgreSQL 的 WUMODE_TEST_POSTGRES，设置 WUMODE_TEST_PREVIOUS_EXE 和 WUMODE_TEST_BUSINESS_EXE 为可信旧版及候选版的不同绝对路径。运行 `go test ./cmd/core -count=1 -run TestBusinessSessionCLI`。此测试使用临时 HTTPS Hub、隔离用户目录和独立 CLI 进程，覆盖无 Codex 环境、更新回退、跨项目拒绝与断线对账。原生 Desktop 宿主及摘要管道的验收见 ASSISTANT-054。

先运行 `wumode projects --access`，按来源和项目 UUID 选择有效授权。`use_device_flag` 为真时，所有命令均使用 `wumode --device <设备 UUID> --project <项目 UUID>` 前缀，否则使用 `wumode --project <项目 UUID>`。运行 `status` 核对权限。`wumode projects` 只返回去重的 UUID。离线时列表可能不完整，不能据此要求重新授权。

新版 CLI 可用 `wumode projects --diagnostics` 仅查看已核实的授权路径数和失败分类计数，不打印项目或设备标识。unconfigured 表示当前会话没有可用来探测的本地配置，partial 表示仅部分可用，unavailable 表示均未核实。revoked_or_invalid 包含撤销和凭据无效，access_denied 表示拒绝访问或不可见。timeout、probe_failed 需要先核实网络和服务，invalid_profile 或 device_mismatch 需要检查本机配置。最多同时探测 4 项，每项最多 4 秒，网络探测总预算 10 秒。

创建项目时选择目标工作区内 `project_create` 为真的连接，核对 `workspace_scopes` 中的 `project:create`。统一授权页可单独勾选此项，默认关闭。创建项目不会自动获得新项目的访问权。

请在完成代码票前先按[交付协议](../api/delivery.zh-CN.md)登记影响、校验发布授权和证据、提交逐仓 PR 到 main 的完整链。

代码卡准备时须先验证 GitHub 绑定。仅保存仓库地址不能用于交付验证。仓库改名时核对 GitHub 数字 ID，更新项目地址后在变更日志中重新连接。启动时 `workspace_report` 包含 `github_id`（数字）、`branch`、`target_branch`、`base_commit`、`checkout` 和 `dirty`（布尔值），并如实报告工作区状态。

`manage` 的 JSON 请求含会话和项目字段最多 2 MiB，`complete` 最多 256 KiB，其他请求为 4096 字节。可先将相同 JSON 输入 `complete --check-size`，在本地计算包含会话字段的请求字节数、上限和剩余额度。此操作不提交、不校验验收内容。标准输入本身也必须在上限内，超限会拒绝整份请求，不截断。旧版 Hub 仍限制完成请求为 4096 字节。响应上限 32 MiB，默认推荐按页查询 history。旧请求 `{}` 和仅含 `object_id` 的请求保持原行为，长历史仍可能超限。

- 版本目录用 `{"object_id":"<文档 UUID>","history_page":"index"}`，每页最多 50 版。将 index 换成 revisions 可读正文，每页最多 2 版。按版本降序，在下一次请求中保留文档和模式，将 `context.next_before_revision` 填到 `before_revision`。返回 null 时结束。保存游标即可续读，期间新发布的版本从首页另取。
- 单版正文加 `"exact_revision":7`，不能同时指定 before_revision。版本号为正整数。
- 会话单独用 `{"history_page":"sessions"}`，每页最多 100 条，按 UUID 升序。将 `context.next_after_session` 作为下一次的 `after_session`，直到 null。会话列表为实时查询，新增会话可能排在已读位置之前。
- 分页需要支持该功能的 CLI 与 Hub。依然需要当前项目读取权限。旧服务的管理回执可能缺少设备 ID。遇到响应无效，先核对对象及版本，再决定是否原键重试。

在 Windows 上从 Ticket 详情的「关联会话」选择原会话。安装新版 CLI 后，可在 Vault 的「执行与权限」勾选允许通过链接打开 WuMode 并点击「注册启动器」，或手动运行 `wumode register-uri`。退出 Vault 后仍可使用。浏览器可能要求确认打开应用，网页不能确认实际启动。未注册时复制命令到原设备终端运行，无需注册。仅支持有有效授权、匹配原目录和本机记录且无活跃写入的 Codex 会话。不可恢复时复制交接说明，粘贴前检查自由文本，复制不转移归属。

从 WuMode-Cli 仓库根目录执行 `go build -o wumode.exe ./cmd/wumode`。在当前会话中运行 `.\wumode.exe doctor` 核对授权。普通命令按 `--session`、`WUMODE_SESSION_ID`、`CODEX_THREAD_ID`、`ANTIGRAVITY_CONVERSATION_ID`、`CODEBUDDY_SESSION_ID` 识别稳定会话，并用 Windows DPAPI 保存凭据。客户端只读取 `WuMode` 配置目录。`idea-draft`、`skill`、`doctor` 和 `desktop` 不要求会话。`--session` 只声明身份，不能绕过设备或项目授权。不能借用另一会话的配置，也不会在每次调用时生成随机身份。Codex 的规范 UUID 保持原样；Antigravity 与其他非 UUID 身份映射为带命名空间的确定性 UUID。DSH 继续使用 `wumode dsh` 与 `dsh:session-<uuid>` 专用授权路径，会话来自 `--session`、`WUMODE_SESSION_ID`（仅当值为 DSH 标识）、`WUMODE_DSH_SESSION` 或 `DSH_SESSION_ID`。`status` 保留 Hub 返回的 `session_id`，并报告识别到的 Agent、会话来源、`agent_session_id`、`native_id` 和授权状态。

用 `Get-Command wumode -All` 核对 PATH。Client 随附 wumode 和配套技能，包括 wumode-deck 与 ticket-rubric。使用 `wumode skill status` 核对安装状态。遇到 protected 时先核对本机修改，保留备份，不能自动覆盖。安装不会授予业务权限或改变项目要求。

## 从空设备连接私有 Hub

1. 在服务器核对安装器报告的 HTTPS 来源和证书摘要。在运行 Agent 的电脑上确认网络可达、证书匹配并且受信任。不要把服务器的本地目录当作电脑的工作目录。
2. 在浏览器打开该来源的 `/owner/` 并登录。只访问根路径 `/` 可能得到 404。换到手机时还需要能访问该私网并独立登录，电脑上的确认窗口不会跟过去。不要将包含配对信息的完整链接发给别人。
3. 只有首次接入且本人要求时，在真实 Codex 会话运行 `wumode connect <HTTPS来源> [分支]`。来源只包含协议、主机和可选端口，不加 `/owner/`。指定分支时从电脑上的目标目录运行。不指定时保持未绑定。终端和浏览器显示的 12 位配对指纹必须一致。它与网站证书的摘要用途不同。核对工作区、设备名称和页面列出的授权范围后由本人决定。取消、指纹不一致或授权过期时停止本次接入。
4. 按上文核对 `projects --access`、`status` 和实际项目权限。在同一前缀下用 `{}` 查询 `overview` 和 `history`。首次建项目后先看有没有已发布的项目指令（`instruction_revision`）。记录想法可以先存标题。准备正式可执行任务时，若缺少项目指令，应由有权的人确认内容并发布，再读回版本。空项目直接提交 `Plan.Prepared=true` 可能返回 HTTP 400。先查原对象和历史，确认失败原因，不要重复建票。
5. 已有执行换会话按下文接续。回读新执行编号，核对首次报告、要求变化和交付证据，最后从本机打开实际文件。Hub 保存的报告不能替代文件。客户端断网时先保留原始请求和幂等键，恢复后先对账。

工具、账号和资料边界需要单独说明。CLI 和技能不会提供模型订阅。使用已登录的 Codex 会消耗该账号的额度。只让模型读取获准发送的任务和材料，不把口令、连接凭据或整份工作目录交给模型。CLI 的 `skill list` 检查本机文件，`skill sync` 会写入当前用户的技能目录。只有获准安装时才执行同步。

## 咨询和首项工作

只做咨询或 README 核对时，保留原始目标。先区分能阅读和能执行的操作。指定票受阻时说明解除条件。只有同时匹配目标、已核实可开工且当前账号有执行权限的任务才可以推荐开工。没有符合条件的任务就明确告知，不能因为另一张票已准备就改推它。未选工具的故障只影响依赖它的操作。失联时查原执行和已有成果，不推定完成或重新认领。

仅本地阅读不需要安装 CLI。没有获准连接时，直接说明所依据的是本地资料，不能用离线摘要推断实时工单状态。示例和复跑方法见[首用复测](implementation-records/2026-12-29-setup-e2e.md)。

## 使用 Memory Space 产品宪章

在来源项目打开「项目宪章与同步」，选择共享范围 Memory Space、已发布的 Spec，填写理由后共享。新成员和已有成员都会看到最新发布版。选用原文档即可保留全部历史。发布前检查共享正文和变更说明是否适合所有成员阅读。

无票工作也先读 overview 的 Principles。按 space_id、source_project、document_id、revision 核对适用范围和来源。项目 Instructions 仍单独生效。执行中读取 context 的 space_principles，若 charter_changed_since_start 为真，比较本次工作与新条款，记录影响。评审指出冲突原文、依据和建议改法。无影响时继续，保留明确约定的人工验收。不要将宪章内容另行转发给外部评审服务。

## 同一设备上的多个 Codex 对话

首次访问会自动登记会话。切换对话不会转移现有任务的执行权。关闭某个对话不影响其他对话。撤销设备或这份授权后，后续请求都会重新核验并被拒绝。

已有旧授权可继续使用或由本人撤销。撤销前检查当前执行和工作区创建项目权限。统一授权不会自动继承旧权限。

## 任务与资料

业务命令通过标准输入接收一个 JSON 对象，项目和会话由配置提供。字段以 [Go 契约](../internal/remote/contract.go) 为准。

- `context` 读取 ticket_id 对应的最新要求。核对祖先、依赖、分支与工作区后再执行 claim 和 start，每一步回读。已有执行时核对归属再继续。
- 票据与会话是多对多关系。多个会话可先后参与同一张票，每个会话也可参与多张票。每张票的当前执行单独校验，历史执行和进度保留。
- 同一已授权 Codex 设备、同一项目、代理身份、配置和工作区绑定的另一会话，具备 `claim` 和 `execution:start` 时，可在同一会话逐张接续用户指定的进行中或受阻票，无需旧会话在线、阻塞或交接。先核对 `context` 和历史，再向 `start` 按状态提交 `kind: "continue_active"`（进行中）或 `kind: "continue_blocked"`（受阻）、取自 `continuable_execution_id` 的 `execution_id`、说明原因的 `summary`，以及正常开工所需的票号、最新版本、快照、新请求号和工作区报告。原会话自行恢复仍用 `resume`。
- 接续在同一事务内记录发起会话与旧执行、交接并开启新执行，版本增加两次。回读 `context`，只用新的执行编号写入。未返回可接续编号时不得猜测或切换设备。冲突时重新核对，发送结果不明时原样重试。代码票仍须校验工作区和合并证据。
- `report`、`block`、`resume`、`ack`、`handoff` 和 `retarget` 分别处理进度、阻塞、恢复、快照确认、交接和目标调整。写入使用当前版本、快照和独立 request_id，结果未知时原样重试。
- `complete` 提交结果和验收证据，代码成果还需提供已合并 PR 的编号、提交和结果。用 context 核对最终状态。
- 合并校验遇 GitHub 限流时，新版 Hub 返回 HTTP 429 和 `GITHUB_RATE_LIMITED`。提供方给出有效等待时间时，响应头 `Retry-After` 标明秒数。此时未写入完成记录。等额度恢复，核对 context、历史和交付状态，版本、归属及请求内容未变时用原 request_id 重试。旧版 Hub 可能只返回 503，需先查明原因，避免反复提交。
- 使用 `manage` 的 `delivery_gaps` 和 `delivery_status` 区分完成条件与发布进度。missing 为空时仍需核对 Goal、验收、PR 和当前执行。pending_delivery 为真时，在成果说明中写明目标、未上线原因及下一步。await_batch 等待集中发布，confirm_target 需核对用途与环境。没有模板或只合入 Git 都不代表本人同意免部署。技术上可合并不授权上线。例外决定见 [交付协议](../api/delivery.zh-CN.md)。
- `history` 查询项目或 object_id。获得 plan:write 的会话可用 `manage` 维护任务、草稿、资料或会话消息。不得自行扩大权限。

## 旧版参考

[桌面 CLI 与安装包说明](https://github.com/zxy920319/WuMode-Hub/blob/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f/docs/external-agent-login.zh-CN.md) 保留在归档标签中。安装包的本地协议与 Go CLI 不通用。进行中的旧票继续在原系统核对，不以归档标签替代业务数据备份。

## 移动已有票据与整棵子树

取消可编辑的待办或储备父票时，所有后代都必须已取消。通过网页编辑器或 `manage` 的 `task.State="cancelled"` 取消只更新目标票，保留子树和历史。若仍有其他状态的后代，服务返回 HTTP 409。请核对后代状态，不要为取消父票而移走子票。

同项目调整父任务时，在网页编辑器只改父任务并保存。也可用带有 `plan:write` 的 CLI 会话调用 `manage`，传入 `kind=task`、原票 `object_id`、当前 `row_version` 和新的 `request_id`。只在 `task` 中传 `{"Move":true,"Parent":"目标父票 UUID"}`，移回根层用 `Parent:null`。省略标题、标签、状态、排序、计划等字段。混合编辑继续按原权限校验。

未归档票据的六种状态均可移动。服务器只改子树根的父级，保留子票、状态、执行、依赖和历史，按新层级计算父卡进度。不能形成层级或依赖环，不能将已分配的执行叶子直接改为父卡。完成后用 `history` 回读 `parent_id`，送达未知时沿用原键及原请求。执行者读取 `context` 时，如返回 `context_changed:true`，需核对新祖先约束、依赖和分支，按实际影响复核后再用 `ack` 确认新快照。移动不会替代执行中的 `retarget`。

## 新增或移入子卡触发祖先重开

仅限已获 plan:write 的 Agent。收到带 Ancestors 和 Preview 的 409 时展示拟新增或移动的任务、父卡、Ancestors 中全部标题、ID、版本和原验收失效的影响。用户明确同意本次变更后，保持原会话、任务、object_id、request_id，补入 task.Reopen（ID 到版本的映射）、顶层 source（Preview 原值）和 summary（简短转述确认，不含隐私，最多 1024 字节）。变化后重新预览和确认。送达未知时先按子卡 object_id 查 history 的 reopen_confirmations，再按原键原文重试。记录来自 Agent 转述，不是独立本人身份验证，不授权其他敏感操作。

## 票据修订与追溯

在未归档项目中，Owner 与拥有 `plan:write` 的 Agent 可随时修订票据内容，包括已认领、进行中、阻塞、完成、取消及归档票据。通过 `manage` 的 task 更新时使用最新 row_version、独立 request_id 和当前标题、描述、优先级、标签。只改内容时省略 State、Move、Placement、Archived 和 Rank。无需修改计划时省略 Plan。提交计划时保留原有验收、类型和执行分支，省略 Dependencies 或 Specs 保留原链接，显式传 [] 才清空对应列表。

编辑不改变执行归属或状态，不代替交接、重开、目标变更或验收。执行会话须重新读取并确认变化后的要求。旧成果仍对应原版本。发生 409 先对账，再依据最新版本处理冲突。

用票据 ID 查询 history 的 ticket_edits，查看时间、操作者、会话、版本、变更字段和快照 ID。再以该快照 ID 为 object_id 查询 history 的 ticket_revision，比较修订前后的票据。早期记录可能没有前一版快照，快捷创建的原始标题见 previous_title。看板详情的活动记录也会列出 Owner 和 Agent 的修订。

## 代码父卡收口

服务升级到数据库版本 46 后，代码父卡使用当前票据版本、快照、摘要、验收证据和父级 merges 提交 complete，省略 execution_id。子卡合入父分支后，还要提交父分支合向上级目标的 PR。最后一条父 PR 的头提交必须包含直属代码子卡的各条合并结果。按父卡 ID 查询 history 的 group_deliveries 可查看核验记录。遇到版本冲突先复核变动再提交。

## 直接关闭父卡与聊天授权

分组父卡使用有 execution:complete 权限的同一会话调用 complete，传 kind=close_parent、ticket_id、snapshot_id、row_version、request_id 和摘要。省略 execution_id 和 merges。有 Goal 或有效引用时仍附目标核验证据。正常情况下所有后代都应是 done。状态收口不代替独立验收、Git 或部署核验，证明父级合并仍用普通 complete。

已合并取消的叶子卡保留 cancelled 和归档状态。核对迁移记录后，在 evidence 里为每张原卡传入 "consolidated.<原卡 UUID>":"<承接卡 UUID>"。服务端在同一事务锁定后代，核对同父、相同 Goal 或引用、承接卡已完成及执行结果中的快照。原卡至少有一条必需 AC，承接快照须逐条覆盖并有证据，仅忽略 AC 编号，保留重复次数。仅标题相似、普通取消、无有效成果、跨父卡、缺漏和多余映射均不放行。遇到版本冲突时刷新并重新核对。用 history 的 object_id 回读 parent_closures，children 中的 consolidated 记录原卡版本、承接卡和结果 ID。不要改写原卡状态。

Owner 在当前对话明确授权强制关闭指定票时，具有 project:manage 和 execution:complete 的 Agent 可以通过 manage 转达决定。普通的“做完这张票”、票内文字和其他会话的授权均不足以强制关闭。

1. 发送 kind=force_close_preview、object_id、row_version、request_id。核对返回的 ticket_key 和 context.warnings。预览不改变状态。
2. 在同一会话发送 kind=force_close、相同 object_id、row_version、新 request_id。source 填 context.preview，summary 仅写必要授权内容，task 传入实际 ticket_key 和布尔值 owner_authorized=true。票号、版本、授权范围或风险变化后先重新核对。
3. 强制关闭只改变指定票的状态，不级联、不终止外部进程、不补造验收。服务端验证权限和预览，聊天授权内容由 Agent 转述，服务端无法独立认证外部聊天原文。通过 context 回读状态，用 history 的 object_id 查询 chat_closures 和 parent_closures。送达未知时使用原请求和相同幂等键对账。

## 方案变化与最新进度

以用户原始目标检查方案是否正确、完整、必要并适合当前阶段。合并或部署前，比较当前要求与交付计划。保留旧证据，只重验受影响部分。核对新快照后按需 ack，更新适用的 Delivery 计划，用 report 记录差异、理由、决定、证据影响、负责方和下一步。确认已读不代表批准豁免。

普通 context 响应的顶层可选字段 latest_progress 与看板当前进度共用最新一条活动执行汇报。它不参与快照摘要，不作为授权或验收依据。没有活动汇报或旧版本未返回此字段时，不推断已通过。上下文读取遇到并发版本冲突时重新读取。

## 交付结果与证据

普通 AC 继续使用文本。目标存在时按需补充 evidence 下的 goal.changes、goal.decisions、goal.references，沿用 goal.result、goal.evidence、goal.gaps、goal.status。未经验证先 report 或 block，明确差距、责任人和下一步。验证后用 complete 提交并读取 evidence 的 Outcomes。它与任务详情共用历史记录，包含提交时间、总结、逐项依据和合并记录，不代表本次部署或本人接受。旧 Hub 只支持原来的四个 Goal 键，其他资料放进 summary。

特定 AC 有明确方法和版本限制时，在 manage 的 task.Plan.Checks 中用 Criteria 原文作键。例如：

```json
{"Checks":{"用户取回修改的图片":{"method":"runtime","environment":"production","version":"v2","product":"NAS"}}}
```

读取 context 中对应验收项的 check。complete.evidence 仍以 AC ID 为键，值为下列对象序列化后的 JSON 字符串。session_id 和 snapshot_id 取当前响应顶层的 UUID。

```json
{"method":"runtime","environment":"production","version":"v2","result":"passed","evidence":"用户权限取回图片并比对内容","session_id":"<session UUID>","snapshot_id":"<snapshot UUID>"}
```

automated 使用约定的测试环境及版本，不填 product。runtime 还须与 Delivery 产品的环境、版本、已交付状态和验证证据匹配。仅已记录的适用豁免可以填 waived，不能冒充 passed。mixed 涉及本人确认，Agent 不得自批，交由本人决定。Owner 手动结束保持原有语义。服务器可核对绑定和记录一致性，不能从自述证明用户确实操作过。提交证据时只写可分享的结果或受控引用。

## 授权 Agent 继续原票

当用户明确要求继续某张已完成的票，或接手手动移到「进行中」且显示「本人」的票时，普通 claim 仍可能返回 409。无需退回待办或另开票。使用具有 project:manage、claim 和 execution:start 的同一会话。

1. 读取 context，向 manage 发送 kind=continue_work_preview、object_id、row_version 和新 request_id。核对 context.ticket_key、previous_state 和 warnings。若 context.ancestors 有内容，一次列出所有受影响祖先的标题、ID 和版本，说明它们会回到进行中，原验收保留为历史，取得明确确认。无额外影响时沿用用户对本票的明确授权。
2. 在同一会话向 manage 发送 kind=continue_work、同一 object_id 和 row_version、新 request_id、source=context.preview、summary 授权摘要及 task={"ticket_key":"实际票号","owner_authorized":true}。这是 Agent 转述的授权，禁止自批。版本或风险变化后刷新预览并核对差异。存在活跃执行或未结束的归属时禁止抢占。
3. 成功后原票已在进行中且已认领。回读 context 核对 assigned_to_caller，再用最新快照和工作区报告执行 start 并核对新 execution。原完成证据保留。送达不明时按 object_id 查询 history 的 context.chat_continuations，必要时使用原请求和原键重试。

## 按授权项目诊断

使用支持 JSON 诊断的独立 Client。原有 doctor 和 projects --diagnostics 保留原格式。以下操作只查本机会话、可见授权和当前项目，不申请授权、同步待领取凭据、写入绑定、启动 Deck 或调用模型。

```text
wumode doctor --json
wumode --project <项目 UUID> doctor --json
wumode --device <设备 UUID> --project <项目 UUID> doctor --json
```

按原授权保留设备前缀。Cursor 同样保留原来的 `--session cursor:<本次会话>`。显式会话的 PowerShell 下一步用 WUMODE_SESSION_ID 代指本次完整会话值，请先确认与原前缀相同，或直接保留原前缀。不要共享原生会话 ID。当前路由看 projects[].current。未能唯一确定时按提示明确选择，避免改动默认配置。

schema_version 1 的 projects 只列实时通过身份、项目、读权限和有效期检查的路由，包含项目和设备 UUID、显式选择方式、项目权限和 Memory 读取能力。checks 包含 code、scope、operation、state、source、observed_at（UTC 秒）、revision（诊断格式版本）、reason 和 next_action。单次查询成功不证明派发、Git 保护或交付可用。无授权时只提供原因与 Hub 访问管理入口，不列出失效项目。

- unauthorized、credential_inactive 或 unconfigured 时核对同一设备的项目授权。拒绝后不得换身份或旧版重试。
- offline 或 timeout 时检查地址和网络。unsupported 时核对 CLI 与 Hub 的协议兼容性。
- 无 Hook 事件回执时 HOOK_WORKING 为 unknown，仍可使用手动命令。对照 Deck WI-119 的 desktop/CLIENT.md 样例（f75c755fde67b259720cfd6fdbcfe63c739face1），手动和自动发现分开判断。不将本机诊断直接作为设备租约回执。

Windows 可把 WUMODE_DOCTOR_CLI 指向独立 Client 检出，在隔离测试数据库运行 `go test -count=1 ./cmd/core -run '^TestDeviceTicketMatrix$/^doctor_CLI$'`。测试通过临时 HTTPS Hub、真实 CLI 进程与临时 DPAPI 配置核对并发选择、拒绝及撤权。

## 跨端联验

在 Windows 上使用当前 Client、Edge 和可丢弃的 PostgreSQL。先把 `WUMODE_TEST_POSTGRES` 指向隔离测试库，在 Hub 根目录运行 `npm ci --ignore-scripts`。以下 PowerShell 示例假设相邻的 WuMode-Cli 目录已检出与被测 Client 对应的提交。记录两个仓库的提交号及 `wumode --version`，不要把数据库连接信息写入报告。

```powershell
if (!$env:WUMODE_TEST_POSTGRES) { throw '需要隔离测试库' }
$previousClient = $env:WUMODE_TEST_BUSINESS_EXE
$previousPair = $env:PAIR_TEST_BINARY
$pair = Join-Path $env:TEMP ("pair-" + [guid]::NewGuid() + ".exe")
try {
    $env:WUMODE_TEST_BUSINESS_EXE = (Get-Command wumode -CommandType Application -ErrorAction Stop).Source
    $env:PAIR_TEST_BINARY = $pair
    go -C ../WuMode-Cli test -c -o $pair ./cmd/wumode
    if ($LASTEXITCODE) { throw 'Client 测试程序构建失败' }
    $result = go test -count=1 -v ./cmd/core -run '^(TestBusinessSessionCLI|TestDeckBrowserPairing)$'
    $result
    if ($LASTEXITCODE) { throw '联验失败' }
    foreach ($name in 'TestBusinessSessionCLI', 'TestDeckBrowserPairing') {
        if (!($result -cmatch "^--- PASS: $name ")) { throw "$name 缺少通过记录" }
    }
} finally {
    $env:WUMODE_TEST_BUSINESS_EXE = $previousClient
    $env:PAIR_TEST_BINARY = $previousPair
    Remove-Item -LiteralPath $pair -ErrorAction SilentlyContinue
}
```

第一项用已安装的 Client 检查两个会话读到同一目标和发布依据，重复提交只写一次，冲突被拒绝，撤权后旧回执不能再用。第二项用 Client 测试程序、浏览器和临时 Hub 验证配对、轮询与新会话发现。空匹配或跳过子测试均无法证明配对成功。两项均使用临时身份，未覆盖原生 Deck 接单、真实模型执行或设备重启。
