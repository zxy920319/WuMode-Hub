# 项目阶段

项目交付模板和 delivery_status 返回 ProjectStage。新项目为 developing，不要求先写环境、版本或逐票部署计划。代码票仍核验 PR 并保存合并证明。准备首次发布时再配置模板。一次确实包含成果的 verify 通过并完成目标步骤后为 in_use。既有合格运行事实也纳入判断。导入来源缺失时 ReviewStage 提示核对。

阶段从归档列、已保存的运行事实和交付事件按序推导，升级只需读取现有数据，无需批量写历史。归档时为 archived，保留记录并停止常规提醒。恢复后按同一组事实重算。撤回版本、重写计划或删除目标不会把已投入使用的项目降级。没有 Agent 可写阶段字段。

## 开发完成与集中发布

普通票通过 Goal、验收及 Git 门禁后可完成，运行验收、人工验收及本人指定的 require_delivery 仍单独核对。delivery_gaps 通过 pending_delivery、plan.ReleaseStatus 和 next 区分等待发布（await_batch）与待本人确认目标（confirm_target）。合并证明与发布证明分开，开发中无目标无需申请豁免。Agent 不得删除或改写投入使用项目已经登记的运行目标。空 Targets、仅 Git、说明文字不产生豁免。

本人在票据交付详情核对合并版本后，可对尚无运行目标的单票提交 no_release，携带 Tickets、Version（MergeVersion）和 Reason。已有目标复用 waive、defer。记录的执行者、事件时间和作用范围可追查，换版本或重新规划后重评。普通会话只能建议，不接受自行声明本人授权。例外不等于已上线。旧服务不能重放 no_release，回退前保留相应读取能力。

# 交付物、发布与完成门禁

迁移 49 新增项目交付事件。先备份并验证恢复，停止写入后升级数据库与 Hub。已有事件时禁止降级删除历史。开发中项目可在未配置发布目标时直接核对代码合并。已配置的明确交付要求继续有效。发布新版 CLI 和会话技能后再恢复执行。

## 待处理列表

首页按项目读取未决定的发布请求、当前阻塞原因、未完成依赖和等待恢复的助手设备。发布审批优先。助手提问仍可回复，只有已确认在线并等待自动接续、或仅等待依赖的事项从需要处理的计数排除。数据不足时打开原任务或设备状态核对。列表只读，不触发重试或授予发布权限。

## Agent 与 CLI

继续使用当前项目和会话。把单个 JSON 传给 `witchup manage`。通过 `{"kind":"delivery_status"}` 读取当前项目的 Revision、Templates、Baseline、Plans、Releases 和 History，需要 read 权限。老服务返回 400 时先核对版本。任何交付写入均需要 execution:report，使用读取到的 Revision 作为 row_version。成功后回读，409 刷新对账，送达未知时使用原请求和原 request_id。

示例中的 UUID、版本和目标都应替换为实际值。

```json
{
  "kind": "delivery",
  "row_version": 0,
  "request_id": "30f455e3-5fc8-4041-894c-19a312dc8ad4",
  "task": {
    "Action": "plan",
    "Tickets": ["64f905f3-0fb1-41c5-8535-e24669f4a83f"],
    "Version": "v2",
    "Targets": {
      "Hub": {"Kind":"service","Environment":"production"},
      "Skill": {"Kind":"install","Environment":"workstation"}
    }
  }
}
```

