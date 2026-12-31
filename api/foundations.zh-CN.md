# 读取项目协作指南

在当前设备和项目上查询 `projects.foundations` 能力。有 `read` 权限时，把 `{"kind":"foundations"}` 交给 `wumode --project <UUID> manage`。可选 `object_id` 指定一份本项目已发布的 Spec。仅在当前工单或项目规则明确引用该 Spec 时使用。可选 `ticket_id` 指定同项目的工单以比较目标。请求不带写入键、正文或版本。此接口不认领、不确认、不写入，也不依赖仓库绑定。

## 正文与来源

项目描述来自项目当前版本，使用 `project_revision` 定位，不是正式规则。`sources` 仅列已发布的 Instructions、已采用的本地和继承宪章版本以及明确选择的 Spec。每项含类型、来源项目、文档 ID、发布修订和 SHA-256。宪章另带采用版本。跨项目只读当前项目采用的确切版本。不得用来源项目最新内容替换。按需经原有授权路径核对原文。

固定采用标记为 `fixed`，跟随发布的宪章列出当前成员关系对应的 `spaces`。以来源项目、文档 ID、修订去重，保留不同版本及其冲突。旧交接按原修订定位。

本地 Memory 独立检查授权和索引。`shared_charter` 仅在 `verified` 时提供规范文档 ID 和本地提交。读原文用同一项目的 `memory local-charter`，提交变化时重新核对。历史 WuMode 标识仍能解析。未配置、不可见、索引变化和暂不可用分别为 `unconfigured`、`not_visible`、`index_changed`、`unavailable`。字段缺失时沿用原授权入口查证。无法核实只暂停依赖共享内容的判断。个人偏好不参与授权或覆盖项目依据。

纯文本继续使用原编辑和发布流程，无需迁移。要提供机器可读的摘要，可在已授权的文档中放入一个独立代码块。下列内容仅为样例。

```wumode-foundations
{
  "mission": "让编辑能在发布前发现链接错误",
  "audience": "编辑",
  "rules": [
    {"scope":"project","decision":"release","value":"由负责人确认","exception":"紧急修复走已有应急流程"},
    {"scope":"web","decision":"verification","value":"发布前检查失效链接"},
    {"scope":"web","decision":"review","value":"复盘漏检链接"}
  ]
}
```

`scope` 和 `decision` 使用 1 至 64 个小写英文字符、数字、点、下划线或连字符。`project` 覆盖整个项目，其他范围按名称精确匹配。`mission` 与 `audience` 保留给顶层字段，两份声明不一致时也报告冲突。每块最多 8192 UTF-8 字节、24 条规则。规则只能描述决策，不能授予新权限。不能从未写入结构化块的自然语言推断无冲突。

## 局部例外与版本复核

普通规则默认不可覆盖。共享规则可显式声明 `overridable: true`。本项目已发布的 Instructions 使用同一 decision、相同或更窄的 scope，并用 `override_reason` 说明例外。两份发布均须来自项目所有者。项目级规则也可在同一份 Instructions 中明确允许组件例外。来源下标、范围和理由见 overrides。两个 Space 仍是平级声明，互斥时并列。只暂停依赖 conflicts 中相应决策与范围的操作。任何例外都不能改变权限、发布或任务门禁。

按票读取时包含本票与祖先约束的工单 ID、版本和验收项 ID（constraints）。工单 context 的 rule_basis 同时列出所采用的已发布 Spec。manage foundations 按相同的工单和祖先范围核对正式 Spec。若提供 object_id，还会单独核实这份原件，其他已关联的 Spec 不能代替它。正文从同版本 context 读取。未配置工作区发布源时 workspace_defaults 标为 unconfigured，个人偏好不充当默认规则。repository_rules 为 verify_local_agents 时应在当前仓库核对 AGENTS.md 与目录补充，不能假定已读取本地文件。无仓库或未核对时分别显示 unbound 或 not_checked。

已开始执行的 space_principles 给出仍有权读取的同一原件的 start_revision 和 comparison。变更后 charter_review_candidates 列出需判断影响的验收项，实际影响由条款比对确定，保留原执行证据。移除成员关系后不回显原空间正文或标题。

## 调用方处理

| 观测 | 应对 |
| --- | --- |
| `available` | 展示来源与可用摘要。`review` 是需核对原文的来源下标，纯文本仅给引用。 |
| `unconfigured` | 本次没有项目描述和适用发布来源，仍须遵守当前授权。 |
| `incomplete` | 声明格式无效。按 `review` 查阅原文，请负责人修订。 |
| `conflict` | 同一决策在重叠范围中取值或例外不同。展示 `conflicts` 中的决策、范围和双方来源，不自行选择。 |
| 401、403 | 身份失效或无权限，丢弃旧摘要，重新核对当前身份。 |
| 404 | 项目或所选发布版不可见。不得推断其是否存在。 |
| 离线、503、旧 Hub 无此能力 | 标记不可用。通过获准的 `context` 或 `overview` 核对，禁止复用上个项目的摘要。 |

