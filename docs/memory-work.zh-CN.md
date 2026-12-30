# 在 Hub 中使用和恢复记忆

对应 AICOLLABORATION-451。个人记忆独立于项目库，可以先启用。项目经验默认关闭。Idea 正文与附件仍在原服务。代码、规范和指令发布继续走原流程，日常经验只由 Hub 写入本地 Git。

## 本人操作

从首页「我的记忆」维护偏好、习惯、目标和笔记。内容留在 Hub 的 PostgreSQL。情境留空时通用，填写时按任务文本包含该短语匹配，忽略大小写。停用后保留历史。恢复会先载入旧版供比较，保存产生新修订。忘记需要再次确认，并要求下文的独立记录卷可用。

设置中的偏好读取和 Agent 积累分别控制。关闭积累仍可手动编辑。仅候选时需本人采纳。自动模式允许已授权的会话保存明确要求记住的新偏好，推断的习惯仍走候选。项目的自动模式仅允许新增有依据的经验，修订交本人采纳。本人可在项目知识库中为当前会话启用读取，查看经验、候选、活动和效果。撤销会话授权后需重新开启。

个人包可勾选导出为 `wumode-personal-v1` JSON。导入支持该 JSON、每行一个条目的 JSONL、Markdown、纯文本和包含这些文件的 ZIP。每包最多 100 条，文件及解压后总量各不超过 1 MiB。按小批次导出。检查预览，冲突需明确确认。已忘记的 ID 不得回导。手动整理只建议停用内容相同的副本，保留原件和历史。没有定时整理。项目另用 `wumode-lessons-v1`，选定后只生成本项目候选。源权限、原始证据计数和发布状态均不带入。

## 管理项目的记忆空间

在「项目设置 → 记忆空间」允许本次会话读取，查看当前归属。只选加入空间会保留已有归属，同时选择迁出和加入可迁移，只选迁出可退出。预览列出变更后归属与所涉共享文档数量，单独确认后生效。请先调整共享宪章的来源项目，再让该来源项目迁出。项目 UUID、私有记录和独立文档授权不变。首次登记会在同一提交中创建项目入口，撤销归属仍保留该入口。

获授权的业务设备还需当前项目的 Memory、`project:manage` 和 `plan:write` 权限。使用原项目连接，先核对 `memory status`，再依次向 `wumode memory work` 的标准输入传 JSON。CLI 使用当前绑定项目，不能指定其他项目。

1. `{"Action":"space_list"}` 返回当前版本 Commit、可写状态 Writable、空间目录 Spaces、当前归属 Before 和变更记录 History。每页 25 条，Offset 从 0 开始。目录不含其他项目的私有记录。
2. `{"Action":"space_preview","Commit":"上一步的提交号","Origin":"","Space":"wumode"}` 使用空间 ID。Origin 为要退出的空间，Space 为要加入的空间。核对 After、共享宪章和资料访问变化，确认获得这次变更的授权。
3. 保留相同的 Commit、Origin、Space，把 Action 改为 `space_apply`，带上返回的 Preview、新的 RequestID（UUID）和 `"Decision":"explicit"`。本人网页另需 Project 和 `"Confirm":true`。授权、可写状态与版本在提交时重新核对。预览失效或版本冲突时刷新并重新预览。

Hub 通过本地受管 Git 更新 `registry/projects.yaml`，校验整库并在索引切换后返回 `searchable`。收到 `saved_pending_index` 或结果未知时，用 `{"Action":"receipt","Receipt":"原 RequestID"}` 对账，必要时原样重发。网页可点「核对原请求」。提交号仍为最近一次变更时，可点「预览撤销」再确认。版本前移后按最新归属反向选择并预览，不回退整个仓库。

## 接口与重试

本人通过同源 HTTPS、本人会话和 CSRF 调用 `POST /owner/personal-memory`。使用新版 CLI 时，可将 `{"Command":{"Action":"list"}}` 从标准输入送到 `wumode memory owner https://your-hub`。选择项目还需在外层明确设置 `EnableProjectMemory` 为 true，内层设置 Project UUID。此命令只用于本人会话，凭据不得放到命令行。

Agent 在原设备和项目参数下先运行 `memory status`，再向 `memory work` 传命令 JSON。使用现有 manage 的 memory_read 或 memory_work，task 中传命令。读取需 read，写入需 plan:write，两者都检查当前会话及有效 Memory 授权。项目从会话确定。Scope 为 personal 时只允许查询设置、使用适用偏好、提候选和授权内明确新增。普通读取令牌不能借此写入。旧版 API 保持可用。

