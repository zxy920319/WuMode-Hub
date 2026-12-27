# 查询合并记录和制作 Memory 索引

沿用 Hub 的 GitHub 事件、手动导入和原有 project_deliveries。新查询不启动扫描。事件在现有接入点核实仓库、PR、合并时间和 SHA，按工作区、项目、稳定仓库 ID 与 PR 号保存。只有已合并、目标分支符合原绑定、当前仍能唯一定位项目的记录进入查询。改名保留稳定键。目标不符、已解绑或有歧义时先核对项目。

## 查询项目变更

使用有 read 权限的原设备与项目，向 `wumode --project <项目 UUID> manage` 的标准输入传一行 JSON。task 和其中各项可省略。UTC 日期含首尾，limit 默认 25、最多 100，下一页传返回的 context.next_offset。同步期间有新记录时可重新取页，按稳定键去重。

```json
{"kind":"change_log","offset":0,"task":{"from":"2026-01-01","to":"2026-12-31","ticket":"DEMO-17","pr":42,"query":"搜索","limit":25}}
```

- merge 提供合并依据和结果短句。author_sections 标明模板解析出的段落，mentioned 仅列作者提及且能匹配当前项目的票号，linked 对应已有绑定和补录事实。老 PR 允许缺段、无票。完整 PR 通过原链接核对。
- evidence 包含检查、发布、部署和运行记录的出处编号、时间与适用 SHA。corrections 标记人工更正时间，原始补充保留在现有交付历史。缺少部署记录时不能根据合并推断上线。
- 仅有日志归档的 PR 交由所有者使用现有工作区 fact 操作记录 archive_only，误标可用 include_change 更正。需提交对应合并 SHA、证据链接和原因。标题或正文声明不会触发豁免。
- 结果短句取标题，空标题回退到变更段首行。可能含敏感信息或不适合直接引用时，archive 为 review，不生成索引。筛查有局限，提交前仍须核对摘要和接收范围。

## 项目变更记录

项目设置的「交付记录」默认按合并时间倒序展示，每页 20 条。输入功能关键词、完整票号或 #PR 查询。作者提及的票号不建立关联。只有本项目已关联的票可按需展开需求沿革，沿用当前需求判断与待复核标记。点开作者说明才读取该条 PR 正文。管理来源时按页读取，并单独取得回滚选择所需的原链接。

已登录的工作区所有者通过 GET `/app/board/workspace/changes/{project}?view=merges` 读取摘要。可用 offset、pr、ticket 或 query，需求详情用 view=requirements 并传原变更 id、pr 与 ticket。view=evidence 按时间列出有依据的执行与回滚步骤，覆盖非 PR 交付，不把发布意向当作结果。管理入口用 view=manage，可传 id 或 offset。view=sources 仅返回原链接、标识和时间。导出及旧接口保持兼容。上述查询不调模型、不发起部署。

## 批量准备 Memory PR

在受权的 Memory 工作分支中核对 registry/projects.yaml 的项目、仓库 ID 与分支。将上面查询返回的一个或多个完整 JSON 响应依次交给下列程序。每批上限 16 MiB。只处理当前项目，输出补丁供审核，无网络请求，也不直接改动工作区。

```text
go run ./cmd/change-index -memory <Memory工作树> -project <项目UUID> < pages.json > changes.patch
git -C <Memory工作树> apply --check <补丁绝对路径>
git -C <Memory工作树> apply <补丁绝对路径>
```

核对差异，按 Memory 既有校验、工作分支和 PR 流程提交合并。一个 PR 可以包含多条记录。程序只在项目 CHANGELOG.md 新增带稳定键的单行，保留原行和人工注解。重复执行没有新行时补丁为空。人工并发修改导致检查失败时，保留当前文件并重新生成。相同键的既有内容纠错走单独的人工审核差异。索引失败不回滚原交付，也不阻止原票完成。

格式复用 Memory standard/pr-authoring.md 第 5 版和 #148 语料解析器。可用 `go test ./cmd/change-index ./internal/core/knowledge` 复验。隔离数据库另跑 TestDeliveryPostgres 和 TestDeviceTicketMatrix/change_log。
