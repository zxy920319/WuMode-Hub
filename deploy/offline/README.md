# WuMode 本机 Docker 离线候选包

## 先选安装路径

仅供独立新实例试用。需要本机 Linux 容器引擎、Docker CLI 和 Compose v2 或更高版本。安装机无需源码、GitHub 帐号、Go、Node 或联网拉镜像。请在有权限使用 Docker 的本地用户下运行，切勿连接已有 Hub 或使用其他实例的卷。用 `docker version --format '{{.Server.Os}}/{{.Server.Arch}}'` 选择 linux/amd64 或 linux/arm64。Windows x64 使用包中的 exe，Linux 使用同架构二进制。不要设置 DOCKER_HOST、DOCKER_DEFAULT_PLATFORM 或指向远端的上下文。

|目标|准备条件|验证范围|
|---|---|---|
|本机 Windows x64|Docker Desktop 的 Linux 容器、本机 Docker 权限、PowerShell 7、Edge、私有 NTFS 目录|参考环境 Engine 29.10.2、Compose 5.8.1、Edge 159。登录、建项、建任务和保留数据重装已测。系统信任和本人配对另验。|
|本机 Linux|匹配 CPU 的 Linux 引擎、Compose v2 或更新版、Bash、私有目录|ZIP 含 Linux 启动器。Windows 上的 Linux 容器和 ARM64 模拟均不能证明原生 Linux 启动器已实测。|
|私有服务器|独立 ARM64 Linux、受控网络、私有 DNS、匹配域名的 TLS、持久存储和备份|本 ZIP 仅监听本机。Tailscale 服务器用独立的 Pi 配置。普通局域网入口及跨设备验收待验证。|

首次选择和 Docker 服务端架构匹配的 ZIP。启动器、镜像和清单必须来自同一个包。这个版本使用 PostgreSQL 17.12 Alpine、数据库迁移 00103，含首次设置、备份恢复和脱敏诊断。早期安装器没有这些命令。升级请保留原包，将新包单独解压。

- **存储**　用 `docker system df` 和宿主机磁盘工具检查余量。除 ZIP 和解压目录外，分别预留两套镜像、数据库原卷与恢复副本、增长空间和独立备份。数据库转储限制见后文。不要把密码或密钥放在同步盘。
- **网络**　默认只用 127.0.0.1 的 TCP 9443，无需公网域名、端口映射到路由器或远程 Docker。该端口已用时，在首次安装或新目录恢复前用 PowerShell 设置 `$env:WUMODE_INSTALL_PORT='19443'`，Bash 用 `export WUMODE_INSTALL_PORT=19443`。安装后改端口需备份并恢复到新目录。
- **账号与费用**　通用项目可离线使用。AI 需要客户端、模型服务和本人授权，代码托管与 Memory 另行配置。事先核对 Docker 使用许可、模型用量、远程网络套餐、域名证书、存储和备份成本。本机安装不会替用户订阅服务。
- **权限**　只在自己控制的机器上授予 Docker 权限。安装用当前用户访问本地引擎。不要将容器设为特权，也不要把主机用户目录、开发机配置或现用数据卷挂给新实例。

## 校验并启动

1. **执行任何文件前**，从可信交付渠道核对外部 SHA256SUMS。Windows 用 `Get-FileHash -Algorithm SHA256 <ZIP路径>`，Linux 用 `sha256sum -c SHA256SUMS --ignore-missing` 并核对所选文件确实显示 OK。清单不提供签名。解压到独立目录并进入该目录，保留所有文件。manifest.json 列出源码提交、镜像标识、迁移和文件摘要。
2. 在包外创建独立空目录，要求可写且支持硬链接。默认仅监听 https://127.0.0.1:9443 。端口冲突时在首次安装前设置 WUMODE_INSTALL_PORT。密码至少 15 个字符，最多 1024 个 UTF-8 字节，单行，妥善保管。不要把它写到命令行、日志或环境变量。

PowerShell 7，逐步执行，任何一步失败就停下。

```powershell
.\wumode-setup.exe --verify
$instance = (New-Item -ItemType Directory -Path ..\my-hub -ErrorAction Stop).FullName
$credential = [PSCredential]::new('owner', (Read-Host 'Owner password' -AsSecureString))
try { $credential.GetNetworkCredential().Password | .\wumode-setup.exe --offline $instance }
finally { Remove-Variable credential }
.\wumode-setup.exe --up $instance
```

Linux Bash，逐步执行，关闭命令追踪。

```bash
chmod +x ./wumode-setup
./wumode-setup --verify
instance="$PWD/../my-hub"
mkdir -m 700 "$instance"
set +x
IFS= read -rs -p 'Owner password: ' pass
printf '%s\n' "$pass" | ./wumode-setup --offline "$instance"
unset pass
./wumode-setup --up "$instance"
```

