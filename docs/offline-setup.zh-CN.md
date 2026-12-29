# 离线初始化一个新的 Docker 实例

使用 ZIP 时先读[安装与维护指南](install-guide.zh-CN.md)。本页主要说明底层初始化命令。通过 `--restore` 创建的副本保留 Workspace，卷名和 Compose 项目标识改用 instance.json 内的 Storage。原安装没有该字段，继续用 Workspace。不要手工互换两个实例的目录与卷。

适用于 #470。此工具准备数据库、附件持久卷、设备密钥、工作区和首个 Owner。它结束时数据库已停止，没有监听端口。浏览器认证、证书、服务启动和真实 AI 接入要分别验证。现有 Pi 实例继续沿用原部署配置，不要对现有数据目录执行首次安装。

新安装的专用附件卷为 `wumode-<Workspace>-files`，由安装程序初始化卷标。重启只检查已有卷，不重建缺失数据。工作区所有者可在「服务与连接」中测试并切换服务器授权目录。已有 NAS 继续沿用原配置。切换后请核对备份位置，详见 [文件存储与恢复](../api/filestore.md)。

## 输入和输出

|项目|来源与用途|
|---|---|
|安装目录|选择由本人控制、支持硬链接的本机空目录，例如 NTFS 或 ext4。后续只使用原目录。不要放在代码仓库、共享盘或自动同步目录。|
|镜像|本机 Docker 的 Linux 引擎须已加载可信的 Core 镜像和 postgres:17-alpine。首次指定 WUMODE_INSTALL_IMAGE，重跑固定使用记录的两个镜像 ID。安装器不下载镜像。|
|访问端口|默认检查回环地址的 9443，也可首次设置 WUMODE_INSTALL_PORT。预检不占用端口，服务启动时仍须重新检查。两个安装变量均兼容 WITCHUP_ 前缀，优先使用 WUMODE_。|
|首次口令|使用受保护的标准输入传入单行 UTF-8，至少 15 个字符，至多 1024 字节。口令不放在参数、环境变量或安装目录中。已注册时无需重复提供，不会重设口令。|
|自动生成|instance.json 保存新工作区标识、端口、镜像 ID。安装器以此派生 Docker 卷名，不需要手填内部 ID。设备密钥由独立的 Linux 卷保管。|
|后续设置|HTTPS、访问方式、语言、时区、项目、Memory 和可选集成由后续步骤管理。旧版 Core 的变量仍保持原语义，安装器不会从当前开发环境继承数据库或凭据。|

## Windows 本机

先在本机创建空目录。下面的 PowerShell 7 示例假定安装器已在当前目录，镜像已从可信发行包加载。将示例标签换成本机核对过的版本。输入时使用遮蔽提示。不要启用命令跟踪或保存明文脚本记录。

```powershell
$dir = Join-Path $HOME 'WuModeLocal'
New-Item -ItemType Directory -Path $dir -ErrorAction Stop | Out-Null
$env:WUMODE_INSTALL_IMAGE = 'wumode:example'
$env:WUMODE_INSTALL_PORT = '9443'
Read-Host '设置首个 Owner 口令' -MaskInput | .\wumode-setup.exe $dir
```

再次核对已注册实例时执行 `.\wumode-setup.exe $dir`。首次未输入口令而停在注册前时，用原目录重新执行输入口令的那一行。Linux 上使用同一工具的 Linux 构建，通过受保护的管道输入。不要将口令写入命令历史。

## 检查和恢复