|Action|主要输入和结果|
|---|---|
|capabilities、settings|查询能力和设置。本人按当前 Revision 修改 Mode（off、candidate、auto）及 Preferences|
|preferences、list、lessons|用 Query 搜索。偏好只返回当前启用的适用项。list 用 Disabled 查看停用项。项目传 Shared 才展开许可的共享资料|
|save、propose|ID 用 UUID，新增 Revision 为 0。提供 Title、Body、Category、Context。经验用 lesson 并附 Evidence。Agent 明确新增偏好另传 Decision=explicit|
|pending、decide|本人用 Proposal、ID、Revision 和 Decision（accept、hold、reject）处理。暂缓保留候选。共享提炼需本人另建 ID，复核正文后明确 Confirm，Scope 用 global 或 space，后者需 Space 成员身份|
|history、diff、export|个人历史按 ID 查询，比较和导出传 Entries 中的 ID、Revision。项目按 ID 读取版本和提交。用最新 Revision 和所选旧内容执行 save 恢复|
|feedback、events|引用 cite、采用 adopt、独立补证 support 和效果 feedback 分开记录。传 Decision、ID、Revision、Commit、Event。补证和效果需 Evidence。效果传 Outcome（effective、partial、ineffective、not_applicable、regression、unknown）|
|reviews、review|reviews 按启用以来的执行结果查漏检。review 用 Event（有票用执行 UUID） 标记一次任务或无票工作。Outcome 可为 empty、skipped、failed、pending、saved、not_triggered。无记录不推断成功。记忆调用失败不改变任务结果|
|preview、import、organize、apply|预览传 Filename、base64 Data，个人也可传 Entries。手动整理用 organize。确认时原样重发输入并附 Preview、从零开始的 Selected 序号，冲突替换需 Confirm。取消无需请求|
|forget|本人传 ID、Revision 和 Confirm。删除全部版本、关联候选与正文回执|
|activity、receipt|活动按时间倒序。用 Receipt 指定原 RequestID 查单次结果|

写操作均传唯一 RequestID。超时后原样重放，不能换号。分页 Offset 从 0 开始，每次加 25。409 表示冲突或忙，先核对回执与当前版本。项目写入先准备不可变对象，在同一数据库事务记录提交意图与回执，再按父提交更新唯一分支。saved_pending_index 表示已持久化但未确认可检索。相同请求、核对回执或管理员 memory-sync 可恢复。仅在当前分支、绑定和索引一致时依赖检索。旧版 memory charter 须提供独立核实的当前提交。本地切换后新版可用 memory local-charter。版本不符时停止依赖，不能沿用搜索结果里的旧提交。

## 安装和演练

1. 使用迁移 89 及以上。保留数据库独立备份。在 PI_ROOT 下创建仅服务账户可写的 memory-state 目录，文件 `.wumode-memory` 内容为工作区 UUID。叠加 deploy/pi/compose.personal.yaml，对应 WUMODE_MEMORY_STATE。该卷独立于数据库恢复点。每次忘记先持久化无正文的 forget-UUID 标记，恢复后在读取前重放。已绑定而缺卷时拒绝读取。恢复旧库时必须挂载最新标记集合，不能用早期快照覆盖它。删除不擦除离线备份或已经导出的文件。
2. 共享切换前停用旧源同步作业，确认原生效提交、工作区、注册表、权限和当前索引。以同一提交在隔离目录创建完整 bare 仓库，去掉所有 remote，执行 `git fsck --full`。切换期间禁止外部写入。保持服务账户独占 PI_ROOT/memory.git，禁用自动垃圾回收、指令分发和自动推送。仅本地 Git 版本使用 deploy/pi/Dockerfile.memory 构建，叠加 compose.memory-local.yaml 替换远端 Memory 配置。容器根目录保持只读。
3. WUMODE_MEMORY_GIT_DIR 为绝对路径。迁移已有库时保留原 WUMODE_MEMORY_REPOSITORY_ID 和 WUMODE_MEMORY_BRANCH 以维持映射。仅全新独立库可省略数字 ID。先用 `/core memory-budget` 检查，再运行 `/core memory-local-enable`。迁移基线与原索引不符会拒绝。用 `/core memory-status` 核对 Local.Head 与 Index.Active，验证旧读取、宪章及一次测试修订。
4. 用 `/core memory-local-freeze` 停写并对账。保全完整 Git 对象、回执、权限、数据库和遗忘记录卷。将独立副本恢复到隔离路径，核对历史版本、成员和撤销记录，运行 `/core memory-rebuild`。禁止用备份中的旧授权覆盖新授权。未对账的提交不得清理。
5. `/core memory-local-rollback` 在无新增时解除绑定，可恢复已核实的旧来源。有新增时维持当前完整链只读，禁止把落后来源覆盖上来。核对恢复副本全部新增提交后，再从该副本单独启用写入。不得直接降级丢弃有数据的表。

