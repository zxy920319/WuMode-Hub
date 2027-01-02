# Memory 目录来源与读取（Hub #710）

## 隔离运行

使用独立 PostgreSQL 数据库和临时目录。迁移至 00129 后仅配置 WUMODE_MEMORY_DIR 为 Hub 主机的绝对目录，清除 Memory Git 目录、仓库号和分支设置。不要指向生产目录。目录标识由工作区和配置路径确定，换根目录会产生独立来源。

合法空库包含 data/、内容为 projects: [] 的 registry/projects.yaml 和内容为 spaces: [] 的 registry/spaces.yaml。服务不会自动创建缺失目录。已有项目的 registry 条目需要已登记的 project_id 和 slug，data/projects/<slug>/project.md 使用现有项目元数据。该目录下的普通 UTF-8 笔记可直接写 Markdown。共享文档保留 scope、space_id 和显式 ID。详见 internal/adapters/postgres/memory_directory_test.go 中两个项目的夹具。

启动、每 30 秒和 /core memory-sync 使用同一条扫描路径。/core memory-rebuild 强制重建。输入上限 32 MiB、65536 个文件。忽略点文件、波浪号前缀、index.md 和非输入文件。禁止链接。文件摘要覆盖原始字节，版本覆盖排序后的相对路径和摘要，包括两份 registry。普通笔记按项目和路径定位，编辑和行号变化保留 ID，移动后按新位置判权。显式 ID 所属项目必须匹配路径。

/core memory-status 返回 source、directory_id 和 index。比较 index.Target、Active、Generation、Status、Reason。扫描异常时保留上次快照供恢复，禁止旧结果继续召回。手动 memory-sync 查看相对路径和修复提示。恢复挂载、修正归属或消除重复 ID 后重新扫描。回退前保全文件和数据库，使用隔离演练前的数据库备份。存在目录来源或归档映射时禁止直接降级。

## CLI 与 Session F

项目 memory work 的 capabilities 返回 Source=directory、DirectoryID、IndexState 和 Writable。就绪时还返回 Version 和 Snapshot。Write 表示调用方业务权限，Writable 表示当前调用通道能否提交文件操作，读取通道不授写权。

设备继续使用原有 Memory 凭据和项目授权。浏览器继续使用当前 Owner 会话的项目读取许可。列表、检索、引用和原文共用可见集。目录响应省略 commit 和远端链接，version 仅用于相等比较，snapshot 用于后续关联读取。下面的值仅供演示。

    {
      "source": "directory",
      "version": "dir:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
      "snapshot": "01234567-89ab-4cde-8123-456789abcdef",
      "index_state": "ready",
      "document_id": "reference:shared",
      "origin": {"scope":"space","space_id":"team"},
      "path": "data/spaces/team/shared.md",
      "title": "Shared",
      "markdown": "---\n…\n---\n# Shared\n"
    }

- CLI 用 GET /api/memory/v1/documents/{编码后的文档ID}?project_id={项目UUID}&snapshot={快照UUID}。上例原文头部已缩写。
- 浏览器先用 Action=library 取得 snapshot 和授权节点，再用 Action=document、Project、Document、Snapshot 取得 markdown。Action=search 返回 hits。引用示例为 [memory:reference:shared@dir:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef]。
- 索引不可用且已知普通笔记 ID 时，可显式指定 snapshot=source（浏览器 Snapshot=source）。响应含 version、path、markdown、document_id、source 和 index_state=bypassed。服务重新解析当前目录、校验项目归属并复查授权。共享、受管、跨项目和无法验证的文档不走这个入口。
- 设备授权失效返回 401，浏览器关闭项目读取返回 403，文档不可见返回 404，快照已切换返回 409，索引落后返回 503 和 WuMode-Memory-State=index_lag。禁止使用历史响应填补失效的内容。

## 验证

WUMODE_TEST_POSTGRES 只指向可丢弃的临时数据库。运行 go test ./internal/adapters/memorydir ./internal/adapters/postgres ./cmd/core -run 'Directory|Memory|Charter' -count=1。TestDirectoryMemoryOwner 清空 PATH，验证启动、外部修改、轮询处理、重启和撤销。TestDirectoryPublication 对比重建前后的原文、章节、检索、权限和引用，覆盖掉盘和非法输入。这里没有生产切换或前端验收。

## 目录编辑与中断恢复（Hub #711）

Agent 使用 manage 的 memory_read（只读）和 memory_work（写）。Project 来自已认证的请求，Task 中不传 Project。Owner 走现有 Memory 工作接口和项目许可。个人笔记仍在个人接口处理。授权不因读取预览而改变。项目写入需业务授权、写权限、Decision=explicit 和唯一 RequestID。不要在另一个项目重放回执。

| Action | 输入 | 结果 |
| --- | --- | --- |
| file_list | Offset 为 25 的倍数，可指定 Shared | Documents、Total、DirectoryID、Snapshot、Version |
| file_read | Origin 为文档 ID，可指定 Shared、Version 和 CitedSnapshot | Markdown、Document 和当前 Snapshot。传入 CitedSnapshot 时 Current 指示引用是否仍对应当前快照 |
| file_create / file_save | Path、Body、Version | 分别要求目标不存在、已存在 |
| file_move | Path、Destination、Version | 同项目内移动或重命名，禁止覆盖 |
| file_delete | Path、Version | 有其他 Markdown 链接指向时拒绝 |
| file_rescan | 无路径 | 重新扫描和发布 |
| receipt | Receipt 为原 RequestID | 只读查询原操作结果 |

Path 和 Destination 相对于当前项目目录。列表里的 path 含 data/projects/ 和项目 slug，提交时去掉这两层前缀及 slug。普通编辑仅处理不带元数据的 Markdown 笔记。登记、成员关系、架构、复盘摘录和经验须用专用操作。受管经验传入 Version 和业务 Revision，历史回查使用不可编辑的已发布修订记录。外部改动的经验未匹配最新受管原文前不会进入授权视图。

    {"Action":"file_save","Path":"设计/入口.md","Body":"# 入口\n新内容","Version":"dir:<读取版本>","Decision":"explicit","RequestID":"<新 UUID>"}

- 成功时返回 RequestID、Operation、Path、Version 和 Status=searchable。Version 是本次落盘版本，后续读取应检查当前版本。
- HTTP 409 的示例为 {"code":"conflict","current_version":"dir:<当前版本>"}。保留本地草稿，重新读取并比较内容。修改请求后使用新 RequestID。原请求送达不明时先查 receipt，按原键、原内容重试。
- pending_files 表示已记录操作，文件尚待对账。saved_pending_index 表示已落盘，暂不可检索。两者都不使用旧快照。重启、轮询或手动重扫按前后摘要补完。conflict 表示现场偏离预期，保留冲突文件及同目录 .wumode- 暂存件。管理员核对后恢复预期或目标内容再扫描，禁止直接删除暂存件。
- 设备失效返回 401，业务权限不足或只读通道写入返回 403。停止显示已撤权的内容。
- 引用采用 citation.document_id、chunk_id、heading_path、start_line、end_line、snapshot、version。在当前授权下用 file_read 定位原文。Current=false 时明确标出原引用版本已变化。

Hub 在同一工作区串行写入，先暂存并校验整个候选库，记录操作后再逐文件替换。多文件操作在完成前禁止发布中间结果。外部编辑器不参与锁，检测和系统替换之间仍存在竞争窗口。新文件使用同目录硬链接避免覆盖已存在的目标，需要文件系统支持硬链接。目录写入不提供外部编辑器事务或自建版本库。
