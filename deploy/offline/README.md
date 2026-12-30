# WuMode 本机 Docker 离线候选包

同一架构的 ZIP 适用于经典 Docker 镜像库和 Docker Desktop 的 containerd 镜像库。打包时从 Docker 导出的无标签归档逐一核对配置、层、架构及 OCI 描述符，写入完整的 `index.json`。包清单的 `ImageManifests` 将配置摘要对应到清单摘要。安装器只接受 Docker 实际返回且架构一致的一整组受核对摘要，重跑沿用实例记录的身份。缺少映射或映射不完整时拒绝安装。遇到镜像身份不符时保留原实例、卷、ZIP 和日志，核对版本及架构。不要关闭校验、切换 Docker 存储或把新包强套到旧实例。

在 Linux 上构建时可以保留严格的 `umask 0077`。构建器只在临时 Docker 上下文中将前端目录设为 `0755`、静态文件和公共 CA 证书包设为 `0644`，供镜像内的非特权用户读取。不要改动宿主机权限、私钥或数据卷。可在仓库根目录用 `python3 -B -m unittest discover -s deploy/offline -p test_build.py` 验证。

## 合并两次构建的校验清单

在仓库根目录用 Python 3.11 或更高版本运行以下命令。两个输入目录分别保留同一提交的基础版和消息版构建输出，包含各自的 SHA256SUMS 和两份原始 ZIP。输出文件必须尚不存在。

```sh
python -B deploy/offline/preflight.py "$(git rev-parse HEAD)" ./base ./messages ./SHA256SUMS.txt
python -B -m unittest discover -s deploy/offline -p 'test_preflight.py'
```

工具离线读取四个 ZIP，核对完整提交、架构、服务选择、包内文件摘要、同架构核心与安装器，以及原始构建清单。任一检查失败即停止。仅使用可信构建的输入。生成清单后仍须单独验证安装、签名、扫描报告和公开下载。

## 私有服务器与可选消息

本机模式默认只绑定 127.0.0.1。私服模式仅在明确指定地址时启用。按对应发行版的 install.md 核对同版外部脚本和 ZIP，使用独立空目录。已安装的实例请保持原包、目录、端口、IP 和服务选择。私服仅接受服务器已有的 RFC1918 IPv4 或 tailscale0 上的 100.64.0.0/10 地址。先核对防火墙与 Docker 转发配置，不允许公网访问。Tailscale 仅提供私网连接，Hub 仍需登录及设备授权。

解压后将已验证的脚本放在套件目录旁边。以下示例中 kit 表示套件目录，instance 表示独立数据目录，ip 表示绑定地址。默认端口为 9443，首次可用 WUMODE_INSTALL_PORT 指定。

```bash
bash setup-server.sh "$kit" "$instance" "$ip"
```

选通知时使用文件名以 `-messages.zip` 结尾的套件。在上述命令后加 `--notifications`，或在电脑本机入口加 `-Notifications`。额外的 Messenger 与 MQTT 只监听容器网络命名空间内的回环地址。无需宿主机安装 Python 或 OpenSSL。消息保存在 messages 卷，另有 message-keys、message-config 和 broker-keys 三个受保护卷。保留数据卸载时四者都保留，恢复时与原有六个卷、实例目录配套还原。不能只替换其中一个。不要将密钥放到聊天或日志。没有外部投递目标，消息仅供 Hub 内部读取。

私服指令检查实例和服务健康、TLS、数据库隔离、Memory 写入状态和索引，再输出结果。不可用时根据错误中的服务名检查原卷、空间、端口与证书日期。Hub 自签叶证书有效期三个月，内部 MQTT 证书一年，未提供自动续期。使用原包的 `wumode-setup --down`、`--up`、`--check-local` 或 `--uninstall-keep-data` 加实例路径操作，私服会沿用原 IP。自检时 system_trust 仅代表当前机器。本人在另一台电脑独立核对指纹与信任后再登录。

