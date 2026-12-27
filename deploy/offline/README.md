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

Docker 直接同时重启两个容器时不会等待数据库健康检查。Core 异常退出后最多自动重试五次。若仍未恢复，先核对数据库健康和卷，再使用 --down 与 --up 有序启动。未配置宿主机开机自动启动。

## 维护者复现

在独立干净的源码检出中准备 Python 3.11+、项目要求的 Node 和 Go、本地 Docker 和双架构模拟能力。按 build.py 的 PG 映射分别运行 `docker pull --platform linux/<arch> postgres@sha256:<digest>`，再运行 `python deploy/offline/build.py <仓库外新目录>`。只有生成 SHA256SUMS 后才可试用。开发数据库 Compose 不能代替本包。仅在 AMD64 实验机模拟 ARM64 时显式设置 DOCKER_DEFAULT_PLATFORM=linux/arm64 并单列结果。候选包未签名，公开分发前另行核对镜像及依赖许可、源码义务与发布授权。
