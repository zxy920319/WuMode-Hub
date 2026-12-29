# 项目看板属性与归档

迁移 00072 为项目保存标签样式、字段定义和任务字段值。先备份并验证恢复，回退应用后才能回退迁移。Down 会删除新增的属性和附件归档标记。

Owner 通过带 CSRF 的 POST /app/board/properties 传 Project 读取 Version 和 Data。写入同时提供当前 Version 与完整 Data，包含 Labels、Fields、Values，最大请求 1 MiB。版本冲突返回 409，重新读取后处理。多选值以换行分隔。标签关联仍使用任务 Tags。字段不修改任务验收定义。

GET /app/board/workspace/archives/{项目 UUID} 汇总规格、附件和任务归档记录。归档不会删除附件、引用或历史。附件使用 workspace 的 archive_file 操作，TargetRef 为当前文件版本。已取消和已完成的任务可单独提交 Archived，解除归档不改变原状态。待办任务可以在同一次编辑中取消并归档，仍须通过取消资格与子任务检查。未取消的代码任务仍须满足交付门禁。批量操作逐项执行，在首个拒绝处停止并显示已成功数量。旧记录缺少归档时间或操作者时留空。

GET /app/board/workspace/timeline/{项目 UUID} 返回最近 500 条项目事件，任务属性差异来自相邻编辑快照。当前没有通用 Automation 运行时。

## 设备管理项目标签

带 read 权限的设备向 witchup manage 提交 `{"kind":"labels"}` 获取标签样式数组和 row_version。更新需要 project:manage。传 kind 为 set_labels、当前 row_version（初次为 0）、新 request_id 及 task.Labels 完整数组。每项提供 Name、Color（#RRGGBB）和 Description。冲突时刷新并比较，送达未知时沿用原键。写入只更新标签库，不覆盖自定义字段。

任务关联仍通过有权限的 manage task 编辑 Tags。重命名、合并或删除时，先逐项核对更新关联任务，再修改标签库。历史文本标签在没有样式时仍然显示。

## Milestone 卡片与归属（#575）

在原项目使用 `manage` 的 `kind=task`，沿用 plan:write、object_id、row_version 和 request_id。新建时使用新的对象和请求 UUID，版本为 0。下面各例仅展示外层请求的 task 字段。

- 先记标题可传 `{"Title":"跨设备传输","Tags":[],"Plan":{"Type":"milestone"}}`。也可同时填写 Goal 与 Plan.Criteria。
- 转换已有可编辑卡片时只传 `{"Plan":{"Type":"milestone"}}`。这样无需重写标题、标签、验收、依赖或受保护的检查。转回时只传原类型，例如 `{"Plan":{"Type":"code"}}`。直接新建的里程碑可转为 general。代码卡的工作分支、目标和合并门禁随卡保留。转换和内容修改分次提交，每次回读版本。看板 API 使用同一编辑规则。
- 转换不启动执行。已有执行、过期版本、已关闭祖先等沿用结构编辑限制。有进行中后代时不转换。失败后按原对象核对，回执丢失时以原请求重试。历史保留每次变更前后的类型。

通过 `context` 读取当前范围。当前卡是里程碑时返回自身，否则返回最近的里程碑祖先。普通树不增加 milestone 字段。示例中的 ID 为占位符。

```json
{"milestone":{"ticket_id":"M","task_version":2,"parent_id":null,"goal_source":"M","goal_version":2,"goal_available":true}}
```

在同一快照的 ticket 或 ancestors 按 ID 和版本读取 definition.acceptance 及 definition.goal。parent_id 为外层最近的里程碑。原始 Goal 可以来自该里程碑或它明确引用且仍在本树中的上级。缺失时 goal_available 为 false，来源及版本为 null，不回退到其他目标。移动后重新读取，已有执行的固定目标不随归属改变。

### 共享开工基线

1. 负责人读取里程碑 context。无代码时直接登记要求、接口合约、验证路径、环境和已知缺口。代码仓在本机运行 `go build ./cmd/milestone-git` 构建的程序，在干净的项目 checkout 以 JSON 标准输入提供 `{"milestone_id":"M","github_id":42,"repository":"owner/repo","branch":"milestone/M","target_branch":"main"}`。嵌套时 target_branch 用上层已登记的对应集成分支。程序核对 HTTPS origin、gh 返回的仓库 ID、分支规则和目标最新提交，通过 GitHub 创建引用，仅用本机同一 Git 公共目录中的持久预留记录恢复。失败先查远端，再用相同参数重试，同名无主分支不覆盖。保护规则不可读时暂停该仓准备。protection 为 direct 或 pr，rules_hash 记录规则指纹，实际写入仍须服从远端保护。
2. 使用 manage 写入 `{"kind":"milestone_baseline","object_id":"M","snapshot_id":"S","row_version":0,"request_id":"R","task":{"requirements":"要求版本","contract":"接口约定","verification":"E2E 路径","environment":"测试环境","gaps":[]}}`。代码范围将上一步输出的 github_id、repository、branch、target_branch、base_commit、protection、rules_hash 一起放入 task。额外仓库放入 additional 数组，必须匹配本里程碑已登记交付目标。首次 row_version 为 0，后续修订用回读的基线版本，保留原记录。
3. 子票或里程碑用 manage `{"kind":"milestone_baseline_read","object_id":"本票ID"}` 读取最近里程碑的 context 和 row_version。代码子票没有显式目标时，将返回的 context 补充 baseline_revision（本次 row_version）、ticket_id、work_branch 和绝对路径 checkout，再交给本机程序。它从远端集成分支最新提交创建独立分支和工作树。将输出原样作为 start 的 workspace_report。Hub 校验绑定、版本、目标、integration_head 与 base_commit 一致性及其他执行的占用。显式目标沿用既有流程。规则、绑定或要求变化时由负责人复核并更新基线，已开工的分支不自动切换。

类型存于现有版本化编辑快照，不改项目默认类型或历史捕获记录，无需表迁移。此阶段仅提供类型转换与归属上下文，里程碑本身不走普通叶子执行或普通父卡完成。子票现行合并要求保持有效。回退旧服务前应核对新增类型，旧客户端无法编辑时保留原记录。

### 看板与实际进度

在原任务的「验收条件与 AI 交接」里选择「里程碑」。已有卡片的类型转换单独保存，保留原字段与草稿。涉及归属变化的转换或移动可在提交前取消。子票详情展示最近里程碑的目标、负责方和证据。已实现数量与子看板中的已完成数量分别显示。

登录后的看板通过 `GET /app/board/{project}/{ticket}/milestone` 读取与 `manage milestone_progress` 一致的只读视图。已实现 23/23 仍可能待集成、待合验或待发布。读取失败显示未知，不能用零替代。回执丢失时沿用原请求核对。