构建消息版时，按 messaging.py 的 BROKER、BASE 映射拉取对应摘要，在下文构建命令后加 `--messenger <WuMode-Messenger 仓库路径>`。构建仅从指定提交导出 Dockerfile、requirements.txt、messenger 目录。镜像构建需联网安装容器内依赖。普通版不依赖该仓库。两个版本分别输出到不同的新目录。

## 本机模式

仅供独立新实例试用。需要本机 Linux 容器引擎、Docker CLI 和 Compose v2 或更高版本。安装机无需源码、GitHub 帐号、Go、Node 或联网拉镜像。请在有权限使用 Docker 的本地用户下运行，切勿连接已有 Hub 或使用其他实例的卷。用 `docker version --format '{{.Server.Os}}/{{.Server.Arch}}'` 选择 linux/amd64 或 linux/arm64。Windows x64 使用包中的 exe，Linux 使用同架构二进制。不要设置 DOCKER_HOST、DOCKER_DEFAULT_PLATFORM 或指向远端的上下文。

|目标|准备条件|验证范围|
|---|---|---|
|本机 Windows x64|Docker Desktop 的 Linux 容器、本机 Docker 权限、PowerShell 7、Edge、私有 NTFS 目录|参考环境 Engine 29.10.2、Compose 5.8.1、Edge 159。登录、建项、建任务和保留数据重装已测。系统信任和本人配对另验。|
|本机 Linux|匹配 CPU 的 Linux 引擎、Compose v2 或更新版、Bash、私有目录|ZIP 含 Linux 启动器。Windows 上的 Linux 容器和 ARM64 模拟均不能证明原生 Linux 启动器已实测。|
|私有服务器|Linux AMD64 或 ARM64、受控局域网或已登录的 tailscale0、Bash、Docker Engine 与 Compose v2+|按上方脚本指定本机私有地址。Linux AMD64 隔离网络已测，树莓派、移动端和真实 Tailnet 另验。|

首次选择和 Docker 服务端架构匹配的 ZIP。启动器、镜像和清单必须来自同一个包。这个版本使用 PostgreSQL 17 Alpine，具体数据库迁移以包内 manifest.json 的 Migrations 为准，含首次设置、备份恢复和脱敏诊断。早期安装器没有这些命令。升级请保留原包，将新包单独解压。

- **存储**　用 `docker system df` 和宿主机磁盘工具检查余量。除 ZIP 和解压目录外，分别预留两套镜像、数据库原卷与恢复副本、增长空间和独立备份。数据库转储限制见后文。不要把密码或密钥放在同步盘。
- **网络**　默认只用 127.0.0.1 的 TCP 9443，无需公网域名、端口映射到路由器或远程 Docker。该端口已用时，在首次安装或新目录恢复前用 PowerShell 设置 `$env:WUMODE_INSTALL_PORT='19443'`，Bash 用 `export WUMODE_INSTALL_PORT=19443`。安装后改端口需备份并恢复到新目录。
- **账号与费用**　通用项目可离线使用。AI 需要客户端、模型服务和本人授权，代码托管另行配置。本地 Git Memory 已内置，按项目权限启用。事先核对 Docker 使用许可、模型用量、远程网络套餐、域名证书、存储和备份成本。本机安装不会替用户订阅服务。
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

首次安装会创建独立的 memory 卷，Core 使用内置 Git，按项目 UUID 登记，不自动授予设备权限或开启自动采集。登录后选择项目，允许当前会话访问记忆，保存带来源的项目经验。换会话后重新允许读取，核对正文与来源。保留数据重装沿用同一卷。若存储不可用，保留原目录及匹配的六个卷，检查磁盘、memory 卷标识和 UID 65534 的写入权限。可在运行中的 Core 内执行 `/core memory-status`，核对 Local.GitHead、Local.Head 和 Index.Active 一致，Pending 为空。冻结或分叉时先排查原因，切勿重建仓库或强制覆盖。请将经验库与数据库、密钥、证书和实例目录一同备份。

### 服务器重启后