3. 安装器从 images.tar 加载固定的 PostgreSQL 17 Alpine 和内含迁移与 PWA 的 Core。数据库仅有 Unix socket。首次生成仅适用于 127.0.0.1 的三个月自签名证书。私钥位于专用 Docker 卷。安装目录的 local-cert.pem 是公证书。用只信任该文件的客户端检查 /api/v1/health/ready，核对证书和到期日期，再访问 /owner/ 登录并打开 /app/。系统和浏览器不会自动信任证书，遇到警告时先解决信任问题，不跳过验证。未提供自动续期。健康检查不能证明 Agent 已配对。
4. 停止用相同程序和目录，把 --up 换为 --down。此操作保留外部卷。重新启动用 --up。初始化中断时保留同一目录、端口、卷和原包，再执行 --offline。已有 Owner 不会被重置。不要用新版本包覆盖旧实例。丢失文件时按原摘要重新解压并使用原实例目录。若 Compose 失败，检查 Docker Desktop、端口、磁盘、证书以及项目 wumode-<标识>-local 的状态。标识使用 instance.json 中的 Storage，缺省时用 Workspace。不要清空卷。安装目录本身无法替代数据库和密钥备份。

登录后选“工作区设置”或访问 /app/#projects。新工作区会展开向导。语言、工作区名称和新日程时区可以单独保存。未绑定 AI 或 GitHub 时也可以输入项目名称，核对自动生成的编号，创建通用项目后进入看板或日历。暂时关闭可在同一标签页、同一会话中继续。退出登录会清理草稿。设备接入和授权需由所有者在访问管理中另行操作。

Docker 直接同时重启两个容器时不会等待数据库健康检查。Core 异常退出后最多自动重试五次。若仍未恢复，先核对数据库健康和卷，再使用 --down 与 --up 有序启动。未配置宿主机开机自动启动。

## Windows 本机连接检查和保留数据卸载

在原包目录中运行以下命令，$instance 指向首次安装使用的目录。检查不会登录、修改系统信任或申请授权。

```powershell
.\wumode-setup.exe --check-local $instance
```

确认 origin 是预期的 127.0.0.1 地址、database_network 为 none，并对照安装时保留的证书 SHA-256。system_trust 反映当前操作系统对实例证书的校验结果，与浏览器和 CLI 是否已配对分别检查。为 false 时，先由本人核对证书和到期日期，再按设备政策处理信任或使用受信的独立实例。不要关闭验证。检查失败时停止本机实例，核对 Docker 端口、系统时钟和实例目录，保留原始卷。

确认信任后，在 Windows 上用浏览器登录，创建一个项目。在允许操作的本地目录中用 `wumode connect https://127.0.0.1:9443` 发起连接，将地址替换为上面的 origin。当前 Windows 客户端首次配对使用系统信任。仅在本人发起、指纹完全一致且接受页面列出的授权范围时批准。核对 `wumode projects --access` 的来源及项目，按结果选择设备和项目运行 status。AI 只在获准的本机代码目录执行，勿向 Core 容器挂载整个用户目录或 Docker 套接字。另行核对 Agent 工具、模型调用费用和数据发送范围。此检查不代表 AI 已授权。

保留数据卸载时运行 `.\wumode-setup.exe --uninstall-keep-data $instance`。仅移除本实例 Compose 服务和网络，保留四个外部卷、原安装目录和已导入镜像。授权不会因此撤销。如要撤销设备，先在访问管理中完成并核实。重装使用原版 ZIP 和原目录，依次执行 `.\wumode-setup.exe --offline $instance`、`.\wumode-setup.exe --up $instance` 和上述检查。核对证书、项目、任务和已有设备的实际授权。保留卷不能替代备份，也不能防止重置 Docker Desktop 导致的数据丢失。

## 诊断和证书到期处理

在 ZIP 解压目录执行 `--check-local` 查看本机详情，输出包含地址、端口和证书指纹，请留在本机。需要协助时仅分享以下命令的标准输出，发送前自行核对。程序不读取 Agent 配置，也不会提交报告。

```powershell
.\wumode-setup.exe --diagnose $instance
```

Linux 使用 `./wumode-setup --diagnose "$instance"`。只有 stage 为 ready 且退出码为 0 表示回环端口、数据库网络、证书与匿名拒绝检查通过。此时 system_trust 仍可能为 false，需本人另行核对设备信任。没有 JSON 时先执行 `--verify`，核对解压内容和平台。请勿分享原始日志、环境变量、浏览器会话或 Docker inspect 全量输出。

