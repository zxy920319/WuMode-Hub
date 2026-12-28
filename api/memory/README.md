# Memory 兼容性基线（MI-01）

无需项目的本人记忆入口见 [个人记忆接口](personal.md)。下文描述项目知识库的读取契约。

上游 [Witchup Memory](https://github.com/zxy920319/WuMode-Memory) 的 standard/ 与 contracts/openapi.yaml 定义标准和接口。upstream.json 仅记录审核过的版本和摘要。P13 以 [Hub 设备授权协议](../device-consent.md) 为准。Memory 读取走统一 Skill 与现有 Windows CLI：日常 PATH 在 Desktop 采用新版本前仍可能是 witchup.exe，源码构建使用 WuMode-Cli 的 wumode.exe，不另设客户端。

使用 Python 3.10+、PyYAML 6 和 Git。下列检查不访问网络，不导入上游代码，不依赖生产服务。第一条仅检查 Hub 本地基线和测试样例，第二条需要有权读取的上游本地仓库，默认检查其 HEAD。

```sh
python -B api/memory/test_baseline.py
python -B api/memory/audit.py ../WuMode-Memory --ref main
```

审查新版本时先在上游更新本地引用，再传入候选提交。脚本固定解析一次提交，按 Git 原始字节核对契约摘要、五个操作、目录树、提交身份及 28 份现行标准文档（排除导航、旧路径副本和行级日志）的 ID 和归属。任一变化须核对差异及兼容性后在同一 PR 更新锁和相关断言。固定清单只用于兼容性审查，运行时同步不应限制知识库增长。

MEM-05 在 data/projects/wumode-memory/project.md 提供与标准原表一致的摘录，仅在 Memory 项目授权内检索。standard/ 仍不参与索引。samples.py 为后续解析器提供独立的有效输入和异常覆盖层。每次只合并一个异常层，预期拒绝发布。自由笔记和模拟指令均无发布效力。当前测试只验证样例覆盖面，不代替解析、权限及线上检索验收。

## 固定提交读取（MI-02）

Owner 模式下，WUMODE_MEMORY_REPOSITORY_ID（GitHub 数字仓库 ID）和 WUMODE_MEMORY_BRANCH（短分支名，如 main）同时留空时禁用。启用时须同时设置，且仓库须已在 WUMODE_GITHUB_APP_FILE 的 Repositories 中获准。配置错误会阻止启动，恢复时同时移除两个变量。不会自动增加仓库权限或启动同步。

同步器先用 MemoryTip 记录目标提交，再用 OpenMemoryTree 按该 SHA 枚举两份登记表和 data/ Markdown。按 BlobID 比较增量，Read 按上限读取并校验 Git 对象。树截断、权限不足、限流、对象缺失或校验失败时终止本次候选构建。重试同一提交时不重新解析分支。此适配器使用 HTTPS，无需本地 Git。

## PostgreSQL 派生索引（MI-06）

迁移 00045 新增 Memory 表。MemoryActiveSnapshot 仅返回已构建完成且匹配当前目标提交和配置的快照。使用前仍须核验权限及服务状态。共享资料以工作区、快照和文档 ID 唯一定位。清理时先解除活动指针，再删除快照及其级联索引。Down 会删除所有 Memory 表，包括知识源配置、同步历史和索引。回退前应保留配置和所需历史，重新启用时按 Git 提交重建索引。该迁移不修改项目、任务和授权表。

## 由 Hub 服务管理员同步（MI-09）

在已应用 00045 的服务环境使用 Core 子命令。仅持有 Memory 读取授权的会话无法调用本地管理入口。命令依赖受保护的服务端数据库和 GitHub App 配置，按需运行，默认不轮询。

- 在受保护的管理终端运行 `core memory-budget <候选提交完整 SHA>`，省略 SHA 时检查已配置分支的当前提交。只读 Git 树元数据，不登记目标、不下载文档正文、不发布快照。该命令使用本机 GitHub App 对已选仓库的读取权限，结果含私有文件名，不应转发到项目聊天或公开日志。
- `ByArea` 按注册表、项目、空间等路径汇总，`Files` 列出文件字节数。两个注册表优先，随后按路径排序。每个符合条件的 Markdown 路径单独计费，包括缓存命中和读取后跳过的文件，不含 index.md。累计值超过 33,554,432 字节时该文件及后续文件标为 OverLimit，命令返回非零。排序位置不代表文件应被删除。
- 总量限制作用于同一来源下的全部项目。实际同步登记目标后预检，超限记录 `input_budget`，拒绝发布，目标不一致期间旧快照不可读。按项目授权精简来源后重新同步，核对目标、活动提交与实际查询。预检不代替格式和权限校验，不自动删除或归档文件。
- core memory-status 返回目标、最后发布提交、运行阶段和错误分类，不含私有正文。目标与已发布提交不同期间不得提供旧数据。
- core memory-sync 先登记目标，再按 Git Blob ID 复用已校验原文（最多 32 MiB 原始输入）。保留全库归属核对并事务生成完整派生快照。登记表、解析配置变化或缺少基线时全量读取。
- core memory-rebuild 绕过原文缓存。同步失败时根据阶段检查上游和授权后重试。每个源同时只允许一次同步，下一次同步会标记已中断的运行。成功后仅保留当前和一个恢复快照。prune 失败表示快照已发布但清理待重试。

仅在获取到分支 SHA 后才有新的同步目标。分支查询失败时命令报错，状态查询仍显示上一次已知目标。首次部署需运行同步后才能读取。

## 读取范围

分段地址沿用原有 v1 规则。仅在单篇文档出现重复分段 ID、原本无法发布时，统一顶层标题的空父路径并重新编号同名标题。已有可发布文档的分段 ID 不变。

关键词检索在同一快照内先限定本次可见文档，再将精确命中排在词法匹配之前，每篇最多保留两段，最后按请求数量截取（最多 50 段）。上下文中的 truncated 只表示预算裁剪，预算单位为 Unicode 码点。

跨空间单篇引用按当前设备和当前快照中的候选项目批量复核实时授权。未开启共享或没有 includes 时跳过该查询，不跨请求缓存授权。

2026-12-15 隔离测量使用 Windows 客户端进程与 Docker PostgreSQL 17，启用 `WUMODE_TEST_MEMORY_SCALE=1` 运行 `go test -v -count=1 -run TestOwnerSessions ./cmd/core`。每档 20 次 View，按耗时升序取第 19 次为 P95。保留一个已授权成员，其余新增成员均未授权。

| 项目数 | 原循环按代码推算的额外查询 | 实测额外查询 | 两轮 View P95 |
| --- | --- | --- | --- |
| 6 | 5 | 1 | 21.01 / 20.51 ms |
| 60 | 59 | 1 | 5.00 / 4.51 ms |
| 600 | 599 | 1 | 11.50 / 11.00 ms |

各档可见 ID 均为本项目文档、成员空间文档和指定的跨空间文档。关闭共享时额外查询为零。样本含连接及缓存波动，未测旧实现延迟，不能据此推算生产加速倍数。

按项目签发的 P13 Memory 凭据在每个请求重新校验。允许本项目、获准的 Global 和成员 Space，仓库需与 Hub 有效绑定匹配。当前没有可核验的组件登记来源，组件资料默认拒绝。单篇跨空间引用还需同一设备对该空间一个实际成员项目有有效 Memory 授权。只返回被引用文档，不列出其他成员或兄弟项目正文。单篇引用不授予指令权限。

## 222 · 项目只读浏览与关系图

迁移 00066 记录 Owner 的会话和项目只读授权。回退时先回退应用，再执行 Down 清除此表。不会修改 Memory 文档。Owner 登录后通过项目导航 Memory 启用或撤销本会话的读取权限。独立的 POST /app/board/memory 沿用 Owner 认证和 CSRF 校验。请求含 Project、Action。enable 和 disable 幂等切换当前会话的授权，library 返回可见目录和关系，search 另传 Query，document 另传 Document 与 Snapshot。拒绝后清空结果，409 重新载入目录。跨项目浏览需要分别启用。每次读取都检查会话、项目、共享范围与活动快照，浏览器不会获得设备令牌。额外引入的其他 Space 文档在无法核验成员授权时隐藏。

设备执行 witchup memory status 后，用相同项目和设备前缀向 memory graph 输入 {} 或 {"include_shared":false}。该操作调用 POST /api/memory/v1/graph，按设备 memory:read 返回 snapshot、commit 与 library.Nodes、library.Edges。设备接口仅返回 Memory 文档及明确的 Markdown 关系。任务和已发布 Spec 只在 Owner 视图汇合，不通过 Memory 令牌读取 Hub 私有数据。

每条关系包含 From、To、Kind、Evidence，反向查找按 To 过滤。来源可通过 source.ticket_id 或 source.task_id 指向项目内票号或 UUID，通过 source.spec_id 指向已发布规格。经验分类识别 category 为 lesson 或 lessons 目录。实际引用以已完成执行的验收 evidence 中显式记录的 [memory:文档ID@四十位提交SHA] 为准，且文档当前必须可见。检索推荐不产生引用。版本链接指向固定 Git 提交，无法核验分支时不展示当前宪章正文。图谱首屏至多 100 个节点，每次可增加 100 个。布局在浏览器运行，首屏上限仅限制绘制，目录查询仍按授权快照读取。

## 1.2 客户端兼容性

沿用 /api/memory/v1 和项目专用只读产品凭据。普通请求保持 1.1 的来源结构。search、context、documents 和 chunks 可加 `X-Memory-Origin: detailed`，仅对已经授权的结果返回已有的 repository_id 或 component_id。未识别组件仍拒绝。旧服务可能忽略该头，缺失标识时不要猜测。上下文按最终序列化结果计预算。

文档 ID 按 UTF-8 路径段编码一次，斜杠用 %2F，字面 %2F 用 %252F。代理须保留原始编码。搜索类型精确匹配，未知类型无匹配，空列表或重复类型返回 400。search 和 context 共用 1 MiB 请求体上限，按整个 JSON 字节计费，不截断。认证失败 401，不可见 404，仍有权但指定快照过期 409，无法取得一致视图 503。授权时的会话不代表当前调用者。

复核使用 upstream.json 的固定提交。旧版 1.1 基线可在 Hub de7b4dc 查阅。运行 TestOwnerSessions 的 unified device consent 子测试 需要独立 PostgreSQL，覆盖撤权、快照和编码读取。部署后另经真实代理复查。

## 统一授权与显式维护（#463）

[工作区业务授权](../business-access.md)只对本人开启的设备和 Agent 生效。使用同一设备和目标项目的 `memory status` 核对 `business_access`。`memory work` 继续校验当前 Hub 会话、项目、产品凭据和实际资源。`memory:read` 本身不能写入。旧版授权继续遵守原有范围。不会使用其他项目的凭据、浏览器登录或缓存代替本次检查。

`memory work` 的输入沿用 #451。一次发送一个 JSON 对象，项目由命令行前缀确定，正文不传 `Project`。每次写入提供独立 `RequestID`，结果不明时先查 `receipt`，按原请求核对。`capabilities` 的 `BusinessAccess` 说明此次会话是否已统一授权。`pending`、`activity` 可查看当前范围的候选和维护记录。`settings`、`decide`、永久删除与个人批量覆盖保留本人操作。

- 用户要求主动维护时，`save` 或 `propose` 传 `Decision: "explicit"`，沿用 ID、Revision、来源和证据校验。自动采集仍遵守设置的关闭、候选或自动保存规则。
- 项目经验使用 `Category: "lesson"`，读回用 `lessons`、`history`，项目资料导入只生成候选。个人内容传 `Scope: "personal"`，沿用[个人条目字段](personal.md)，可用 `list` 和 `history` 核对。`preferences` 仍受内容偏好控制。
- 共享经验通过 `propose` 提交 `Scope: "global"` 或 `Scope: "space"` 及对应 `Space`。本人核对候选编号、内容、版本和分享范围后确认，服务复核空间成员资格。Agent 不能通过 `Confirm` 自行发布。共享正文不携带项目的私有依据。
- HTTP 503 携带 `WuMode-Memory-State: index_lag` 表示索引落后，稍后重新查询。其他 503 检查服务或来源，409 核对请求版本或重新取得快照。401、403 是访问拒绝，旧凭据不再回读。不要将索引变化当作设备信任变化。

浏览器 `/app/board/memory` 仍单独核对本次登录和所选项目。403 携带 `WuMode-Memory-State: browser_disabled` 时可开启本次浏览器读取。其他拒绝不显示授权按钮。关闭浏览器读取不改变 Agent 工作区授权。切换页面、离线或权限变化时清理旧视图，恢复连接后重新读取。

## 共享定稿的复盘摘录（#497）

在复盘原件上保存修订后，本人可展开「共享定稿摘录」，填写项目内标题、结论、适用条件和证据引用，确认后仅在当前项目共享。保存复盘本身不会共享摘录。请先去掉私密内容，Hub 不自动复制 Idea、讨论、报告正文、执行记录或附件，也无法判定手动填写的内容是否适合共享。结论不改变建议审批、行动票或效果记录。

- 浏览器使用 `POST /owner/personal-memory`，要求本人会话、CSRF 和本次浏览器对项目的读取授权。传 `Action=publish_review`、`Project`、`ID`（复盘 UUID）、`Revision`（最新原件版本）、`RequestID`、`Confirm=true` 和 `Title/Body/Context/Evidence`。撤回使用 `withdraw_review` 和新请求号，省略四项内容。Agent 不能执行这两项操作。
- 同一项目与复盘沿用同一经验 ID。回执含 `Commit`、经验 `ID/Revision` 及原件 `ReviewID/SourceRevision`。中断后按原请求号查回执或原样重试。返回 `saved_pending_index` 时先等待索引恢复，再核对同一提交。同一原件版本重复提交相同摘录只返回原提交。替换摘录或撤回后重新共享，请先修订原件。
- 在项目 Memory 的「经验」按票号或主题搜索，点「打开复盘原件」查看对应版本。CLI 核对 `memory status` 后向同一项目前缀的 `memory work` 传 `{"Action":"lessons","Query":"DEMO-001"}`，用 `{"Action":"history","ID":"<经验 UUID>"}` 查看修订。也可用 `memory search` 和 `memory document` 读取当前快照。原件另按 Hub 权限访问。
- 原件修订后旧摘录退出默认搜索，新版共享后可查此前版本。撤回会删除当前 Git 文件，隐藏撤回及以前的版本，并使旧索引直链失效。Git 历史和读者已有的离线副本仍会保留。回滚到不支持复盘过滤的版本前，先撤回共享并核对索引，避免旧版将其视为普通经验。

在独立测试数据库设置 `WUMODE_TEST_POSTGRES` 后运行 `go test -count=1 -v ./cmd/core -run '^TestMemoryWork$'`。Windows 可附加 `WUMODE_TEST_CLI_ROOT` 指向 WuMode-Cli 源码目录，并在 `npm run build -w @wumode/web` 后设置 `WUMODE_TEST_REVIEW_BROWSER=1`，使用 Edge 和两个独立 CLI 会话联验。测试使用临时托管 Git 和 HTTPS 服务。