使用本版套件创建私服容器时，数据库和 Core 使用 Docker 的 `unless-stopped` 重启策略。请在服务器上确认 Docker 随系统启动，数据盘在 Docker 前挂载，原私网地址仍可用。套件不会修改宿主机的启动服务、网络或挂载配置。人工停掉的容器不会自行恢复。旧套件已有的容器沿用原策略，重复检查运行中的服务不会更改策略。

Docker 重启容器时不等待数据库就绪。私服 Core 会在异常退出后重试。本机回环安装沿用原策略，Core 最多重试五次。执行 `wumode-setup --check-local "$instance"` 确认实际健康和访问范围。若地址、磁盘或卷未就绪，先用原套件 `--down` 停服，恢复原挂载和地址后再 `--up`。缺少原始数据卷时请从配套备份恢复，不要创建同名空卷。检查登录、任务和经验提交后再恢复使用。

遇到 `unsafe device keys` 时，先停止重试并核对原实例及密钥卷。设备密钥目录应归 UID 65534 所有，权限为 0700。两个密钥文件应是同一 UID 所有的 0400 普通文件，各 32 字节且无额外硬链接。不要打印密钥内容、替换单个文件或重新初始化。若无法确认原件完整性，先按匹配的备份恢复。安装器不会自动修改已有密钥权限。

## Windows 本机连接检查和保留数据卸载

在原包目录中运行以下命令，$instance 指向首次安装使用的目录。检查不会登录、修改系统信任或申请授权。

```powershell
.\wumode-setup.exe --check-local $instance
```

确认 origin 是预期的 127.0.0.1 地址、database_network 为 none，并对照安装时保留的证书 SHA-256。system_trust 反映当前操作系统对实例证书的校验结果，与浏览器和 CLI 是否已配对分别检查。为 false 时，先由本人核对证书和到期日期，再按设备政策处理信任或使用受信的独立实例。不要关闭验证。检查失败时停止本机实例，核对 Docker 端口、系统时钟和实例目录，保留原始卷。

确认信任后，在 Windows 上用浏览器登录，创建一个项目。在允许操作的本地目录中用 `wumode connect https://127.0.0.1:9443` 发起连接，将地址替换为上面的 origin。当前 Windows 客户端首次配对使用系统信任。仅在本人发起、指纹完全一致且接受页面列出的授权范围时批准。核对 `wumode projects --access` 的来源及项目，按结果选择设备和项目运行 status。AI 只在获准的本机代码目录执行，勿向 Core 容器挂载整个用户目录或 Docker 套接字。另行核对 Agent 工具、模型调用费用和数据发送范围。此检查不代表 AI 已授权。

保留数据卸载时运行 `.\wumode-setup.exe --uninstall-keep-data $instance`。仅移除本实例 Compose 服务和网络，保留基础版六个外部卷（消息版另有四个）、原安装目录和已导入镜像。授权不会因此撤销。如要撤销设备，先在访问管理中完成并核实。重装保持原版 ZIP、原目录和消息选项。消息版将下面的 `--offline` 改为 `--offline-messaging`。本机基础版依次执行 `.\wumode-setup.exe --offline $instance`、`.\wumode-setup.exe --up $instance` 和上述检查。核对证书、项目、任务和已有设备的实际授权。保留卷不能替代备份，也不能防止重置 Docker Desktop 导致的数据丢失。

## 停止、卸载与清除数据

|目的|操作|结果|
|---|---|---|
|临时停用|原套件执行 `--down`，传实例目录|移除该实例的容器和网络。再次使用时执行 `--up`。|
|结束试用，保留资料|执行 `--uninstall-keep-data`，传实例目录|在停止前后核对所属数据卷。出现异常就保留现场。保存原目录和同版 ZIP 后可以移除解压出的工具文件。|
|永久清除|先完成保留数据卸载，再由实例所有者单独确认|安装器没有自动清除数据的命令。确认前不删除实例目录、数据卷、镜像或备份。|

永久清除会丢失项目、账号、密钥、经验和本机文件。先确认已验证可恢复的备份、已撤销的访问和目标实例，且所有维护进程已停。若实例所在的主机还承载其他工作，先记录其他实例的状态。只有实例所有者明确确认本次清除的范围后，才可在本地 Docker 的卷管理界面逐项核对，再逐个确认删除。

