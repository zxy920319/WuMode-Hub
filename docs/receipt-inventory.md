# 项目回执只读盘点

在授权的 PostgreSQL 只读连接中，从仓库根目录用 psql 运行。替换两个 UUID。项目已归档时也可查询。建议先在隔离副本评估耗时，查询需要扫描本项目的回执与快照。

```sql
BEGIN READ ONLY;
SET LOCAL statement_timeout = '30s';
SET LOCAL wumode.workspace = '<workspace UUID>';
SET LOCAL wumode.project = '<project UUID>';
\i deploy/receipt-inventory.sql
ROLLBACK;
```

- 按 ticket_id 找 current_definition 为真的行。edit 表示 BoardEdits 认可的编辑回执和快照，transfer 表示转入定义，capture 和 import 表示原始来源。没有可确认来源时标为 unresolved。按 task_version 取最新，遇到并列保留所有候选。版本号与票据行版本含义不同。
- edit_audit 保留历史编辑链。claim_guard 标明编辑快照仍关联进行中卡片的人工状态，影响认领判断。排序还需保留 board_positions、导入顺序和创建时间。父子关系还依赖 legacy_ticket_links。
- idempotency 表示 ExecuteOnce 仍依赖该回执进行同键重放或冲突检测。未关联当前票据的回执也可能包含重开确认、原响应或移交前的审计依据。jobs 与 attempts 分别统计 outbox_jobs 和 calendar_delivery_attempts。
- 本报告不提供删除候选。即使投递数为零、项目归档或多年未编辑，也保留回执及关联记录。报告省略正文、请求键与响应，按项目权限保管结果。

在一次性 PostgreSQL 上设置 WUMODE_TEST_POSTGRES 后运行 `go test -count=1 -run TestReceiptInventory ./internal/adapters/postgres`。查询前需在当前事务设置 `wumode.workspace` 和 `wumode.project`。测试通过项目归档标志模拟归档和恢复，比较定义、排序、回执关联、同键响应与投递数量。它不验证冷存储介质恢复或外部提供方实际投递。
