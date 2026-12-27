# Context Pack v1 关联资料读取

## Hub 关联讨论

以已授权项目与票据 ID 读取 context。正式要求取自当前快照，idea_background 是独立的可变背景。无关联时该字段缺省。禁止由标题搜索补出关联。读取器只在同票、同快照、同权限下追随 next_offset，最多 8 页。服务端按 Idea ID 排序，每页最多 4 条，条目累计超过 8192 字节会提前分页。下一偏移量等于本页起点加实际条数。

- linked_version 为当前有效关联所指的最大版本，content_version 为当前正文版本。两者不等或 truncated 时，在 4 次定向详情读取额度内用 idea_get 和 idea_version 的 exact_revision 分开检查。无法补全时标明缺口。
- Archived 不提供 sections。撤销最后一条有效关联后，下一次 context 不再返回该 Idea。不得从旧版本或本地副本恢复撤销内容。Idea 可在其他授权范围内独立存在。
- 只有授权的 idea_evidence 返回的可见原话才可作为引文。AI 推测、无法回查的发言和后续更正分列，不影响正式规则。读取前后核对关联集合与版本，拒绝或变化时丢弃失效材料。
- 不向 Memory 写入 Idea。知识检索在客户端独立授权，按当前活动快照读块。最多 4 个查询，每个前 8 项，显式引用优先，其他按每个列表首次出现的 1/(60+名次) 之和降序。并列按文档、起始行和块 ID。每文档最多 2 块，总计最多 12 块。关闭共享时不得由展开接口带回共享材料。

## 可复现实库样本

配置 WUMODE_TEST_POSTGRES 指向空的隔离测试库，运行 `go test ./cmd/core -count=1 -run '^TestOwnerSessions$' -v`。在 idea metadata 下，context compiler linked revisions 从无关联开始，验证 5 条关联、长文本截断、4+1 翻页、版本 1 与 2 的 AI 记录差异、归档、撤回与另项目隔离。相邻样本验证只读者写入拒绝、受限引用不可见、替代及撤回原话。旧客户端仍可忽略附加字段，回退到原 context 与授权的手工查询。