- plan 由在执行的归属会话提交。无执行的分组票可以声明自身目标。Targets 是完整清单，空对象加 Reason 只说明影响待核对，不能自行免部署。产品值使用空对象沿用项目模板，或指定单票目标。Versions 按产品覆盖 Version。记录本票 Commits 和 PRs，删除目标须说明理由。变更产品、版本、环境、阶段或提交后核对旧证据是否仍匹配。
- 模板支持 none、git、service、desktop、install、package、site、custom。desktop 为本地构建并验证 EXE，正式发布用 custom 的 Steps 数组依次指定 build、verify、publish 和指定位置。install 验证目标环境实际调用，不持续跟踪设备。每个涉及的仓库都要列出。下文的单票公开 PR 可直接核验，其他跨仓交付由用户在模板配置 Repository 数字 ID、FullName 和 Branch。
- progress 记录 Stage（developing、pr、merge、parent、main、blocked、unknown）、Branch、Reason、Next、Handler。子票合入父分支且测试通过，记录 parent 及证据，父分支即可继续集成。完成前先核对实际进入 main 的合并链。
- request 为一个 Product 建立一个不可复用的 Release 标识，提交 Version、Previous、Tickets、Scope 和可用的 Commits、PreviousCommits、PRs、Artifacts。各票须匹配同一目标版本和环境。展示改动范围、实际版本、目标、涉及票和误带风险。用户在详情一次授权或暂缓，已有匹配授权继续使用同一 Release。没有批准不得执行发布。扩围另行申请。
- result 由获授权的会话接续，提供 Release、Stage、Evidence。通过某一步使用 passed 和 Scope 指明该步，如 deploy 后 verify。running、failed、unknown 需 Reason 与 Next。缺失或冲突上报 unknown。验证结果包括实际运行版本和探测结果，不能以 CI 代替。每次传入经核对的 Included 票 ID 列表，或完整 Commits 和 Reverted 清单。后者按各票声明的提交集合匹配，挑选、替代及部分发布用 Included 校正并留证据。不确定不计成功。失败可在原授权范围内重试。只有所有要求满足后另行 complete。
- 单票回滚用 rollback，撤销用 reverted，证据冲突用 unknown。提供 Tickets、Product、Evidence、Reason、Next。整批回滚使用 restore，提交 Product、Environment、Version、完整保留的 Included 及相同证据字段。仅恢复实际受影响票的待交付提醒。原功能缺陷回原票整改。
- complete 仍需逐 AC 证据和 merges。最后一条 merge 的 onward 数组依次提供后续 PR 的 PR、Head、Target、Result，直合 main 省略。additional 按额外仓库对应的产品名提供同格式完整链。服务端查询 GitHub 合并与祖先关系。完成不等于归档。对已完成票使用 manage 的 kind=task、object_id、row_version、request_id 与 task={"Archived":true} 单独归档，false 恢复。422 指明缺项。收尾列明逐仓 PR、main、各产品阶段、证据来源、缺项、下一步及责任人。

## 用户决定和汇总

用户看板 GET /app/board/{project}/delivery 读取同一份记录。POST /app/board/delivery 受 Owner 会话及 CSRF 保护，传 Project、Request、Revision 和 Change。已明确授权的 Agent 可使用独立的 agent_approve 批准待授权交付。只有用户可以设置 template、decision（approved 或 paused）、waive 或 defer。两种例外均须提供原因，按产品、版本、目标及 Steps 下标生效，未指定下标覆盖剩余阶段。waive 永久豁免，defer 仅允许先完成，补交前仍提醒并拒绝归档。两者不授予发布权限，不豁免 Git 和其他验收。取消后可登记 abandon，后续发布检查误带。历史状态未知默认不计入，可据可靠记录补录 history，不能替代 Git 核验。

用户 GET /app/board/delivery-summary 返回本工作区可见且未归档项目中的待交付票 ID，按项目分组、按票去重。已完成及已归档的欠交付票仍在其中。新版首页可复用此接口。
## 授权范围内自行批准

用户在当前对话明确委托本次发布后，使用原设备与项目的 `wumode approve-delivery`。输入 request_id、row_version 和 task。按 delivery_status 复制 Release（键）、Product、Version、Scope、Tickets（原顺序）、Target 中的 Environment。Evidence 简述用户授权的范围，不写入私人对话。CLI 生成独立的 agent_approve 事件，保留真实会话及审计。仍须 project:manage、execution:report、execution:complete。进行中工单必须属于当前会话。

普通批次含已完成工单时，由当前代理在本会话申请批次。请求与代批的 Commits 都只填本次最新 main 的一个完整 SHA。代批另传 CompletedMerges，以每张已完成工单 UUID 为键，值为 Plans 中核实的 MergeVersion。提前核对每个合并结果均在本次 main 历史内，核对环境、制品和误带风险。服务器校验批次申请人、会话、工单状态、已核实的合并版本和完整范围。Evidence 是代理对用户委托的记录，系统不读取对话。原验收、状态和负责人保持不变。

只允许 pending，拒绝暂停、重复、版本冲突及批次不匹配。不可用新请求覆盖暂停决定。本人预览流程不适用。旧服务会拒绝已完成工单代批。成功后回读 approved 再执行，构建与切换前分别核对 main，变更后按新范围重建和核对授权。设备授权、豁免和延期规则保持不变。

## 只核对一次公开 PR