验证入口见 cmd/core/memory_work_test.go、cmd/core/consent_test.go 和 cmd/core/pwa.browser.mjs。仅在一次性 PostgreSQL 上设置 WUMODE_TEST_POSTGRES。完整恢复演练另指定同一个临时容器 WUMODE_TEST_DRILL_CONTAINER。浏览器测试设置 WUMODE_TEST_OWNER_BROWSER 与 WUMODE_TEST_CALENDAR_BROWSER 为 1。

## 直接维护本地 main

已切换到本地 Git 的工作区以服务端受管分支为准。先查 `/core memory-status`。确认 Local.Writable 为真、Local.Pending 为空且 Local.GitHead、Local.Head 和 Index.Active 相同。不要以远端分支或工作站副本为基线。单向备份独立运行，无需在受管仓库配置 remote。

有维护权限的操作者可以从本地最新提交修改静态资料或登记表。加入 Space 时核对 Hub 的项目 UUID、`registry/projects.yaml` 中的 spaces 和对应的 `data/projects/<slug>/project.md`。保留现有项目身份。使用比较并交换更新分支，父提交已变时从新版本重新核对差异。不要改写历史。受管经验目录 `data/**/lessons/` 的更新仍需走 Hub 写入和回执流程。

Core 启动时和运行中每 30 秒检查一次已有绑定。需要立即更新时可执行 `/core memory-sync`。仅可写状态下的正常快进能通过，新版本仍需完整通过资料和项目校验。存在待发布经验时优先按原回执恢复，不能用独立提交覆盖它。冻结、分叉、回退或校验错误时不会确认新的提交。检查状态和提交差异，修复无效内容时在当前分支追加更正提交。不要手改数据库。待三处提交号一致后，用目标项目回读共享内容并检查私有边界。

## 多个会话编辑同一条项目经验

保存时带上读到的 Revision、Evidence 和可选的 Note（修改理由）。Hub 按库串行提交。项目经验的 history、changes、diff 会在 Trace 返回本页对应的 Revision、Commit、RequestID、Note 和 Evidence。按 Commit 与 Items 对照。该记录仅供有权项目查询，不写入共享正文或导出包。

遇到 409 时先保留草稿，按 ID 重读。如果版本变了，网页会同时展示草稿和新版。手动合并后明确选择以新版继续编辑，再保存。CLI 同样先核对 history，再以最新 Revision 和新 RequestID 提交合并结果。仅忙碌或回执未知时先对账，原样重试沿用原请求号。未获授权和待确认的提交不会覆盖已生效版本。

## 把项目经验带到另一台机器

只分享一条经验时，导出 `wumode-lessons-v1`。它提供当前内容，导入后需在目标项目确认候选。要保留历次修订、提交与来源，使用[基础离线包的加密备份与恢复](../deploy/offline/README.md)。整机归档包含其他项目和工作区资料，应由有权管理整个实例的人保管。不要把它作为单项目分享文件。

