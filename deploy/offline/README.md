# WuMode 本机 Docker 离线候选包

仅供独立新实例试用。需要本机 Linux 容器引擎、Docker CLI 和 Compose v2 或更高版本。安装机无需源码、GitHub 帐号、Go、Node 或联网拉镜像。请在有权限使用 Docker 的本地用户下运行，切勿连接已有 Hub 或使用其他实例的卷。用 `docker version --format '{{.Server.Os}}/{{.Server.Arch}}'` 选择 linux/amd64 或 linux/arm64。Windows x64 使用包中的 exe，Linux 使用同架构二进制。不要设置 DOCKER_HOST、DOCKER_DEFAULT_PLATFORM 或指向远端的上下文。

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
4. 停止用相同程序和目录，把 --up 换为 --down。此操作保留外部卷。重新启动用 --up。初始化中断时保留同一目录、端口、卷和原包，再执行 --offline。已有 Owner 不会被重置。不要用新版本包覆盖旧实例。丢失文件时按原摘要重新解压并使用原实例目录。若 Compose 失败，检查 Docker Desktop、端口、磁盘、证书以及项目 wumode-<Workspace>-local 的状态。不要清空卷。安装目录本身无法替代数据库和密钥备份。

登录后选“工作区设置”或访问 /app/#projects。新工作区会展开向导。语言、工作区名称和新日程时区可以单独保存。未绑定 AI 或 GitHub 时也可以输入项目名称，核对自动生成的编号，创建通用项目后进入看板或日历。暂时关闭可在同一标签页、同一会话中继续。退出登录会清理草稿。设备接入和授权需由所有者在访问管理中另行操作。

首次安装会创建独立的 memory 卷，Core 使用内置 Git，按项目 UUID 登记，不自动授予设备权限或开启自动采集。登录后选择项目，允许当前会话访问记忆，保存带来源的项目经验。换会话后重新允许读取，核对正文与来源。保留数据重装沿用同一卷。若存储不可用，保留原目录及匹配的五个卷，检查磁盘、memory 卷标识和 UID 65534 的写入权限。可在运行中的 Core 内执行 `/core memory-status`，核对 Local.GitHead、Local.Head 和 Index.Active 一致，Pending 为空。冻结或分叉时先排查原因，切勿重建仓库或强制覆盖。请将经验库与数据库、密钥、证书和实例目录一同备份。

Docker 直接同时重启两个容器时不会等待数据库健康检查。Core 异常退出后最多自动重试五次。若仍未恢复，先核对数据库健康和卷，再使用 --down 与 --up 有序启动。未配置宿主机开机自动启动。

## Windows 本机连接检查和保留数据卸载

在原包目录中运行以下命令，$instance 指向首次安装使用的目录。检查不会登录、修改系统信任或申请授权。

```powershell
.\wumode-setup.exe --check-local $instance
```

确认 origin 是预期的 127.0.0.1 地址、database_network 为 none，并对照安装时保留的证书 SHA-256。system_trust 反映当前操作系统对实例证书的校验结果，与浏览器和 CLI 是否已配对分别检查。为 false 时，先由本人核对证书和到期日期，再按设备政策处理信任或使用受信的独立实例。不要关闭验证。检查失败时停止本机实例，核对 Docker 端口、系统时钟和实例目录，保留原始卷。

确认信任后，在 Windows 上用浏览器登录，创建一个项目。在允许操作的本地目录中用 `wumode connect https://127.0.0.1:9443` 发起连接，将地址替换为上面的 origin。当前 Windows 客户端首次配对使用系统信任。仅在本人发起、指纹完全一致且接受页面列出的授权范围时批准。核对 `wumode projects --access` 的来源及项目，按结果选择设备和项目运行 status。AI 只在获准的本机代码目录执行，勿向 Core 容器挂载整个用户目录或 Docker 套接字。另行核对 Agent 工具、模型调用费用和数据发送范围。此检查不代表 AI 已授权。

保留数据卸载时运行 `.\wumode-setup.exe --uninstall-keep-data $instance`。仅移除本实例 Compose 服务和网络，保留五个外部卷、原安装目录和已导入镜像。授权不会因此撤销。如要撤销设备，先在访问管理中完成并核实。重装使用原版 ZIP 和原目录，依次执行 `.\wumode-setup.exe --offline $instance`、`.\wumode-setup.exe --up $instance` 和上述检查。核对证书、项目、任务和已有设备的实际授权。保留卷不能替代备份，也不能防止重置 Docker Desktop 导致的数据丢失。

## 维护者复现

在独立干净的源码检出中准备 Python 3.11+、项目要求的 Node 和 Go、本地 Docker 和双架构模拟能力。按 build.py 的 PG 和 GIT 映射分别运行 `docker pull --platform linux/<arch> <映射中的完整镜像引用>`，再运行 `python deploy/offline/build.py <仓库外新目录>`。只有生成 SHA256SUMS 后才可试用。开发数据库 Compose 不能代替本包。仅在 AMD64 实验机模拟 ARM64 时显式设置 DOCKER_DEFAULT_PLATFORM=linux/arm64 并单列结果。候选包未签名，公开分发前另行核对镜像及依赖许可、源码义务与发布授权。