只合并代码或本机试用时，可跳过项目模板。主仓仍按项目绑定核验。先从 delivery_status 确认 PublicPRHint。其他仓库与主仓属于同一 GitHub 账号或组织、用本票同名工作分支直接合入 main 时，执行会话在单票 plan 的 Targets 中为每个额外仓库给出一个公开 PR。示例使用虚构的仓库和提交。

```json
{"Cli":{"Kind":"git","PublicPR":"https://github.com/team/tool/pull/31"}}
```

用 delivery_status 回读对应工单的 Units.Cli.Target.PublicPR。旧服务可能忽略新字段。链接未原样保存时停止提交，核对服务版本。完成时保留主仓合并记录，在最后一个 merge 的 additional 中按同名交付物补充证据。

```json
{"Cli":[{"PR":31,"Target":"main","Head":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Result":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]}
```

每票最多五个额外公开仓库，不重复，不覆盖同名模板。只接受 GitHub HTTPS PR 地址。服务在完成时匿名核对仓库身份、PR 编号、来源分支、提交、合并目标和 main 可达性。无法核实则保留未完成状态，恢复后重试。保存计划不会标记合并、改项目设置或触发部署。私有仓库、跨账号、不同工作分支、多级合并及实际安装发布继续使用原模板和对应证据。回退旧版前先核对未完成计划，保留公开 PR 证据，改用受支持的模板后再验收。

## 可选的项目交付模板

项目概览的「配置交付去向」和待交付面板打开同一个编辑器。无仓库可跳过。可从现有模板或历史已交付目标选择，历史建议不开启自动发布。使用当前项目仓库时不填其他仓库字段。其他仓库需要一起提供 Repository、FullName 和 Branch。

网页 GET /app/board/{project}/delivery 与无界面 manage delivery_status 共用 Repository（ID、FullName、Target、Revision）及 Templates。无有效绑定时省略 Repository。本人经原有 POST /app/board/delivery 保存 template 时，Change 可传 BindingRevision（无绑定为 0）防止绑定变化。冲突后保留输入并核对最新绑定和台账，送达未知时先回读，复用原 Request。保存后按交付物名称逐字段比对，后续 plan 中对应 Targets 值传空对象复用模板。合并、部署和运行验证分别核对。Agent 不获得本人写入权。

## 逐票核对和会话接入

在 capabilities 中核对 board.delivery_gaps 后，用 read 权限发送 `manage`。输入示例为 `{"kind":"delivery_gaps","ticket_id":"<UUID>","evidence":{"AC-1":"已核对文件"},"merges":[{"pr":7,"head":"<head SHA>","result":"<merge SHA>"}]}`。不提供候选材料也可读。返回的 missing 列出本次试交仍缺的 Goal、人工要求、验收、产品和 PR 证明。pending_delivery 与 state 独立。plan.Units 按产品保留版本、失败、回滚、未验证、下一步及证据。非仓库票的 git 为 not_required，可用 custom 目标记录资源版本与运行回读。

T10 样例见 cmd/core/code_gate_test.go。主仓 plan 的 RequiredPRs 可明确列出 1 至 10 个不重复的正整数。未指定沿用原行为。PRs 仍为引用。指定 [7,8] 而只提供 7 时返回 missing_pr:8，正式 complete 拒绝。补齐 7、8、后续到 main 及额外仓证明后，服务按原规则逐项核实。回读 verified_main 及 verified.Merges。仅有本项目当前绑定的已合并记录时，merged_to_target 按 PR 号提供提交，git 为 observed_merge。无法证明时为 unknown。试交无缺项不代表合并已核实。Agent 不能通过重写 plan 删掉必需 PR。

本人通过原有看板 delivery 接口提交 after_completion 或 require_delivery，精确指定 Tickets、Product、Environment、Version 与 Reason。前者仅将指定待交付环节移至开发完成后，归档仍检查。已有票不自动改变。运行验收、人工门禁、Goal 和 Git 核验保持有效。supersede 还须给出后继票 UUID（Successor）和 Evidence，两张票均已完成，要求同项目同产品与环境、不同版本。仅退出原产品的待交付提醒，保留原版本和历史，不计为上线。上述操作不授权部署。

