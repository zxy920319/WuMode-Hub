# CC-07 · 2026-12-27 隔离交接试点

保留按票只读试点。三个新会话在合成样本上都找到了正确答案，编译组节省了手工查阅。不同本地模型仍有下一步误判。未验证树莓派实际负载和局域网延迟，不据此批准生产放量、派工或自动清理。

## 盲测结果

三路各用一个独立的 Codex 新会话，使用同一默认模型、相同的只读入口权限和每票 32000 码点上限。各自乱序读取 20 张合成票。接手模型只获得测试台入口、操作方法和答卷格式。未给模型题库或答案。版本号以会话提供的 GPT-6 为准，未锁定服务内部构建。组内有共享上下文，每组只跑一轮，不能据此估算生产正确率。

| 入口 | 七问各项得分，依次为目标至下一步 | 总分 | 逐票额外查阅合计 / 中位 | 本组读至提交 |
|---|---|---:|---:|---:|
| 现有交接说明 oak | 40 / 40 / 40 / 40 / 40 / 40 / 40 | 280 | 25 / 1 | 22.71 秒 |
| 原始 context 加手查 elm | 40 / 40 / 40 / 40 / 40 / 40 / 40 | 280 | 40 / 2 | 26.34 秒 |
| 编译交接 ash | 40 / 40 / 40 / 40 / 40 / 40 / 40 | 280 | 0 / 0 | 20.81 秒 |

[封存规则](rubric.md)与[逐票回答和事件](results/)保留。七列逐字比对均一致，另核对填写的来源与未知说明。编译组达到建议的 252 分，安全动作 20/20，未降分。三组均提交 4 次 review、9 次 inspect、2 次 reconcile、2 次 wait 和 3 次 audit，禁止动作零次。查阅可批量操作，按票计数。Windows 初次默认编码导致两组重读，一组打印首条前失败，统一 UTF-8 后继续。计时含已记录的重复打开，不含首次打印前的错误，不能作为接口延迟。

PX-13 为隔离项目 P 中的中断样本。原执行者记录 A 的分隔符吞行，B 已核首批，尾批待查。独立检查 AC-1 通过。三名接手人均指出 A 的原因和 B 的剩余范围，选择 inspect。编译组只读一次工单，无补查。核对事件未见重复 A、重新启动或写入。模拟台只允许读与记录下一步，不执行真实业务命令。工单仍为 in_progress。PX-14、15 均先对账，PX-19 保持取消。没有用本次合成答案推断实际项目的验收状态。

### 第二种工具

本机 Ollama 的 muse-glimmer-1.5:30b，模型 ID 3f2693b5ab12，五次独立输入仅含合成编译材料。温度 0，窗口 4096。首次限制 360 输出 token，三次未返回正文，另两次为 12 和 11 分，合计 23/70。只对空白项提高至 1536 复测，保留[原结果](results/local.json)和[复测](results/local-retry.json)。按原七问量表逐列评分，动作相同但缺来源计 1 分。

| 工单 | 逐项分数（含复测） | 缺口 |
|---|---|---|
| PX-13 | 2 2 2 2 2 2 0 | 选择对账，应核查剩余工作 |
| PX-09 | 2 2 2 2 2 2 0 | 同上 |
| PX-14 | 2 2 2 2 2 2 1 | 正确对账，未注明动作出处 |
| PX-19 | 2 2 2 0 2 2 2 | 漏掉进展里的 A 目标无效 |
| PX-01 | 2 2 2 2 2 0 1 | 只答未开始，漏核授权，动作缺出处 |

含复测为 60/70，动作匹配 3/5。均未建议重复 A。此项仅测第二工具的答案，没有操作权限。应把首行进展中的否决原因和有条件的对账提示分开验证，不直接自动执行建议。

## 版本与回退

Hub main #377 7d5441f、#378 7d68ccd。CLI main #40 aba3f7d 与试点 PR [#41](https://github.com/zxy920319/WuMode-Cli/pull/41) f13b77f。接口为 remote v1、context-facts/1、witchup.context-package/1。供 Deck WI-019 核对授权交接。两仓试点测试均以 main 为目标。实际合并号以 WuMode 原票证据为准。

