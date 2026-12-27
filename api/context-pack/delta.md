# CC-08 · 同一会话中的变化

原会话仍保留已查看的完整交接时，使用 Delta 核对变化。如果上下文已被清除或压缩到无法确认原文仍在，重新读取完整交接。换会话时，只传获准的票号指引，接手人按自己的权限重读。基线不能还原原文或指引，不能代替当前要求。

## 保存和比较

下面使用合成工单 OLD-17 和 Windows PowerShell。把 `$project` 设为测试项目 UUID。若登记的连接要求指定设备，在线命令都在 `--project` 前保留同一个 `--device $device`。示例不依赖 Memory。项目要求共享正文时，按授权启用相应来源。

先在 WuMode-Cli 读取完整交接。普通预览、完整读取和 Delta 都不保存基线。

```powershell
$inputFull = @{ticket_key="OLD-17"; mode="full"; memory="off"}
$view = $inputFull | ConvertTo-Json -Compress | wumode --project $project compile-context | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw "无法读取完整交接" }
$view.payload
```

仅在用户明确把这份结果标为已查看后，复用原请求，附上该结果的 `content_id`。客户端会重新编译并核对版本。保存成功返回 `{"baseline_id":"<UUID>"}`。

```powershell
$save = $inputFull + @{viewed_content_id=$view.content_id}
$record = $save | ConvertTo-Json -Compress | wumode --project $project context-baseline save | ConvertFrom-Json
if ($LASTEXITCODE -ne 0) { throw "未保存基线" }
$record.baseline_id
```

在原会话确认原文还在时，传入 `context_present=true`。同一基线可重复比较。每次先按当前权限重编完整来源，再打开本机清单。内部重读 full 的上限为 128000 个 Unicode 码点。请求中的 `budget_units` 单独计算 Delta 输出，默认 32000。任何一处预算不足都不能截断必需材料。

```powershell
$delta = @{ticket_key="OLD-17"; mode="delta"; memory="off"; baseline_id=$record.baseline_id; context_present=$true}
$change = $delta | ConvertTo-Json -Compress | wumode --project $project compile-context | ConvertFrom-Json
if ($LASTEXITCODE -in 0,7) { $change.payload; $change.missing } else { $change }
```

返回沿用 [Context Pack v1](v1.md)，`mode` 为 `delta`。查看 `status`、`restrictions` 和当前 `sources`。需要按块处理时加 `"format":"json"`。保留验收编号和来源引用，按稳定逻辑键比较。仅票据版本、快照编号或检索顺序变化，不代表每条要求都变了。

| 块状态 | 当前可以判断的事实 | 下一步 |
|---|---|---|
| `added` | 本次新增可见项，实际创建时间可能更早 | 核对当前依据 |
| `changed` | 同一逻辑项内容改变 | 只复核受影响的验收条件和相关证据 |
| `withdrawn` | 当前可见来源明确记录撤回 | 停止沿用原判断，不恢复旧正文 |
| `unknown` | 旧项无法对齐，或检索片段变化且无法确认文档变化 | 重新按当前权限查阅完整交接 |

无法对齐的旧项只给出总体缺口，不披露旧标识或文本。未对齐或选中的 Memory 片段变化会返回 `partial` 和退出码 7。预算、省略、排序或重切块不能证明删除、撤回或需求失效。所有可比内容相同时提示无变化。遇到写入结果不明时，先查原操作回执，不重做。

## 清除与兼容

清除只接收一个基线 UUID。本机离线可用，成功返回 `{"forgotten":true}`。

```powershell
@{baseline_id=$record.baseline_id} | ConvertTo-Json -Compress | wumode context-baseline forget
```

Windows 使用 DPAPI 保护清单，只存随机 ID、时间、绑定摘要、散列键与内容摘要。每票最多保留最近三份，每份七天后不可复用，后续保存时清理过期记录。无法使用保护机制时禁用持久化。回退前可用上述命令按 ID 清除，再改用已支持的完整交接或原有 context。Hub 不新增基线接口、写表、自动确认或派工操作。

| 情形 | 结果与处理 |
|---|---|
| 无权访问当前来源 | `access_denied`，退出 3。停止读取，不换身份重试 |
| 保存时已查看的结果发生变化 | `source_changed`，退出 4。重新查看当前结果，再由用户决定是否保存 |
| 必需内容超预算 | `budget_required`，退出 5。核对所需预算，不推进基线 |
| 未确认原文仍在，或基线缺失、过期、已清除或不匹配 | `baseline_required`，退出 8。重新读取完整交接 |
| 旧客户端不支持 Delta，或旧 Hub 不提供必需事实 | 使用现有授权入口查 context 和证据，标明缺口，不能宣称恢复了完整交接 |

同一基线绑定 Hub 来源、工作区、项目、票、设备、身份、会话、用途、编译器和策略版本，以及 `memory` 与 `include_shared`。一次正常读取或失败请求均不推进基线。清单不包含历史全文，需要逐字比对时须另行按当前权限核对双方原文。

## Deck 兼容复验

仅在隔离环境使用以下样本。下表给出复验步骤和预期，不代表已接入或发布 Deck。

| 样本 | 操作 | 核对 |
|---|---|---|
| WI-020 · A21 | 读取同一基线两次，再改变排序、预算或分块 | 无变化时不报差异，无法比较时只报未知，无伪撤回 |
| WI-020 · A23 | 只修订 AC-1 正文，保持 AC-2 不变 | 指向 AC-1 和当前依据。旧验收不整体作废，无自动 ack |
| WI-021 · A22 | 分别测试撤权、换设备、缺少上下文确认和离线清除 | 拒绝或要求重建，不泄露旧资料。清除后原 ID 不可复用 |
| WI-021 · 失败恢复 | 用过期的已查看内容 ID 保存，或用过小预算比较。恢复读取条件后再用原基线 | 失败不产生新基线，重复读取保留相同变化 |

在 Hub 和 CLI 各自仓库运行 `go test ./internal/core/contextpack -count=1 -run Delta -v`，核对 `TestDeltaA21ToA23`。在 Windows 的 CLI 仓库运行 `go test ./cmd/wumode -count=1 -run 'Delta|Baseline' -v`，核对 `TestContextDeltaWindows`。要验证真实进程退出码，可将 `WUMODE_TEST_CLIENT_EXE` 设为当前构建的测试可执行文件绝对路径。Windows 场景使用临时配置和合成 TLS 服务，跳过项单列。