源机停写并备份后，在新机器空目录恢复。核对新证书并重新登录，按项目核对访问范围，搜索原文并打开历史比对来源和提交。保留旧机与备份直到回读无误。可用[项目经验换机演练](../deploy/offline/REHEARSAL.zh-CN.md#项目经验换机)验证测试包。

## 本地索引的启动恢复

已绑定本地 Git 时，Hub 启动会按当前分支对账已提交但未发布的写入。无需重发原始编辑。重复启动不产生新提交，也不会启用未绑定或已冻结的来源。启动对账超时或失败时保留其他 Hub 功能，检查 `/core memory-status`。

Local.GitHead 是磁盘上的实际提交，Local.Head 是 Hub 已确认的提交，Index.Active 是已发布的索引版本。Local.Pending 和 PendingSeconds 表示尚待对账的提交与等待秒数。查看 Index.Reason 判断失败阶段。若外部修改导致分叉，先查明原因，不能以外部 HEAD 覆盖已确认版本。补索引用 `/core memory-sync`，清空派生索引后用 `/core memory-rebuild`。这些操作只处理 Git 知识，Idea 按 Hub 当前版本与授权单独查询。

## 归档、删除和历史

网页在经验列表中选择归档或删除。两者都会移出当前搜索。归档把该文件保留在 Git 的 archive/data 下，删除从新树移除文件。历史提交仍可追溯，不能用于彻底擦除秘密。原项目可将经验 ID 粘贴到搜索框，点「按 ID 查历史」。跨项目不开放已移除条目的历史。

CLI 用 memory work 提交 Action 为 archive 或 delete、Decision 为 explicit、ID、当前 Revision 和新的 RequestID。项目客户端只能维护已授权的项目经验。Space 和全局操作由本人确认。旧版本返回 409，先用 lessons 重读。saved_pending_index 表示仍待索引，searchable 表示变更已生效。history 按 ID 返回移除记录、以前的正文和提交。归档及删除都不允许用旧更新请求直接复活。

## 个人笔记的关联、分组和摘录

在「我的记忆」选择「全部记录」可搜索原文。分组支持重名，按 ID 区分。选择分组后可以改名、调整顺序、移除，或选择列表、卡片、日期视图。每组分别记住视图。记录可以加入多个组，保留原类别和历史。日期默认按工作区时区换算保存日，未设置时用浏览器时区。另填发生日仅影响日期阅读顺序，不改保存时间，也不创建日历事件。

在笔记下选择项目或想法，或从原项目、想法的「相关笔记」选择笔记。每处都打开同一份原文。解除只移除所选关系。新建项目时手填信息，创建成功后仍需另点「关联这条笔记」。响应丢失先核对原项目 ID。项目已存在时只补关联。

在想法原话或已保存的复盘正文中选中文字，点「摘成新笔记」后可改写、取消或保存。保存会新建私人笔记，记录来源 ID 和当时的版本。想法链接打开现有原件，复盘链接打开对应版本。来源失效时保留笔记。该入口不发布复盘，不生成任务或项目指令。旧版仍可手动复制到编辑器。

### 接口与恢复

本人会话通过 `/owner/sessions` 的 `notebook` 字段判断能力。未声明时沿用原读写入口。设备通过能力清单核对具体动作，使用现有 `manage` 的 `memory_read` 或 `memory_work`，任务中传 `Scope=personal`。需要有效的业务授权和对应项目会话，写入还要求计划写权限、`Decision=explicit` 和唯一 `RequestID`。结果未知时保持请求不变查回执或重放。授权在重放前复核。

- `references` 在 `Notebook` 中传 `Kind`（`project` 或 `idea`）。按笔记查询传外层 `ID`，反向查询传 `Notebook.Target`。`link_record` 和 `unlink_record` 同时传这两个 ID。
- `notebook_list` 支持 `Query`、`Disabled`、`Offset`，在 `Notebook` 中可传 `Group`、`Zone` 和未分组时的 `View`。读取返回 `Groups` 和 `Items`。`make_group` 传新的 `Group` UUID 和 `Name`。`rename_group`、`move_group`（`Direction` 为 1 或 -1）、`remove_group`、`join_group`、`leave_group`、`set_view` 传组 ID 和组的 `Revision`。成员操作另传外层记录 ID。`View` 可选 `list`、`cards`、`date`。
- `set_day` 传记录 ID 及 `Notebook.Day` 和 `Previous`，日期为 YYYY-MM-DD，空值表示未设置。`excerpt` 按新笔记的保存格式提交，`Notebook` 内传 `Kind`（`idea` 或 `review`）、`Target`、`Revision`。复盘还需 `Notebook.Project`。

个人 JSON 导入导出只覆盖记录，不包含关联、分组、视图、发生日和摘录出处。保留组织关系需备份完整工作区数据库和独立遗忘记录卷。恢复后按原 ID 比对修订及关联。升级只增加结构，无需重分类。先把 Core 的 `WUMODE_NOTEBOOK_MODE` 设为 `read` 停止新功能写入，再设为 `off` 隐藏入口。重新启动对应版本并刷新页面后生效。恢复为 `write` 可重新读取原关系。不要删除含数据的新表。浏览器侧 `wumode.ia.references`、`wumode.ia.groups`、`wumode.ia.excerpts` 可分别设为 `off` 并刷新，仅影响本机界面。

恢复回归使用本机一次性 PostgreSQL，设置 `WUMODE_TEST_POSTGRES` 和 `WUMODE_TEST_NOTEBOOK_DUMP=1`，将匹配的 PostgreSQL 工具加入 PATH，运行 `go test -count=1 -run '^(TestNotebook.*|TestBusinessAccess)$' ./cmd/core`。测试仅对回环临时实例创建独立恢复库。构建网页后设置 `WUMODE_IA3_TEST=1` 并运行 `node apps/web/test/home.browser.mjs` 可验证浏览器流程。
