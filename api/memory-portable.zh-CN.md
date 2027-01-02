# Markdown 原件往返（Session F 接口样例）

Owner 使用 POST /owner/personal-memory 和已有项目授权。设备使用现有 memory_read、memory_work 和业务授权。操作前用 capabilities 或 file_list 取当前 Version。以下 Project 和 RequestID 需替换为实际 UUID，Version 与 Preview 原样传回。Data 为标准 Base64 的文件字节，客户端使用下载文件名保存，不执行 Markdown 或打开外链。

## 导出

- 单份原件请求 {"Project":"…","Action":"file_export","Version":"…","Path":"笔记/一.md"}。也可改用 Origin 指定 file_list 返回的可见文档 ID，包括获准的受管原件。共享文档需 Shared=true 和现行来源权限。成功返回 Filename、Data、Version 和摘要（按路径请求时在 Items 中）。
- 多选请求 {"Project":"…","Action":"file_export","Version":"…","Paths":["笔记/一.md","附件/a.png"]}。不传 Paths 时导出本项目全部可携带普通笔记和允许的附件，返回 knowledge.zip。选择部分文件时不会自动扩大导出范围。业务修订、注册表、个人和共享目录不混入 ZIP。
- 个人原文请求 {"Action":"personal_markdown","Entries":[{"ID":"…","Revision":1}]}，返回 Filename 和 Markdown。仍可单独使用 export 导出个人包和经验包。内容下载不包含权限、审计或恢复状态，系统恢复使用离线备份。

## 预览与导回

    {"Action":"file_preview","Project":"…","Version":"…","Files":[{"Path":"笔记/一.md","Data":"IyBB"}]}

Files 可传多个单文件，也可只传一个 .zip。示例字节是井号、空格和字母 A。返回 Version、Preview 和 Items，每项有 Path、SHA256、Size、Status 和 Missing。Status 取 new、identical、conflict、rejected。Missing 只表示存在未能在本次范围内解析的相对引用，不揭示其他对象。不会下载外链。代码块内的链接不计入提示。

    {"Action":"file_import","Project":"…","Version":"…","Files":[{"Path":"笔记/一.md","Data":"IyBB"}],"Preview":"…","Decision":"explicit","RequestID":"…","Choices":{"笔记/一.md":{"Action":"save_as","Destination":"笔记/二.md"}}}

默认仅新增，相同和冲突跳过。可逐项 skip 或另存到同类型空路径。替换冲突项需 Owner 对相应路径选择 replace 并传 Confirm=true。拒绝项必须跳过或移除后重新预览。另存不改写正文中的链接。提交时重新核对授权、来源版本与内容摘要。Written 是写入数量，unchanged 为全部跳过。沿用 pending_files、saved_pending_index、searchable、conflict 和 receipt。断线用原请求重试，409 重新预览，403 停止展示，503 等待索引就绪。禁止用新请求覆盖冲突。

## 边界与验收

- 每次最多 64 项（含 ZIP 目录项），单项 512 KiB，原件总计 1 MiB，ZIP 输入最多 1088 KiB，Owner 请求体上限 2 MiB。按项限流解压，拒绝异常归档、链接、越界、保留路径、大小写及 Unicode 规范化重名。超限分批。附件纳入目录 32 MiB 总预算和版本，不进入全文检索。
- 原件使用项目相对路径。接收 UTF-8 的普通 .md，保留自定义 front matter 和原始换行。受管头部不能借导入发布或替换。附件限 Owner 的项目路径下 png、jpg、jpeg、webp、gif、pdf、txt、csv、bin。用户应只在此范围放置可下载的项目资料。
- 临时 PostgreSQL 运行 TestDirectoryPortable、TestPortableReject、TestDirectoryMemoryOwner、TestDirectoryKitOffline、TestMemoryWork。覆盖双工作区、中文空格与嵌套同名、附件字节、撤销、候选、遗忘、过期预览和中断前、中、后重启。无界面结果与实际桌面和手机往返分别验收。
