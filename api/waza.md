# Waza 提示词

Hub 的 Waza 菜单和看板入口打开 `#waza`。工作区共用提示词，独立于 Ideas。网页使用已登录的 Owner 会话。无界面设备沿用工作区业务授权，单独的项目权限不能读取招式。

通过 Owner 会话向 `POST /app/board/waza` 发送 JSON，带同源 Origin 和有效的 X-CSRF-Token。无界面调用使用同一接口。未登录返回 401，CSRF 无效返回 403。

- `{"kind":"list","query":"","offset":0}` 返回按最近更新排序的数组，每页最多 25 条，含 id、version、title、body。query 按标题或正文子串搜索。
- `{"kind":"save","id":"<UUID>","request_id":"<UUID>","version":0,"title":"评审","body":"检查边界条件"}` 新建提示词。编辑时用当前版本。标题不超过 160 字符，正文不超过 32000 字符，均不能为空。
- `{"kind":"delete","id":"<UUID>","request_id":"<UUID>","version":1}` 按版本删除，无法撤销。

写成功返回 `{"ok":true}`，用 list 回读。每次新操作使用独立请求 UUID，送达未知时原样重发。409 表示版本或请求键冲突，先重新查询再处理差异。

升级前备份数据库，执行迁移 70 后更新 Hub。回退应用时保留新表，降级迁移会删除提示词，须先导出并核实备份。

## 组合技 Combo

同一接口和 Owner 权限。迁移 71 增加组合与步骤表，回滚此迁移会删除组合和排序，保留原始招式。先备份再升级。

- `{"kind":"choices"}` 获取可选招式的 id 和 title。`{"kind":"get","id":"<招式 UUID>"}` 返回最新正文的 JSON 字符串，供展开与单条复制。
- `{"kind":"list","combo":true,"query":"","offset":0}` 按组合标题查询，返回 id、title、version 和按保存顺序排列的 steps（招式 UUID 数组）。
- `{"kind":"save","combo":true,"id":"<组合 UUID>","request_id":"<请求 UUID>","version":0,"title":"设计","steps":["<招式 UUID>"]}` 新建组合。编辑带当前版本，一次提交完整顺序，至少保留一步。版本过期或引用失效返回 409。
- 删除组合使用 delete 并带 combo=true，保留招式。删除仍被引用的招式返回 422，请先从相关组合移除。

## 本机单招同步 v1

先在已绑定项目检查 capabilities 的 `waza.sync`。用同一设备及项目向 `wumode manage` 输入下列 JSON，替换为 status 返回的当前工作区。Owner 可向上述网页接口提交相同的 task 内容。

```json
{"kind":"waza","task":{"kind":"sync","sync":{"workspace_id":"11111111-1111-4111-8111-111111111111"}}}
```

响应 context（网页直接返回对象）含 schema=1、workspace_id、snapshot、items、next。按 UUID 升序每页最多 25 条。每条含 id、version、revision、title、body 和 effect（未绑定为 null）。搜索用标题或正文，复制只取原始 body，不剪裁或附加标签。读取不创建命令回执，不记录响应正文。

- next 非空时把其原值作为 sync.after，并附上本轮首个 snapshot 作为 sync.snapshot。409 表示清单已变化，丢弃暂存页并从头重读。网络中断可以重试同一页。每页重新校验授权。
- 新一轮从首页开始，可在各页 sync.known 传最多 1024 对已缓存的 ID 到 revision 字符串的映射。相同版本仅返回元数据，title、body 均为 null，复用该条本机内容。缺少缓存就去掉对应键重读。未提交的键照常返回完整正文。revision 是不透明字符串，不用于编辑。
- 仅在 next 为 null 且所有页版本、工作区一致后原子替换。完整 ID 集之外的旧条目视为删除。401、403、撤权、切工作区均立即清除正文和候选。禁止将用户提交发回接口。仅允许内存缓存。
- 无新迁移。升级后从空清单开始。回退到不提供 waza.sync 的服务时停用同步并清除缓存，原 list/get 和网页复制不受影响。