无表结构变化。先升级 Hub，再启用 Client 显式 ticket-hook。回退 Client 可继续用原流程。使用新增台账动作后旧版服务无法重放，回退服务时保留新事件读取逻辑或前向修复，不能删除交付历史。查询原完成回执时，把原始 complete 的 request_id 改名为 object_id，保留相同执行、版本、材料和会话，传 kind=delivery_gaps。只在已完成且原请求内容与本会话回执吻合时返回 matching_completion_receipt=true。查询不会重提写入。

自动化验证使用 TestOwnerSessions、TestNineTicketsIndependentDelivery、TestOwnerSuperseded。临时库配合 WUMODE_TEST_BUSINESS_EXE、WUMODE_TEST_BUSINESS_PARITY=1 和 WUMODE_TEST_TICKET_HOOK=1 运行 TestBusinessSessionCLI，可验证真实 CLI 进程与临时 Hub。GitHub 多 PR、九票发布及回滚使用测试数据。无外部模型、无实际发布。

项目交付栏按授权范围内的目标与状态筛选，计数以完整清单为准。同一成果在两个环境待验证时分别计入。Main 显示最近登记项，展开可查看完整提交和工单。准备部署入口沿用项目模板，查看与配置不执行部署。

### 项目版本差异

DeliveryView 的 Inventory 按产品、环境、仓库、分支返回 Main 中有证据的合并及 Pending，另列 Build、Artifacts、上次验证时间 VerifiedAt、Running、Evidence 和 Unknown。Main 只覆盖已同步的受信合并与本人记录，不承诺是实时远端 HEAD。仓库不可读时不能将空清单当作已同步。本机 HEAD、计划、CI 和构建都不能证明运行。未配置目标仍列出合并。无 PR 的主线提交可由本人通过 main_commit 记录，传 Product、Targets[Product] 中的 Repository 和 Branch、Version 完整 SHA 及 Evidence。

result 可选传 ValidUntil（RFC3339），过期或恢复后待重新核对。没有期限时展示最近一次有效核验及时间。只在同一目标核对明确包含的票或提交，换版本不沿用旧清单。旧 runtime 记录只在仓库和环境唯一对应时采用，仅证明所列 SHA。项目权限沿用交付台账，归档只读。无数据或未知不表示零差异。

本人 Workspace 通过 GET /app/board/release-summary 按项目读取目标摘要，排除归档项目，不发送提交清单、证据或制品。Attention 来自相同的项目查询，按项目只计一项，包含待发布、待授权、待确认配置、待核验和异常。暂缓与豁免不删除记录，新合并和验证异常独立提示。展开后按目标进入原项目，读取不会触发写入。

### 集中发布预览

本人从项目交付栏或工作区进入「准备部署」，首次可直接填写产品和环境。服务目标绑定当前项目仓库。按当前运行 SHA 到目标 SHA 提供 git rev-list --first-parent 的完整输出，首次列出全部主线。界面展示清单中无票提交。已同步的未发布项不可删除，暂缓和例外须说明本批带入理由，否则取消并隔离变更。未知基线需先核验。请勿在说明中写入凭据。

草稿限当前浏览器会话。提交 request 只创建待决定的 Release，附 Preview.Changes、CI、Migration、Downtime、Backup、Rollback、Carry 和不可变的目标、版本、制品、提交顺序。decision 由本人指定同一批次、产品、环境、版本和范围，选择 approved、paused 或 cancelled。批准前重读范围和台账，版本冲突后需重新核对。取消后重新发起，新提交另批处理。普通指令及旧式 agent_approve 无法授权这种批次。审批与执行分开，实际执行还需核验 Git 范围和运行环境。

### 已批准批次的一次性执行

Core 的 release-once 由受控执行机显式调用，不是后台任务。只接受已批准的 Preview。专用数据库连接 WUMODE_RELEASE_DATABASE 不传入驱动。标准输入指定 Workspace、Project、Worker UUID 及 Release、Product、Environment、Version、RepositoryID、Repository、Branch、Checkout 和 Driver，路径为执行机受保护的绝对路径。驱动在检出目录之外，必须独立校验环境及实际运行版本。

按项目串行，目标不一致、Git 不是完整干净的 origin 主线、制品或基线不符时不激活。内部 runner 回执禁止从 Web 或 Agent 伪造。已记录意图的中断执行只查探针，不重做部署。需核对的 unknown 继续以同一批次查询，failed 或 rollback 查明原因再重新授权。仅完整的 SHA、摘要、健康、资源、持久配置核验可建立运行基线。不会代关票。

### 上线前迁移与回退

