# 读取项目协作指南

在当前设备和项目上查询 `projects.foundations` 能力。有 `read` 权限时，把 `{"kind":"foundations"}` 交给 `wumode --project <UUID> manage`。可选 `object_id` 指定一份本项目已发布的 Spec。仅在当前工单或项目规则明确引用该 Spec 时使用。可选 `ticket_id` 指定同项目的工单以比较目标。请求不带写入键、正文或版本。此接口不认领、不确认、不写入，也不依赖仓库绑定。

## 正文与来源

项目描述来自项目当前版本，使用 `project_revision` 定位，不是正式规则。`sources` 仅列已发布的 Instructions、已采用的本地和继承宪章版本以及明确选择的 Spec。每项含类型、来源项目、文档 ID、发布修订和 SHA-256。宪章另带采用版本。跨项目只读当前项目采用的确切版本。不得用来源项目最新内容替换。按需经原有授权路径核对原文。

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
