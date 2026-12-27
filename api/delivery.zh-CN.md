# 交付物、发布与完成门禁

迁移 49 新增项目交付事件。先备份并验证恢复，停止写入后升级数据库与 Hub。已有事件时禁止降级删除历史。新服务对代码票要求先声明交付影响，旧客户端的普通完成命令可能被拒绝。发布新版 CLI 和会话技能后再恢复执行。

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

- plan 由在执行的归属会话提交。无执行的分组票可以声明自身目标。Targets 是完整清单，空对象加 Reason 表示无需额外交付。产品值使用空对象沿用项目模板，或指定单票目标。Versions 按产品覆盖 Version。记录本票 Commits 和 PRs，删除目标须说明理由。变更产品、版本、环境、阶段或提交后核对旧证据是否仍匹配。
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

在原设备与项目下执行 witchup approve-delivery。标准输入为 request_id、row_version 和 task。task 逐项复制 delivery_status 批次的 Release（键）、Product、Version、Scope、Tickets（原顺序）、Target 中的 Environment，另填 Evidence 记录授权依据。CLI 生成独立的 agent_approve 事件，保留真实会话及审计。必须同时具备 project:manage、execution:report、execution:complete，且全部票在该会话执行中。只允许 pending，拒绝暂停、重复、版本冲突及批次不匹配。成功后回读 approved 再报告实际结果。设备授权、豁免和延期规则保持不变。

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