1. 在本机查看原目录的 instance.json。卷名为 `wumode-<存储标识>-<用途>`。存储标识优先取 Storage，未设置或全零时取 Workspace。恢复副本和原机可能有相同 Workspace，不能只按标签删除。
2. 只核对完整名称匹配、标签 `wumode.install` 等于该 Workspace 且没有任何运行或停止容器使用的卷。基础用途是 db、keys、socket、tls、memory、files。消息版另有 messages、message-keys、message-config、broker-keys。标识不符、卷缺失、存在引用或无法核对时立即停止。
3. 不做批量清理。不要清空 Docker、删除共享镜像、NAS 目录或备份。完成后核对目标卷已移除，逐个检查其他实例仍能登录和读回原数据。最后单独处理原实例目录和属于这次安装的设备信任。

## 诊断和证书到期处理

在 ZIP 解压目录执行 `--check-local` 查看本机详情，输出包含地址、端口和证书指纹，请留在本机。需要协助时仅分享以下命令的标准输出，发送前自行核对。程序不读取 Agent 配置，也不会提交报告。

```powershell
.\wumode-setup.exe --diagnose $instance
```

Linux 使用 `./wumode-setup --diagnose "$instance"`。只有 stage 为 ready 且退出码为 0 表示所选监听地址、数据库网络、Memory、证书与匿名拒绝检查通过。此时 system_trust 仍可能为 false，需本人另行核对设备信任。没有 JSON 时先执行 `--verify`，核对解压内容和平台。请勿分享原始日志、环境变量、浏览器会话或 Docker inspect 全量输出。

终端的标准错误会显示固定的修复建议。首次安装发现端口占用时，先确认占用者。未经许可不要停止别的服务。全新目录可另选 WUMODE_INSTALL_PORT，旧实例按原端口恢复。若 Docker 不可用，启动本机 Linux 容器引擎并确认上下文，再重跑诊断。若服务已就绪但系统不信任证书，先和实例所有者核对证书指纹。系统信任取决于实际访问的设备。

|stage|处理方法|
|---|---|
|instance|检查当前包和安装目录是否对应。initializing.json 可在原目录重试初始化。只有 restoring.json 时用新目录重新恢复。|
|docker|启动 Linux 容器引擎，确认 Docker 上下文指向本机，清除远端 DOCKER_HOST 配置。|
|volumes|保留所有卷，检查数据盘和实例记录。缺失时使用已验证的备份。|
|services_or_ports|若已停止，用原包执行 --up。核对端口占用、是否只绑定所选地址、数据库与 Memory 是否就绪。|
|certificate|先校时，检查 local-cert.pem 与卷是否匹配。过期或丢失时按下文更换。|
|https_or_protocol|检查程序与实例版本、HTTPS 就绪和匿名访问拒绝，保留原卷停机排查。|

renew_within_14_days 为 true 时安排更换。当前没有原地自动续期。先冻结写入，确认属于下文支持的基础版后备份，在新目录执行恢复并生成新证书，核对新指纹、登录和业务数据。确认新实例后再由本人按设备政策移除旧证书信任并重做授权。消息版或含外部文件时须先验证完整多卷恢复方案，勿仅复制数据库。支持的实例在证书已过期时仍可停机备份，不要临时绕过 TLS。丢失 Owner 口令时，恢复归档也会保留原口令要求，安装器不能重置口令。

## 本机备份、升级与回退

适用于离线基础包（本机或私服）和可信归档。备份时须使用与源实例镜像匹配的套件。目录和密钥须由当前用户独占。凭据、密钥文件与加密归档分开保管，不放在安装目录或共享盘。首次使用 `--new-backup-key` 创建 32 字节随机密钥，另行离线托管。丢失密钥无法恢复。原 Owner 口令仍需单独保存。

