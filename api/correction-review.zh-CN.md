# 指定复盘之间的纠正核对

在已获该项目业务读取权限时，向 `workspace.retro_get` 提交 `{"input":{"Corrections":[{"ID":"报告 UUID","Revision":1}]}}`，或用 `wumode review corrections`。只接受 1 至 8 份不同报告的当前修订，旧修订返回冲突，缺少任一目标不返回部分结果。普通 get、审批、原请求键与记录写入协议不变。

结构化报告正文由首行 `wumode-correction/v1`、换行和一个 JSON 对象组成。示例见客户端 `wumode guide corrections`。只记录获准共享的最少材料。Key 是同类问题的稳定标识，Scope 是适用范围，Kind 为 fact、tradeoff、procedure 或 deterministic。Context、Evidence、Counterexample、Expected 均必填。Once 为真时独立标为一次性例外。普通复盘或无法解析的内容仍按独立来源保留。

同一项目中只按三项完全相同的标签提议核对。统计的是报告数，不能证明同一错误独立发生多次。输出仅包含分组、建议路径、报告修订以及关联候选的最新编号、状态和版本。审批或引用不能证明生效。复用原记录的独立验效工单，区分 effective、unchanged、regressed 和 unknown。失效时建议修订或停用，先由本人核对原范围和受影响的记录。此查询不写入任何资料，也不依赖 Memory 已开启。

`TestBusinessAccess` 通过临时 PostgreSQL 核对查重、分组、同键重放、并发版本和独立验效。以 `WUMODE_TEST_FOUNDATIONS=1` 和 `WUMODE_TEST_BUSINESS_EXE` 指向配套测试客户端运行 `TestBusinessSessionCLI` 可验证跨会话读取。