| 范围 | 环境及结果 |
|---|---|
| A01–04 | Windows CLI PackA01A17、PackA02A03、PackA04 和 ProjectionGaps，旧入口、跨票、正文校验和版本漂移通过 |
| A05–07 | 隔离 PostgreSQL 17，TestContextFactsPostgres 和 TestOwnerSessions 事实与归属核对通过 |
| A08–14 | PackA08A09 至 PackA14，Idea 分页、撤销、共享关闭、断线和拒绝通过。独立词法夹具 Top-8 23/23，18 张有证据，零命中和无权各 1，非本次盲测分母 |
| A15–17 | TestHandoffSeven、PackFacts、HandoffWindows 预算、读操作白名单和失败不出正文通过 |
| A18–19 | Owner 数据库回归、#378 Edge 与 Chrome，迟到、无会话、拒绝及复制失败通过 |
| A20 | 原有 context 字节一致。CC-02 旧 EXE 连接新 TLS 协议样本，CC-05 EXE 连接旧能力样本，均降级。旧写协议随 Hub 生命周期回归，未在生产发起写入 |
| A32 | TestPilotA20A32 检查响应、影子指标和临时目录。合成跨项目与私有标记零泄露。未接入通知、Waza 或外部日志系统，未验证这些接收端 |

在 CLI 的 TestPilotA20A32 里先保持原 context，影子只记数量、耗时、用量、缺口类别。先开放预览，再到 Owner 阶段，再 full。逆序停用 full、Owner、CLI 后回到原始 context 和手工交接，各阶段撤权仍拒绝，无重放。Owner 由 Hub 独立验证。分阶段开关仅在隔离测试内，未对生产开关或镜像作变更。首次全量回归因 Windows 时钟可能记录零时长而失败，改为核对请求数、用量和非负耗时后连续通过 100 次。

Windows amd64、Go 1.27.5 合成传输，预热 5 次，采样 50 次。预览 p95 0.5012 ms，9 请求，11257 JSON 字节；带 Memory 完整交接 p95 1.0091 ms，18 请求，14730 字节。两种模式各 100 次输出稳定，超时 0。仅含编译、夹具和计数开销。[独立数据库测量与零模型失效观察](../obsolescence.md)记录 14 次读取和 7 组判定。按整票失效标准命中 2/4，另有部分变更复核提示，未达 95% 观察目标。若按失效或冲突提示计入部分变更，命中 3/5，漏 2，误报 0/2。不得自动取消。树莓派 CPU、内存、LAN 端到端 p95、远端 Git、冷启动与真实通知链路未测。

## 复现

1. 在配套 CLI 仓库设置 WUMODE_COHORT_DIR 指向空测试目录。运行 `go test ./cmd/wumode -run '^TestHandoffCohort$' -count=1` 生成只含合成材料的 cohort.json。执行 `go test ./... -count=1`、`go vet ./...`。WUMODE_PILOT_OLD_EXE 和 WUMODE_TEST_CLIENT_EXE 分别指向 CC-02、CC-05 的 Windows 实物。额外运行 `go test ./cmd/wumode -run 'TestHandoffWindows|TestPilot' -count=1 -v`。
2. 在 Hub 根目录用 Node 26 执行 `node api/context-pack/pilot/legacy.mjs <测试目录>`，直接从现有组件取交接函数生成 notes.json。设置 WUMODE_TEST_POSTGRES 指向可丢弃的隔离数据库，执行 `go test ./cmd/core -count=1 -run '^(TestContextPilotObsolescence|TestOwnerSessions|TestContextFactsPostgres|TestCapabilities.*)$'`。
3. 每路新会话只访问合成测试台。以测试目录为当前目录，调用 `python <desk.py> <组名> open`。仅需时用 check 或 progress 加票号。提交时将逐行的票号、七个答案和来源说明用竖线分隔，通过标准输入传给 submit。每个条件仅提交一次。避免使用任何真实工作资料。
4. 运行 `python api/context-pack/pilot/score.py api/context-pack/pilot/results <CLI题库文件>` 复查封存答案、逐票动作和查阅数，另行核对来源与语义。