先按前文校验 ZIP 并安装。备份时用原包 `--down` 停止写入，确认没有其他进程操作该实例，再在支持备份且与源实例匹配的包目录执行下列命令。每次备份和恢复用新路径。安装目录、归档与密钥所在文件系统需支持硬链接。Windows 在仅本人可访问的目录使用 **cmd.exe** 的二进制重定向，避免文本转换。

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

每步确认退出码为 0 再继续。归档保存与数据库一致的本地 Memory 提交和历史，包含数据库内的任务、文档、内嵌附件、成果及 Owner 密码哈希，采用 AES-256-GCM。备份只在内存处理，限制为 128 MiB（数据库转储和 Memory 的 main 分支可达历史合计），超限或存在外部文件记录会拒绝。状态返回已认证的快照时间和是否超过 24 小时。未管理计划任务，外部调度状态需在系统中核实。定期人工演练实际恢复，单靠文件认证不能证明可登录。

恢复到空目录和新卷，按目标版本执行迁移，拒绝更高版本数据库。需要时在恢复前设 WUMODE_INSTALL_PORT。重新核验证书，用原口令登录，核对业务数据，设备需重新授权。旧会话、授权、日历订阅和旧设备密钥不可沿用。未完成的目录会保留 restoring.json，不能直接启动或复用，保留现场，用新目录重试。原目录及卷保持独立。升级也采用上述流程，验证期间冻结写入，回退先停新实例再用原包与原目录启动。新实例已有写入时先另行备份并对账。勿同时运行两个副本。

本机与私有服务器间迁移时，将加密归档和密钥分开传输。恢复到私网地址须显式设置目标机的 WUMODE_SERVER_IP（局域网或 Tailscale 的本机 IPv4）并改用 --restore-private，默认 --restore 只监听回环。按目标机器架构选择新版套件。副本保留 Workspace，但 Docker 项目和卷使用新 Storage 标识。旧版无 Memory 的数据库升级时初始化新库。当前仅支持基础版，含独立消息数据或外部文件的实例会拒绝备份。不得用此命令替代包含这些卷的完整备份。

## 维护者复现

在独立干净的源码检出中准备 Python 3.11+、项目要求的 Node 和 Go、本地 Docker 和双架构模拟能力。按 build.py 的 PG 和 GIT 映射分别运行 `docker pull --platform linux/<arch> <映射中的完整镜像引用>`，再运行 `python deploy/offline/build.py <仓库外新目录>`。只有生成 SHA256SUMS 后才可试用。开发数据库 Compose 不能代替本包。仅在 AMD64 实验机模拟 ARM64 时显式设置 DOCKER_DEFAULT_PLATFORM=linux/arm64 并单列结果。候选包未签名，公开分发前另行核对镜像及依赖许可、源码义务与发布授权。

## 工作区附件

新安装自动创建独立的 files 卷。保持默认设置即可使用，不需要 NAS。文件保存在 Hub 主机上。预备自定义目录或 NAS 时，只给服务账号授权专用目录，并在实际存储上创建 .wumode-volume，内容为各自唯一的随机标识。不要在挂载点下方的本地目录写卷标。

在执行 --up 的进程中设置 WUMODE_FILE_CUSTOM 和 WUMODE_FILE_CUSTOM_VOLUME，分别指定本机绝对目录与预期标识。已挂载 NAS 使用 WUMODE_FILE_NAS 和 WUMODE_FILE_NAS_VOLUME。每次启动都应提供相同映射。容器内目录分别为 /mnt/custom 和 /mnt/nas。请确保 UID 65534 能读写。网络凭据由主机的挂载服务保管，不能写进路径或命令。已有其他部署继续沿用原有目录或受保护的 WebDAV 配置。

在「工作区设置 → 服务与连接 → 文件存储」测试读写，再按版本总量预留空间并选择「复制并切换」。所有项目暂缓上传，任务仍可编辑。中断后先刷新生效位置，仍在旧位置时可重新测试和切换。系统会复用校验一致的副本，保留原件。不要手动清空任何目录。备份时暂停写入，将生效卷、实例目录、配置映射和数据库一起保存，恢复到隔离环境并逐版本比对。切换后同步调整备份任务。
