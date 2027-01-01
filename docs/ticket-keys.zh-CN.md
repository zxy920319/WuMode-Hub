# 项目级 Ticket Key

创建项目时的 `source` 写入 `projects.project_key`，工作区内唯一。沿用 Go Board 的 `%s-%03d` 规则。前缀由 2 至 16 位大写字母或数字组成，首位为字母。项目名、分类、分组、任务类型和归档状态均不影响编号。项目键为 HUB 时，第一张票是 HUB-001，第 1000 张是 HUB-1000。子任务和父任务共享序列。

## 修改已有项目编号

在「项目与文档」选择项目，修改「项目编号」后点击「保存项目」。页面自动转为大写，其他项目（含已归档项目）正在使用的编号不可用。修改从保存成功后生效。例如最后一张票是 HOME-128，改为 HQ 后，新票从 HQ-129 开始。HOME-128 的旧链接和搜索继续有效。改回 HOME 也会延续当前项目的序号。若导入或转移的票已占用新前缀下更大的序号，计数器会前进到该序号，以免重复。

无界面端使用具有 `project:manage` 权限的 `manage` 请求。在原有 `edit_project` 的项目 UUID、请求 UUID、版本、名称和描述之外，传入大写的 `source` 即可修改前缀。省略或留空将保留原值。保存后通过 `history` 回读 `project.key`。升级时先执行 00051 完成原编号登记，再执行 00053 并启用新版服务。降级 00053 保留当前前缀、历史编号和计数。

## 查询和兼容

- 看板搜索完整编号可跨当前筛选定位。复制链接生成 `#board?project=<项目 UUID>&ticket=HUB-001`。详情 `GET /app/board/<项目 UUID>/HUB-001` 也接受 UUID。快速创建及完整创建沿用 HTTP 204，响应头 `WuMode-Ticket-Key` 返回编号；升级期间也写旧的 `WuMode-Ticket-Key`。
- 已绑定设备在原项目使用新版 CLI，沿用相同设备及项目参数。给 `history`、`context` 或 `evidence` 传入 `{"ticket_key":"HUB-001"}`。查询忽略大小写，禁止同时传入 UUID。未找到返回 404。未准备执行的任务先查 history，context 仍遵守原有准备条件。
- `overview` 用 `ProjectKey` 标识项目，保留仓库绑定和规则依据。普通查询不加载项目票号表或近期交付记录。按票号读取 `context` 即可取得本票的 `ticket_id`、`ticket_key` 和相关票号 `related_ticket_keys`。编号位于快照外，保留原始摘要、版本及证据。
- `manage` 的 task 成功和重放返回 `ticket_id` 与 `ticket_key`。写操作和关联字段使用 UUID。需要项目历史时，`history` 的 tasks 提供 key、parent_key 和 dependency_keys。需要交付记录时显式读取 `business workspace.changes`。
- `ticket_work` 插入成功后在同一事务内对项目计数行执行原子 upsert，再写入不可变的 `ticket_numbers`。重复插入未命中不会发号。项目和编号有组合唯一约束。转移时保留原编号与来源占用，在目标项目登记该编号，冲突时整个事务失败。查询只解析当前项目中的实际票据。取消、归档及清理记录都不回收编号。

## 上线前预览

在已迁至 00050 的 PostgreSQL 17 上，用现有受保护连接运行下列命令。脚本提取 00051 的同一条规划查询，仅使用只读可重复读事务。

```sh
node scripts/ticket-key-preview.mjs | psql -X -v ON_ERROR_STOP=1
```

合法编号使用正整数，至少三位，超过三位后没有多余前导零。项目内重复时按创建时间和 UUID 排序，首张保留，其余计入 conflicts。历史前缀不同的合法编号保留并单列 other_prefix。缺失、无效和重复项从当前前缀的历史最大合法序号之后顺序补齐，保留空洞。时间优先取创建记录，其次取历史创建时间、首次注册审计和最早快照，均缺失则排在最后按 UUID 排序。核对 missing_time 和异常数量后再切换。首次导入在写入工作表前复用同一规划。重复执行 Goose Up 或重做播种都不会覆盖已分配编号。

## 备份、验证与恢复

1. 按 [Pi 发布说明](../deploy/pi/README.md) 冻结所有写入，重跑预览。在加密存储创建独立备份。标准 public schema 使用整库导出，避免单独导出 public 后与空库原有 schema 冲突。在受保护环境指定 PGDATABASE 和全新绝对路径 DUMP。用 [workspace-transfer.sh](../deploy/pi/workspace-transfer.sh) 核对摘要和清单。

   ```sh
   umask 077
   test ! -e "$DUMP" && pg_dump --format=custom --no-owner --no-acl -f "$DUMP" "$PGDATABASE"
   sha256sum "$DUMP"
   sh deploy/pi/workspace-transfer.sh preview "$DUMP"
   ```

   按 [恢复手册](../deploy/pi/RECOVERY.md) 保留对应版本、配置和文件。
2. 先用 import 将可信备份还原到隔离的 wumode_review 数据库，验证历史表行数与摘要。只在已授权的目标环境中执行 `docker compose run --rm --no-deps core migrate`。迁移事务锁定 ticket_work，现有执行、评论、依赖、父子关系和历史快照均不改写。
3. 下列查询应无结果。将实际编号与预览样例比对，复核原表摘要，再验证按 UUID 与编号查询返回同一任务。后续备份必须包含 ticket_numbers 和 ticket_counters。

```sql
SELECT w.project_id,w.id FROM ticket_work w
LEFT JOIN ticket_numbers n ON (n.workspace_id,n.project_id,n.ticket_id)=(w.workspace_id,w.project_id,w.id)
WHERE n.ticket_id IS NULL;
SELECT n.project_id FROM ticket_numbers n JOIN projects p ON p.id=n.project_id
LEFT JOIN ticket_counters c ON c.project_id=p.id
WHERE split_part(n.ticket_key,'-',1)=p.project_key
GROUP BY n.project_id,c.last_number
HAVING c.last_number IS NULL OR c.last_number<max(split_part(n.ticket_key,'-',2)::numeric);
```

4. 迁移失败时事务自动回滚。已有编号时禁止直接 Down。尚未开放写入或对外发号时可恢复迁移前备份和对应旧版本，再核对摘要。已发号后保留新表与触发器，冻结写入并优先前向修复，不能用旧备份覆盖新任务或回退计数。