例如 `{"status":"unconfigured","sources":[]}` 表示无配置。`{"status":"conflict","conflicts":[{"decision":"release","scope":"web","sources":[0,1]}]}` 表示需核对 `sources[0]` 和 `sources[1]`。下标从零开始，仅在当前响应内有效。401、403、404 不返回指南正文。

保存仍使用 `instruction` 或 `spec` 和最新 `row_version`，发布使用对应的 `publish_instruction` 或 `publish_spec` 及独立权限。草稿不进入摘要。回执丢失先核对原请求，同一请求键和原载荷可幂等重试。409 时重新读取并核对他人修订。恢复旧内容应另存草稿后按权限发布新修订，不改写历史。

## 阶段目标与贡献

项目描述和纯文字使命继续有效。需要量化时，可以在 Instructions 的同一个协作指南块内添加以下 `objective` 字段。这里使用虚构的导入功能示例。

```json
{
  "objective": {
    "phase": "小范围试用",
    "period": "试用期",
    "outcome": "编辑在提交前能发现错误的列名",
    "contributions": [
      {
        "subsystem": "导入预览",
        "change": "预览时标明错误列名",
        "measure": "每 10 个列名错误样本中成功提示的个数",
        "baseline": 0,
        "target": null,
        "evidence": "导入样例集第一版，列名校验组"
      }
    ]
  }
}
```

只需要文字时仅填 `outcome`。贡献可选，最多 12 项。每项说明子系统、改变和可回查的验证依据。数值需配观察口径，未知为 `null`，已测得零为 `0`。不采集遥测。保存草稿不会改变当前目标。本接口只把项目负责人发布的本项目 Instructions 中的阶段目标作为正式值。其他来源的阶段目标标为 `pending_objective` 并省略内容。授权编辑可保留建议供审阅。切换阶段后通过旧交接记录中的文档 ID、修订与摘要核对旧版。

按票读取时，`ticket` 同时返回本票、实际目标来源票、来源版本、目标与比较结果。`project_source` 是对应发布来源的下标，缺省时参考项目描述。不同措辞会提示 `clarify_contribution`，需核对本票如何促成当前结果，不能据此判定冲突或改写任一目标。`same_text` 仅代表文字相同，`unknown` 表示缺少依据。父票引用失效时不自动换用另一个目标。

## 独立建项与从空间建项

一句话即可得到项目名、编号和独立的指令入口。默认不创建仓库文件、不要求 Wish，不自动发布。未登记 Memory 且无待处理加入请求的独立项目，获准查询宪章后返回 `unconfigured`。授权、索引和可用性检查仍然生效。

在新建项目中展开「从空间建项」，通过当前会话有权读取的项目查看空间列表。选择只影响新项目。创建前可核对共享数量、预选模板和规则适用范围。模板沿用建项设置，共享资料的可读性与宪章采用分开验证。模板不会复制文档或扩大权限。

- 负责人建项沿用 `POST /app/board/workspace` 的项目 UUID。可选的 `SetupSpace` 和 `ReviewDraft` 随项目、仓库设置在同一事务保存。迁移 `00122` 只记录意向，回退前须导出。重试同一 UUID 不可改变原意向。后续关联复用该 UUID，禁止重建项目。
- 项目设置与新建入口均可恢复。项目列表的 `setup` 只提示待办步骤和原请求编号。空间 ID 在目标项目获准读取的 `space_list` 中以 `SetupSpace` 返回。使用现有预览、明确确认与原请求回执，已保存待索引时用 `receipt` 对账。
- 加入后从目标项目检查当前成员、概览的采用来源和共享宪章版本，再按需整理协作草稿。成员资格以活跃索引为准。建项意向和历史回执本身均不授予访问权，也不触发重新加入。

## 建项时可选的协作草稿

一句话建项仍可直接完成。勾选协作草稿可在创建后审阅，也可稍后从项目 Instructions 打开。负责人可以手填，或粘贴当前 Agent 给出的 JSON 建议，例如 `{"audience":"项目维护者","verification":"在空目录演练首次配置"}`。页面不调用外部模型。导入只补充尚未处理的空白项，保留已有描述、修改、拒绝及暂缓的决定。

