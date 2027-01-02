# Memory 目录来源与读取（Hub #710）

## 隔离运行

使用独立 PostgreSQL 数据库和临时目录。迁移至 00128 后仅配置 WUMODE_MEMORY_DIR 为 Hub 主机的绝对目录，清除 Memory Git 目录、仓库号和分支设置。不要指向生产目录。目录标识由工作区和配置路径确定，换根目录会产生独立来源。

合法空库包含 data/、内容为 projects: [] 的 registry/projects.yaml 和内容为 spaces: [] 的 registry/spaces.yaml。服务不会自动创建缺失目录。已有项目的 registry 条目需要已登记的 project_id 和 slug，data/projects/<slug>/project.md 使用现有项目元数据。该目录下的普通 UTF-8 笔记可直接写 Markdown。共享文档保留 scope、space_id 和显式 ID。详见 internal/adapters/postgres/memory_directory_test.go 中两个项目的夹具。

启动、每 30 秒和 /core memory-sync 使用同一条扫描路径。/core memory-rebuild 强制重建。输入上限 32 MiB、65536 个文件。忽略点文件、波浪号前缀、index.md 和非输入文件。禁止链接。文件摘要覆盖原始字节，版本覆盖排序后的相对路径和摘要，包括两份 registry。普通笔记按项目和路径定位，编辑和行号变化保留 ID，移动后按新位置判权。显式 ID 所属项目必须匹配路径。

/core memory-status 返回 source、directory_id 和 index。比较 index.Target、Active、Generation、Status、Reason。扫描异常时保留上次快照供恢复，禁止旧结果继续召回。手动 memory-sync 查看相对路径和修复提示。恢复挂载、修正归属或消除重复 ID 后重新扫描。回退前保全文件和数据库，使用隔离演练前的数据库备份。存在目录来源或归档映射时禁止直接降级。

## CLI 与 Session F

项目 memory work 的 capabilities 返回 Source=directory、DirectoryID、IndexState 和 Writable=false。就绪时还返回 Version 和 Snapshot。Write 表示调用方业务权限，本阶段目录尚未开放写入。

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