|stage|处理方法|
|---|---|
|instance|检查当前包和安装目录是否对应。initializing.json 可在原目录重试初始化。只有 restoring.json 时用新目录重新恢复。|
|docker|启动 Linux 容器引擎，确认 Docker 上下文指向本机，清除远端 DOCKER_HOST 配置。|
|volumes|保留所有卷，检查数据盘和实例记录。缺失时使用已验证的备份。|
|services_or_ports|若已停止，用原包执行 --up。核对端口占用、是否只绑定回环和数据库是否就绪。|
|certificate|先校时，检查 local-cert.pem 与卷是否匹配。过期或丢失时按下文更换。|
|https_or_protocol|检查程序与实例版本、HTTPS 就绪和匿名访问拒绝，保留原卷停机排查。|

renew_within_14_days 为 true 时安排更换。当前没有原地自动续期。先冻结写入，按下文备份，在新目录执行恢复并生成新证书，核对新指纹、登录和业务数据。确认新实例后再由本人按设备政策移除旧证书信任并重做授权。已过期时仍可停机备份，不要临时绕过 TLS。丢失 Owner 口令时，恢复归档也会保留原口令要求，安装器不能重置口令。

## 本机备份、升级与回退

只适用于本机离线包、同一 PostgreSQL 17 镜像的源实例及可信归档。目录和密钥须由当前用户独占。凭据、密钥文件与加密归档分开保管，不放在安装目录或共享盘。仅首次使用 `--new-backup-key` 创建 32 字节随机密钥，另行离线托管。丢失密钥无法恢复。原 Owner 口令仍需单独保存。

先按前文校验 ZIP 并安装。备份时用原包 `--down` 停止写入，确认没有其他进程操作该实例，再在新版包目录执行下列命令。每次备份和恢复用新路径。安装目录、归档与密钥所在文件系统需支持硬链接。Windows 在仅本人可访问的目录使用 **cmd.exe** 的二进制重定向，避免文本转换。

```bat
wumode-setup.exe --new-backup-key E:\private\hub.key
wumode-setup.exe --backup ..\my-hub ..\snapshot.wmb < E:\private\hub.key
wumode-setup.exe --backup-status ..\my-hub ..\snapshot.wmb < E:\private\hub.key
mkdir ..\restored
wumode-setup.exe --restore ..\restored ..\snapshot.wmb < E:\private\hub.key
wumode-setup.exe --up ..\restored
wumode-setup.exe --check-local ..\restored
```

Linux 使用私有目录，在 Bash 中执行。

```bash
umask 077
./wumode-setup --new-backup-key /private/key/hub.key
./wumode-setup --backup ../my-hub ../snapshot.wmb < /private/key/hub.key
./wumode-setup --backup-status ../my-hub ../snapshot.wmb < /private/key/hub.key
mkdir ../restored
./wumode-setup --restore ../restored ../snapshot.wmb < /private/key/hub.key
./wumode-setup --up ../restored
./wumode-setup --check-local ../restored
```

每步确认退出码为 0 再继续。归档包含数据库内的任务、文档、内嵌附件、成果及 Owner 密码哈希，采用 AES-256-GCM。备份只在内存处理，限制为 128 MiB 压缩转储，超限或存在外部文件记录会拒绝。状态返回已认证的快照时间和是否超过 24 小时。未管理计划任务，外部调度状态需在系统中核实。定期人工演练实际恢复，单靠文件认证不能证明可登录。

恢复到空目录和新卷，按目标版本执行迁移，拒绝更高版本数据库。需要时在恢复前设 WUMODE_INSTALL_PORT。重新核验证书，用原口令登录，核对业务数据，设备需重新授权。旧会话、授权、日历订阅和旧设备密钥不可沿用。未完成的目录会保留 restoring.json，不能直接启动或复用，保留现场，用新目录重试。原目录及卷保持独立。升级也采用上述流程，验证期间冻结写入，回退先停新实例再用原包与原目录启动。新实例已有写入时先另行备份并对账。勿同时运行两个副本。

## 维护者复现

在独立干净的源码检出中准备 Python 3.11+、项目要求的 Node 和 Go、本地 Docker 和双架构模拟能力。按 build.py 的 PG 映射分别运行 `docker pull --platform linux/<arch> postgres@sha256:<digest>`，再运行 `python deploy/offline/build.py <仓库外新目录>`。只有生成 SHA256SUMS 后才可试用。开发数据库 Compose 不能代替本包。仅在 AMD64 实验机模拟 ARM64 时显式设置 DOCKER_DEFAULT_PLATFORM=linux/arm64 并单列结果。候选包未签名，公开分发前另行核对镜像及依赖许可、源码义务与发布授权。