迁移 `00117` 为每个项目单独保存审阅草稿。创建或保存回执丢失时，先用原项目 ID 或请求键核对。版本冲突时保留本地内容，核对较新版本后再编辑。只有明确采纳的内容才能转入 Instructions 编辑器。已有配置块需人工合并。保存审阅和转入编辑器都不会发布，仍需按原权限确认发布，之后新会话才能读到该版。

## 通过当前对话补全同一份草稿

迁移 `00120` 为原草稿记录可由 Agent 接续的字段，并单独保留无正文的幂等回执。原有内容默认私有。只有同一项目的 `read` 及 `project:manage` 同时有效时才可调用。无权或已撤销的会话不能读取草稿。普通概览、工单和已发布依据不包含这些内容。

- 查询 `projects.foundation_draft` 能力后向 manage 提交 `{"kind":"foundation_draft"}`。context 内有 project_id、version、items、locked，最近一次经此入口保存时还有 request。locked 仅列本人维护的键，不返回正文。本人之后编辑某一项即收回该项的对话访问权。
- 展示差异并获得用户明确保存授权后，按 `projects.foundation_patch` 能力调用 manage。提交 `kind=foundation_patch`、原 row_version（首次为 0）、新 request_id 和 task，例如 `{"confirmed":true,"items":{"boundary":{"source":"manual","state":"accept","text":"只调整洗衣时段"}}}`。建议只能以 suggestion 和 pending 组合提交。服务在事务中重新核对项目权限，confirmed 表示调用方已核对用户意图，不能授予权限。
- 保存后回读，同键同版本同内容可重试。409 表示版本、键或字段归属冲突，重新核对后才能更新。没有能力时在本人原入口继续。任何保存都不会代替发布。降级前需先保全回执。

## 本人的 Wish 与项目可见目标

项目列表的 Wish 入口允许先记一句原话。浏览器本人用 GET `/app/board/workspace/wishes` 核对私有历史，用带 CSRF 的 POST 提交变更。每次传 ID、Request 两个 UUID、Expected（该 Wish 最新 Seq，初始 0）和 Action。成功 204 后按 Request 回读，丢回执沿用原请求，冲突 409 对比历史，输入无效 400 修正后重提。私密草稿只保留在当前页面内存。迁移 00123 降级前先保全个人历史。

- create 需要 Original，可填 Source。Goal 中可填 Beneficiary、Pain、Vision、Boundaries、Signs、AI 与 Idea UUID。只引用同工作区 Idea，不复制正文。revise 提交新的完整 Goal、Reason、Affected，可填日期 Effective（YYYY-MM-DD，缺省按记录日期），新 Revision 保留旧版和原话。
- share 明示 Project、Summary、Contribution 和 Verification，向该项目全部有读取权的成员与设备公开该版本的摘要、预期贡献和验证方式。项目 overview 的 wish_goals 只按当前授权投影。目标改版不会扩展授权。revoke 指明 Project，停止后续读取，已取得的副本无法追回。原文、AI 整理、历史、私人身份和 Idea 引用不通过此入口分享。

从愿望建项可在本人建项请求中选填 SetupWish，包含 ID、Expected、Summary、Contribution、Verification。它与 SetupSpace 互不依赖。项目 UUID 同时作为建项意向的请求号，同一事务记录私有 prepare。项目列表仅向本人返回待确认的 wish 和独立的 setup。核对项目和三项内容后，以 wish.Expected 为准调用 share 或用 revoke 取消意向。关联失败只重试该步骤，丢回执核对原请求，冲突重新核对目标版本。解除一对关联保留项目和历史，其余授权不变。项目概览按每对的最新授权输出 revision、summary、contribution、verification。

### 成果复核

Goal.Signs 是可选的成功标志数组。每项填 Change、Target、Window、Source，可补 Baseline 与 Guard。改变目标或条件用 revise，不改原话。基线留空表示未知。按完整标志内容对照历史，同名但条件不同的记录不作新条件的依据。

- observe 提交 Evidence。Sign 必须匹配本版的完整标志。Reference、Version、Observation、Sample、Gaps 分别记录出处、成果版本、观察、样本和未测部分。Kind 取 task、delivery 或 experience。前两种的 Assessment 固定为 unknown。体验记录可转录有 AIReference 出处和依据的 partial、met 或 unmet 判断。服务不自动调用模型，不验证外部来源真伪。
- 接手可记录 Handoff 的 Purpose、Decision、Verified、Next 和 Repeats。次数未测填 null，有重复时在 Repeated 写明内容。只在实际偏离时填写 Drift 的 Change、Cost、Simpler，与原话和本次证据一起展示。
- decide 由本人提交 Decision（continue、adjust、realized 或 release）及 Reason。决定只属于此版，不能通过 observe 写入。未交付所有项目也能复核，决定不影响任务状态和项目授权。