1. 先备份数据库、部署配置、当前镜像 ID 和应用数据，并在副本上验证可恢复。新版本复用 fulfillment_events，不重写历史验收或批量补造运行证据。先在副本升级所有读写该账本的 Core 实例，核对既有项目、仓库绑定、授权和运行记录，再开放新操作。没有有效运行证据的旧项目需人工核对。
2. 仅本人可决定新批次。执行机使用独立账户、受限的项目数据库访问、固定工作目录和单一环境驱动。限制账户读取范围并只允许必要的项目加锁与事件追加，隔离执行机与日常会话。限制配置文件、归档包、SSH 主机和私钥访问。用受保护的连接配置，勿把密钥放进 JSON、草稿或日志。切勿将用户提交的路径或脚本直接交给执行机。
3. 同步可信远端，按授权 SHA 建立独立完整检出。核对当前服务版本、备份时效、空闲空间、CI、迁移兼容性及回退条件。首次建立环境时独立验证为空，不能以网络错误代替空环境。Pi 驱动只更新已初始化且有已核实基线的栈，需先按 deploy/pi/README.md 准备目标。用 core release-once 从标准输入读取审批对应配置。无执行机时保留待执行，普通合并不启动本命令。
4. 在项目交付中回查运行 SHA、摘要、验证时间、实际包含项和剩余差异。unknown 时先恢复只读探针并对同批次重新核对。若目标仍在旧版本，核对持久配置和数据兼容性，再决定下一批。需要实际回退时，按授权使用保留的兼容制品及配置，复验健康、关键资源和真实版本。不要只回退页面状态。
5. 回退 Hub 本身前停止新批次并保全账本。没有新事件时可恢复旧镜像。已有 Preview 或 runner 等事件时旧 Core 可能无法回放，优先使用兼容修复版本。恢复旧库必须先评估并另行授权处理备份后新增数据，保留原始审计记录，不删除事件以规避兼容问题。

### 隔离验收记录（2026-12-27）

- TestIsolatedReleasePostgres 运行真实本地 Git、独立编译的驱动、临时 PostgreSQL 与回环 HTTP 文件服务。它生成、复制、激活并读取实际制品，保存旧内容并实测恢复。第一次包含直接提交、无票 PR 和两张空计划票。第二次只包含当次批准的三张票，新增项留在下一批。断开核验得到 unknown，恢复后只重查。后一次失败恢复上一版，归档隐藏提醒，恢复后再次呈现差异。
- 完整联验需先构建 Web，配置 WUMODE_TEST_POSTGRES 指向可丢弃的 PostgreSQL URL，并设置 WUMODE_TEST_BUSINESS_EXE 为安装版 CLI 的绝对路径、WUMODE_TEST_TICKET_HOOK=1、WUMODE_TEST_RELEASE_JOURNEY=1。执行 go test -count=1 -v -run '^TestBusinessSessionCLI$' ./cmd/core。测试使用临时 HTTPS Hub、临时设备授权、独立 Core release-once 进程与浏览器。CLI、工作区和项目筛选对照同一运行 SHA、一项剩余差异与回滚状态。新分支只用临时库，不修改实际设备授权。
- 仓库绑定、提供方合并证明、本人决定及故障信号是测试夹具。bash deploy/pi/test-release.sh 以模拟 Docker 核对真实脚本。未验证实体 RP4、生产 SSH、真实 ARM 镜像传输、生产数据迁移或线上回退。生产发布需要另行明确授权。

## Milestone 子票成果交接

从转换父卡到最终合验的简明步骤见[集中交付与复跑记录](../docs/implementation-records/2026-12-29-milestone.md)。`milestone_review` 和 `milestone_close` 的首次成功回执及原键重放均返回经认证的 `session_id`、`device_id`。网络中断后先读 `milestone_progress` 核对记录，保留原请求及请求键。

有最近 Milestone 的叶子票由当前执行者使用 `POST /remote/v1/complete`，沿用 `execution:complete`、会话、项目、`ticket_id`、`request_id`、`execution_id`、`row_version` 与 `snapshot_id`。指定 `kind=milestone_result`、`summary` 和按本票验收编号填写的 `evidence`。显式运行检查与本人确认仍受原门禁约束。整体验收留在 Milestone，不要求提供 `goal.*`、最终 PR 或整套 E2E。禁止带入 `merges`。普通完成和非 Milestone 工单仍走已有门禁。