- 先确认 Docker 使用本机 Linux 容器上下文，未设置 DOCKER_HOST。无法访问引擎时确认 Docker Desktop 已启动、当前用户有权运行 Docker 且允许该安装程序访问引擎。不要开启远端 Docker 端口。
- 首次准备中的标识保存在 initializing.json。卷完成核对后才发布 instance.json。中断后保留目录原状，停止该实例仍在运行的初始化容器，再用原镜像、原目录重试。没有安装记录的非空目录会被拒绝。
- 数据卷和密钥卷均带 wumode.install 标签，卷名取 wumode-工作区标识-db 和 wumode-工作区标识-keys。socket 卷仅在本机进程之间共享 Unix 套接字，可以重建。缺少原始数据卷或密钥卷时先恢复配套的受保护备份。不得删除安装记录、换空卷或重新生成密钥来消除报错。
- PostgreSQL 17 使用数据卷内的 cluster 子目录、peer 认证和禁用 TCP 的独立容器。迁移与注册都以 UID 65534 的受限角色运行。keys 卷内 device 目录权限为 0700，两个独立的 32 字节密钥各为 0400，所有者为 UID 65534。运行期只读挂载，禁止导出到日志。
- 正常输出显示 storage 为 verified、migrations 为 applied、owner 为 enrolled。ready 和 business 保持 not_checked。后续启动须分别验证 HTTPS 就绪、Owner 能登录、创建首个项目及读回任务。不要把本步骤当成安装包、完整服务或跨设备验收。
- 此命令仅用于同版初装和重试，不执行升级、密钥轮换、覆盖恢复或卸载。发生卷错配时保留现场，用有记录的同一实例备份恢复。

## 首次登录与设置

在包含迁移 00103 的版本，登录后点“工作区设置”，或打开 `/app/#projects`。首次进入空工作区时会展开设置。可直接创建通用项目，不要求绑定 GitHub、AI 或其他集成。可分别保存工作区显示名称、界面默认语言和新日程时区。已有事项的时区保持不变。浏览器中已有的语言选择优先。更改语言后用页面提供的按钮重新载入。

“暂时关闭”保留本标签页当前登录会话的草稿，重新展开可继续。退出登录会清理草稿。先完成登录，再从“管理访问权限和可选设备”核对身份、设备和配对。此处显示实际认证方式，不能通过设置修改服务器的登录策略或代替本人批准。创建成功后可直接进入看板和日历。

无界面客户端使用同一 HTTPS 来源和 Owner 会话。以受保护方式登录，保留会话 Cookie。读 `GET /owner/sessions` 取得 csrf，写入时提供匹配的 Origin、X-CSRF-Token 及 application/json，不把身份材料放入脚本、日志或共享示例。

- `GET /owner/setup` 返回 authentication、has_projects 和 preferences。未设置时版本为 0。对 `POST /owner/setup` 只发送 preferences 中的四个字段，例如 `{"name":"Studio","zone":"Asia/Shanghai","language":"zh","version":0}`。名称 1–100 字符，语言 en 或 zh，时区填 IANA 名称或 UTC。成功返回 204，再读确认版本。拒绝未知字段。
- `POST /app/board/workspace` 沿用创建项目协议，发送 Action 为 project、Project 为新 UUID、Name 为项目名、Key 为大写编号、Version 为 0、Kind 为 general。成功返回 204。通过 `GET /app/board` 回读 ID。结果未知时保留同一 UUID 和原内容重试。
- 400 检查字段和时区，401 或 403 检查登录、来源与防伪令牌，409 重新读取版本或检查项目编号冲突，503 检查数据库和迁移。升级前备份。存在设置时迁移拒绝回退到 00102，请在隔离环境恢复匹配的备份。

## 开发者复验

用 `go build -trimpath -o wumode-setup.exe ./cmd/wumode-setup` 构建 Windows 工具。运行 `go test ./cmd/wumode-setup` 检查参数、端口占用、目录和状态恢复。设置 WUMODE_TEST_SETUP_IMAGE 为本机已构建的可信 Core 标签，再执行 `go test -count=1 -v ./cmd/wumode-setup`，启用本机 Docker 集成演练。测试需要回环端口 39471 空闲，使用随机测试口令和全新卷，结束时只删除本次生成且标签匹配的测试卷。
