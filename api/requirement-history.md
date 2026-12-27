# 查询要求变更

新建 Ticket 或确认需求修订后，先用原来已授权的设备和项目运行 `wumode --project <项目 UUID> requirements <票 UUID>`。先核对显式关系，再按稳定 ID、共同 Spec 和同名候选复核其余票。旧 Hub 没有 `status.context.requirement_protocol = 1` 时，结果为 unknown。不能据此判定没有关系或取消原票。

## 读取

设备使用 read 权限调用 `manage`，kind 为 `requirement_view`，object_id 为原票 UUID。返回 row_version 和 context，包含下列字段。

| 字段 | 含义 |
| --- | --- |
| effective | 沿仍有效的完整替代或重复关系找到的当前票。原票仍未取消时，需单独决定是否取消。 |
| history | 与当前关系链有关的历次决定，含双方版本、Spec 发布版、范围、来源、理由、操作者与时间。Original 指向 Successor。 |
| review | 部分覆盖、票据或 Spec 版本变化等需要复核的关系 ID。部分覆盖保留原票，由人核对未覆盖部分。 |
| tickets、candidates | 当前项目的相关票、版本和候选依据。候选不会改变要求或状态。 |
| blockers | 执行、归属、交付、祖先、下游依赖等。写入时重新核对。 |

A 由 B 替代、B 又由 C 完整替代时，查询 A 可找到 C。若 C 的依据发生变化，查询会标记待复核，避免把旧决定延伸到新版本。撤回不会擦除原决定。

## 记录决定

以下均使用原有 `manage` 的 plan:write 权限。object_id、row_version 必须对应当前原票，request_id 用于幂等。source 指明已确认决定及版本或原件，summary 说明理由。示例均为虚构标识。

```json
{
  "kind": "requirement_link",
  "object_id": "11111111-1111-4111-8111-111111111111",
  "row_version": 2,
  "request_id": "22222222-2222-4222-8222-222222222222",
  "source": "Spec DEMO 第 4 版",
  "summary": "新流程只替代旧票的登录步骤",
  "task": {
    "successor": "33333333-3333-4333-8333-333333333333",
    "successor_version": 5,
    "relation": "supersedes",
    "coverage": "partial",
    "scope": "登录步骤，保留原导出要求"
  }
}
```

- `requirement_link` 可使用 supersedes 或 duplicates，覆盖范围为 full 或 partial。只记录关系。拒绝自引用、跨项目、环路及重复的完整后继。
- 获得明确授权后，才可用 `requirement_retire` 和 `task={"link":"<关系 ID>","confirm":true}` 通过原生命周期取消整票。本人授权的来源与理由要写清。服务端记录代理转述，不能替代本人验收。不会接管执行、删除数据或标为完成。
- 关联错误时用 `requirement_withdraw` 和 `task={"link":"<关系 ID>"}`。若原票此前由该关系取消，另经明确授权用 `requirement_restore` 和相同的 link、confirm 为 true 恢复到待办。版本变动或有其他影响时先回读，不能强行复原。
- 每次重新读取要求和 Ticket，版本冲突后对比差异，写入送达不明先对账并沿用原键。交付物替代沿用交付记录。跨项目长期决定按 Memory 原规则记录理由与原件链接。