一般票只交本票 AC。代码票还须在请求的 `task` 中交出以下信息。

```json
{
  "result_commit": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "changed_paths": ["src/main.go"],
  "unit_tests": {"status":"passed","command":"go test ./src","evidence":"ok, 8 passed"}
}
```

结果提交须与执行工作区的基线不同，路径相对仓库根目录。Hub 从已绑定的执行读取仓库、工作分支及基线，记录当前目标、执行、快照和成果版本。提交与单测为执行者报告，交接不证明远程合并、部署或用户目标已达成。

成功后本次执行结束并释放占用。卡片保留 `in_progress`，响应 `context.status=pending_integration` 表示已实现、待集成。丢失回执时用原请求幂等重试，或由有项目读取权限的会话以 `POST /remote/v1/manage` 传 `kind=milestone_results` 与 `ticket_id`，不传请求键。返回 `context.current` 和按版本倒序的 `context.history`（含当前版本）。整改时重新认领并启动，旧版本仅保留在历史。当前版本或快照不匹配时 `current` 为空，不应取旧记录代替。迁移 00109 有交接记录时会阻止直接降级。

### 里程碑内部集成

非代码成果交出后显示 `implemented`。代码成果处于 `pending_integration`。负责人从 `milestone_results.current` 获取来源版本，从 `milestone_baseline_read` 获取基线，核对改动与授权后在可信仓库使用 `go run ./cmd/milestone-git`。沿用准备分支的输入，保留基线分支、规则、里程碑和修订，补充 ticket_id、work_branch 和以下 merge 对象。before 必须是刚复核的集成头。

```json
{"result_id":"交接记录 UUID","base_commit":"本票基线 SHA","result_commit":"来源 SHA","changed_paths":["src/main.go"],"before":"合并前 SHA"}
```

助手用 Git merge-tree 检查冲突，以两个父提交建合并提交，再普通推送。分支前移要重新核对目标和受影响测试。冲突交原票整改，跨模块约定由负责人协调。禁止强推。回执不明时用相同参数复查远端第一父链。保护要求 PR 时，按仓库原流程从工作分支向集成分支提 PR，保留合并提交，遵循检查、评审和授权。保护拒绝、无法读取规则或无法证明双亲时保留缺口。

负责人用具备 execution:complete 的会话向 manage 提交 kind=milestone_integrate、ticket_id、row_version（成果 version）、snapshot_id、request_id，task 为助手输出的 integration（result_id、baseline_revision、before、after），保护路径补 pr 编号。Hub 核实仓库、上游基线、双亲、目标可达性和适用的 PR，再锁定重核版本。回读 milestone_results 的 status=integrated、integration 和 current。普通代码子票在同一事务写入本票完成凭证，响应 state=done，row_version 为关单后的版本。milestone_results 保留原交接版本、集成证明并标记 completed=true。内部汇合不证明已上 main。若本票另有尚未满足的指定 PR 或必需交付，响应 state=integrated，集成记录保留。回执不明先查结果或重放同一请求。

### 正常关闭子票和恢复存量工作（#618）

- 非代码票已交接、旧版本已集成但仍在进行中的代码票，以及补齐必需交付的子票，均可由负责人按当前 context 调用 `complete`，传 `kind=milestone_child`、`ticket_id`、`row_version`、`snapshot_id` 和新的 `request_id`。使用已验收的原交接，无须再认领、重传证据、创建逐票 PR 或申请强关。执行已结束，不传 execution_id、task、merges 或 evidence。读回票面 done 与 milestone_results。重复提交用原键。
- 旧票先核对当前成果及集成版本。仍待集成时先完成集成。已有下游交接时，按下游到上游顺序核对，快照变化先复查。普通分组按自身验收提交普通 complete。子看板可先关，里程碑继续合验。已登记候选的旧清单可沿用原合验流程，避免在交付中途改变清单。
- 已强关的历史票保持原审计和未验证结论，不生成验收凭证。跨里程碑的普通顺序依赖在核对当前强关回执、无未解决缺陷和特殊验收后可认领、启动。此时 dependencies 保留 completion_id=null，标记 availability=closed_unverified、verified=false 和 closure_version。不得把它当作可用实现或交付证据。明确的 merged、deployed、运行或人工验收仍需相应证据。无需删除依赖。若要重开已结束范围，仍遵循本人授权及祖先确认规则。

### 里程碑进度与下游

