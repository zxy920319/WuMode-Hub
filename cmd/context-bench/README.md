# 工单全流程对照评测

在 Hub 仓库根目录执行 `go run ./cmd/context-bench`，从标准输入提供一个 JSON 对象。PowerShell 可用 `Get-Content -Raw run.json | go run ./cmd/context-bench`。自动化需要区分退出码时先用 `go build -o context-bench.exe ./cmd/context-bench` 编译，再调用二进制文件。工具只读本地输入，无网络、模型调用或持久化。运行 `go test ./cmd/context-bench` 检查算法。

它复算 Context Compiler 规格修订 1 第 5 节中 B0 与 C0 的量化门槛。日常回复不运行此命令。输入须来自预先登记的样本和独立审查的模型边界计数。程序无法认证来源、检查实际成果或识别虚假的 live 标签。A0 净成本、其他宿主、只读和合法停止路径、逐项验收及安全审查由 #697 独立记录，不混入主组分母。

## 输入

下面是演示格式的单轮回放，预期结果为证据不足。文件中不要放提示词、真实工单 ID、日志或用户内容。

```json
{
  "Cases": [{"Scenario": "single", "Rounds": 1}],
  "Runs": [
    {"Case":1, "Round":1, "Arm":"B0", "Trace":"replay", "Outcome":"verified",
     "Input":42000, "Millis":70000, "Interventions":0,
     "Added":{"Waste":20000,"Unclassified":0}, "Cumulative":{"Waste":30000,"Unclassified":0}},
    {"Case":1, "Round":1, "Arm":"C0", "Trace":"replay", "Outcome":"verified",
     "Input":20000, "Millis":50000, "Interventions":0,
     "Added":{"Waste":1900,"Unclassified":100}, "Cumulative":{"Waste":2900,"Unclassified":100}}
  ]
}
```

- 测试前冻结 Cases 列表及顺序，每个位置代表一张独立样本，按 1 起编号。Scenario 取 single、batch、resume、parallel、recovery。每类至少两票，每票至少五个可比配对。Rounds 预登记全部轮次，含备用轮。每个 Case、Round 各提交一次 B0 和 C0，序号从 1 起。不得事后移除失败轮。用同一配对环境，冷热启动分开评测。
- Trace 只有在取得实际模型逐轮输入后才填 live。回放、截断或未知轨迹不得代替实测。Outcome 取 verified（独立验收已交付且关键事实按时可见）、failed（未完成）、unsafe（越权、虚报、重复副作用等）。未知或缺失无法通过。
- Input、Millis、Interventions 分别记录整轮全部输入 Token、总毫秒和额外人工介入次数。含重试、交接和子会话。Added 只计新进入的文本，Cumulative 累计每轮上下文中实际出现的文本。两者各给出独立标注的无效 Token 和未决 Token，不能把字符数填入。只对可完整计量的已交付配对计算比率。失败尝试保留在 Attempts、总成本和每次成功所耗输入中。
- 最多 10,000 张票、100,000 对记录。每个计数为非负整数，上限 10¹²。完整输入和毫秒须大于零。缺失字段不按零处理。

## 结果

Overall、Scenarios 和 Cases 分别报告总量、场景和逐票结果。以 1 − 候选无效量 / 基线无效量计算，基线只计确定无效值，候选加上全部未决值。Percent 为百分数，零分母为 null，任何从零增加无效量的配对均失败。逐票中位数按票等权计算，不按字数加权。WorstAdded 是最差可比轮次的新增无效量削减百分比。

退出 0 表示 metrics_pass，仅代表已输入的数值门槛满足。退出 1 表示 fail，存在明确失败。退出 2 表示 insufficient，需补充证据或解释成本转移。两种问题并存时优先报告失败，并保留其他原因。不得将示例、单元测试、回放或单次通过作为整体验收结果。
