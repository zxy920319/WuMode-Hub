# Owner 交接预览

在工单的「活动与执行」或控制中心展开工单，选择「交接预览」。原会话已结束、设备离线或没有关联会话时仍可按票查看。在「来源与证据」查看当前状态、自报进展、验证结果和历史记录。逐条展开的来源可用于核对版本。合并、交付、部署各自缺少记录时显示未知。

「仅复制票号指引」先核对权限、票据、所选会话和内容版本，再把界面列出的原文写入剪贴板。指引仅含项目、票号、用途及按自身权限读取当前 context 的提示。复制成功只表示写入剪贴板。关联会话中的手动交接使用同一份票号指引。访问受限或会话不可用时保留原剪贴板内容。

## Owner API

`POST /app/board/context-preview` 沿用 Owner 浏览器会话、同源、CSRF 检查和项目可见性。只接受不超过 4096 字节的单个 JSON 对象，禁止自报授权、重复键及其他字段。仅 Project、Ticket 必填。Session 可省略，提供时必须关联当前项目和票。Purpose 默认为 handoff，也支持 resume、review、recovery。BudgetUnits 默认为 32000，范围 512 至 128000 个 Unicode 码点。

```json
{"Project":"00000000-0000-4000-8000-000000000001","Ticket":"00000000-0000-4000-8000-000000000002","Purpose":"handoff"}
```

返回 `Cache-Control: no-store`。preview 与 pointer 分别使用 [v1 协议](v1.md) 的 JSON 输出，另附 generated_at、unknown 和 session_availability。会话状态为 none、multiple、linked、ended 或 unavailable。linked 不能证明本机可恢复。Owner 使用当前 Hub 票面、适用要求引用、所选票据可见的事实和证据。未读取本机现场或 Memory，要求仅列引用，因此 preview 始终为 partial 并受 preview_only、no_egress 和 requires_fresh_context 限制。未产生正式快照的临时摘要以 `preview:` 起始，不可用于任何生命周期写入。

两次独立的只读事务核对版本与内容，变化时整组重试一次。401 或 403 清空预览并停止复制。404 保留目标不可用语义。409 表示来源变化，应刷新。422 表示预算或编译限制，不返回截断正文。503 表示暂不可用。不缓存内容，不调用模型或工具，不记录交接回执。

## 验证与回退

- 指定隔离测试库 WUMODE_TEST_POSTGRES，运行 `go test ./cmd/core -count=1 -run '^(TestContextFactsPostgres|TestOwnerSessions)$'`。同一合成样本经授权的 remote context-facts 与 Owner API 比较 facts_revision、每个 facts/ 块及完整引用。另测手动完结、矛盾证据、快速记录无快照、多会话、转交、迟到的旧报告及访问拒绝。
- 运行 `npm run build -w @wumode/web` 后，在 Windows Edge 或 Linux Chrome 运行 `npm run test:home -w @wumode/web`。可用 WUMODE_PREVIEW_TEST=1 单跑控制中心与交接预览。WUMODE_DETAIL_TEST 分别设为 mobile、desktop 验证无会话的票面入口和旧服务响应。这些浏览器测试使用隔离路由、合成票和受控剪贴板。
- 回退时停用预览入口和 Owner 路由。预览和手动交接共同停用，终端打开与复制命令独立运行。权限拒绝始终停止读取，不通过旧接口重试。