用 `manage` 读取 `{"kind":"milestone_progress","ticket_id":"里程碑或子票 UUID"}`，无需请求键。返回最近范围的 goal、goal_source、baseline_revision、implemented、total、items、gaps、ready_for_validation。items 包括责任方、票号、状态、有效交接版本及已核实的集成记录。普通分组展开，内层里程碑只算一个交付项。空目标、无成果、整改或待集成均不能开始合验。23/23 只表示全部交出，需继续查 gaps。此视图不修改工单状态。

同一里程碑内用原 Dependencies 声明依赖。context.dependencies 通过 implementation_id 区分局部成果和正式完成。代码集成后给出 source_commit、共享分支 target_branch 及可消费的 result_commit。非代码票按有效成果复用。上游换版、失效或改属其他里程碑时重新核对快照。明确要求正式交付时，可在原 Plan.DependencyGates 中按依赖 UUID 声明 merged 或 deployed，保留正式完成及对应交付证据要求。普通树保持原有规则。

### 按仓集中验证和交付

1. 负责人先读里程碑 context 再查 milestone_progress。ready_for_validation 为真时，按仓读取基线和最新远端。以主仓为例，在独立集成目录执行 `git fetch origin main`，核对工作树干净和分支身份，再按保护策略把最新 main 合入集成分支，推送后复查两端 SHA。内层使用外层集成分支作目标。目标前移或冲突需重新同步、复核受影响的改动并重测。
2. 针对同一候选执行集成、E2E、构建、回归和原目标预检。通过后，用 manage 传 kind=milestone_candidate、里程碑 ticket_id、row_version、snapshot_id、request_id 和下列 task。manifest 来自 progress，previous 为本仓上次登记的 revision，首次传 0。checks 的每一项传真实结论和观察记录。

```json
{
 "manifest":"当前清单摘要", "previous":0, "github_id":42,
 "head":"候选提交", "base":"最新目标提交",
 "checks":{
   "integration":{"passed":true,"evidence":"记录地址"},
   "e2e":{"passed":true,"evidence":"记录地址"},
   "build":{"passed":true,"evidence":"记录地址"},
   "regression":{"passed":true,"evidence":"记录地址"},
   "goal":{"passed":true,"evidence":"原始场景和覆盖说明"}
 },
 "remaining":"遗留说明"
}
```

Hub 根据当前有效的 integration 自动汇总贡献，逐一核对不同的合并提交在候选中可达。已配置的附加仓以 extra 传入实际票号到贡献 SHA 的映射，不能改写主仓自动推导的结果。候选必须包含同步的目标。测试证据由负责人报告，远端提交和 PR 由 Hub 核对。

3. 在对应仓库用 `gh pr list --state all --head <集成分支> --base main` 先对账。核对来源、目标、清单和 SHA。未存在才用 `gh pr create --head <集成分支> --base main --title <用户目标> --body-file <汇总说明>`。说明列出目标、工单、贡献、五项结果和遗留。按现行 CI、评审和授权合并，使用 `gh pr merge <编号> --merge --match-head-commit <候选提交>`。内层向上层交接，遵守上层保护。目标或候选变化时先更新验证。回执丢失要核对原 PR 和远端，不能重复开单。
4. 同一 manage 入口提交 kind=milestone_delivery，task 传 manifest、github_id、previous（候选 revision）、head、pr、result（合并 SHA）。内层直接集成可省略 pr。核实后 progress.deliveries 按仓记录 PR、分支、候选、证据和逐票引用，delivery_gaps 列出缺仓或缺合并。多仓仅补缺失部分。身份、父提交、候选、目标或清单不一致时不签发交付。请求结果不明先查进度或重放原请求。合并证明仍需后续实际目标合验。

若汇总 PR 已合并且当前清单尚未登记候选，直接调用 `milestone_delivery`。传 `previous=0`，同时填写步骤 2 的全部候选字段和步骤 4 的 pr、result。base 和 head 分别为真实合并提交的第一、第二父提交。五项检查必须对应原候选，缺失时在该版本补验。Hub 核对逐票贡献与基线包含关系、双亲、PR 仓库及分支、真实合并和当前目标可达性，一次写入候选和交付。无需回退 main、恢复已删分支或再开 PR。已登记候选时沿用步骤 4。回读 deliveries 后继续原目标合验。

### 里程碑 GitHub 校验与限流恢复

每次新校验都向 GitHub 核对仓库数字 ID 和名称。候选与目标分支、PR 合并状态和当前目标可达性按阶段实时核对。Hub 在单个进程内按项目、绑定版本、仓库 ID 与名称、认证范围复用已证实的完整 SHA 祖先关系和有序双亲。连成一条链的贡献优先比较链尾，缺少证明时才补查。拒绝访问时清除对应缓存，重启或容量淘汰后重新查证。缓存只保存提交关系，不保存令牌、分支结论或交付状态。

服务日志 `milestone GitHub verification` 记录阶段、认证方式、各端点读取次数（不含换取安装令牌）、复用次数、最后端点、结果和冷却秒数。`installation` 表示安装认证，`public_unselected` 表示 Hub 的 Repositories 未选中该仓，`public_no_app` 表示未配置 App。公开访问共享出口额度。启用安装认证需要 GitHub 安装范围和 Hub 本地清单同时包含对应仓库，选中的仓库被拒绝后不会转用匿名请求。`branch_moved` 要重新同步并复测，`denied` 要核对权限。

GitHub 返回 429 或明确限流的 403 时，Hub 返回 HTTP 429、Retry-After 秒数和以下结构。优先采用有效的 Retry-After，其次采用额度为零时的 reset 时间。限流未给出有效时间时等待 60 秒。普通 403 不按限流重试。

```json
{"machine_code":"GITHUB_RATE_LIMITED","stage":"milestone_candidate","auth":"public_unselected","endpoint":"compare","retry_after":37,"state":"pending_verification","next":"retry_same_request"}
```

同一 Hub 进程的里程碑校验按安装或匿名出口共享冷却，期间不再请求该额度的 GitHub 接口。冷却不影响独立开发和已成功请求的回执查询。保留完整原请求、原会话和 request_id，等待指定秒数后先查 milestone_progress，再按原请求重试。Hub 不启动后台任务。未通过校验不登记交付，重试仍检查授权、快照和版本，冲突时先核对当前状态。成功回执重放不重复写入或查询 GitHub。

### 从原始场景收口

负责人重新读里程碑 context 和 milestone_progress，核对原话、环境、清单、逐票成果与 delivery_gaps。已完成子票保留其验收和贡献，合验时关联主分支证据，不重复关单。仅交接且未集成的代码仍不能完成。

- 发现问题用 complete，kind=milestone_review，传当前里程碑 ticket_id、row_version、snapshot_id、request_id、summary 和 task。task 包含 manifest、issue。ticket 问题另传 ticket_id 指向原子票，未关闭的里程碑下，局部完成的子票可退回进行中，历史仍保留。若会使已关闭祖先失效，先核对影响并按原流程取得确认。原执行者或合法接手人重新认领、修复和交接。contract 表示负责人协调，omission 表示原目标漏项，addition 表示范围决定归用户，release 表示待发布。新增需求单独跟踪，不能把范围建议当用户决定。
- 通过时同一入口传 kind=milestone_close、summary、evidence（原 AC 与 goal.status、goal.result、goal.evidence、goal.gaps）及以下 task。负责人负责核实含义和观察真实性。Hub 核对原 Goal、版本、要求的场景、预期与观察是否一致及既有权限。明确要求人工确认的项不能自动签发。
- 场景按用户原话列出预期。单机测试即使通过也无法替代下例第二台设备的实际观察。每个必需 AC 都要有对应场景和证据。

```json
{
 "manifest":"当前清单摘要", "goal":"原始目标全文", "entry":"使用入口",
 "scenarios":[{"criterion":"AC-1","environment":"测试环境","version":"交付提交或实际运行版本",
 "expected":["A 上传","B 下载","内容一致"],"observed":["A 上传","B 下载","内容一致"],
 "passed":true,"evidence":"实际观察记录"}]
}
```

同一版本的整改说明放 resolution。普通分组有独立要求时用 groups 按组 UUID 传对应证据。运行交付须先获授权，按已有交付计划及最新 main 完整构建、切换、核对运行版本。任务要求运行时，传 runtime 和相应交付记录，缺授权保留 pending_release，禁止仅凭 PR 收口。非代码票无需补 Git。内层合验通过显示 validated，外层取得主分支证据后统一收口。整批写入在同一事务内完成。回执丢失先查进度、原请求和每票 context，按原键重试。progress.review、review_history、deliveries 和 items 保留合验与交付的对应关系。
