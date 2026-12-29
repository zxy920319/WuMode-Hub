# 本机 Docker 的 HTTPS 入口

使用 ZIP 时请按[安装包说明](../offline/README.md)操作。下文供手动配置的初装实例使用。恢复副本由启动器设置 WUMODE_LOCAL_WORKSPACE 为独立存储标识，WUMODE_LOCAL_OWNER_WORKSPACE 为业务工作区标识。不要将原实例的 Compose 变量套用到副本。

此配置用于 Windows 上的 Linux 容器。仅在当前主机的 IPv4 回环端口发布 Core。数据库禁用 TCP，应用通过独立 Unix 套接字和受限角色访问。Docker 默认上下文须指向本机。不要改成 host 网络、共享网桥或在所有主机接口发布端口。

## 准备

1. 使用同一版 Core 和 [离线初始化工具](../../docs/offline-setup.zh-CN.md) 完成初始化。先确认 Owner 已注册。已有 Pi 和其他部署保持原配置。
2. 准备仅用于此实例的 TLS 卷，名称为 `wumode-<Workspace>-tls`，其中 Workspace 取自 instance.json。卷内的 cert.pem 放服务器证书和中间证书，key.pem 放相应的私钥。私钥仅允许服务 UID 65534 读取。不要挂载签发机构私钥或将口令、私钥写入 Compose 和安装目录。
3. 服务器证书必须在有效期内，IP SAN 包含 127.0.0.1。由设备所有者核实签发来源及指纹，在实际使用的浏览器和 CLI 环境分别确认信任。不要关闭验证。此配置不改动操作系统的信任存储，也不批准任何设备。

## 启动和检查

在发行目录使用 PowerShell 7，先把 `$dir` 指向原安装目录。四项变量仅来自同一份经核对的实例记录。镜像按本机 ID 启动，不拉取远端版本。

```powershell
$instance = Get-Content -Raw -LiteralPath (Join-Path $dir 'instance.json') | ConvertFrom-Json
$env:WUMODE_LOCAL_WORKSPACE = $instance.Workspace
$env:WUMODE_LOCAL_PORT = $instance.Port
$env:WUMODE_LOCAL_CORE = $instance.Core
$env:WUMODE_LOCAL_POSTGRES = $instance.Postgres
docker compose -f deploy/local/compose.yaml up --wait --pull never
docker compose -f deploy/local/compose.yaml port core 9443
docker compose -f deploy/local/compose.yaml ps
```

端口输出必须只有 `127.0.0.1:<安装端口>`，数据库无主机端口。用同一个 HTTPS 地址打开 `/owner/` 和 `/app/`，不要将 127.0.0.1 替换成其他主机名。检查未登录拒绝访问、正确口令登录、注销和重启。CLI 需要独立的设备配对，浏览器会话不能授权 Agent。通过当前版本的设备确认入口核对身份和指纹。

缺卷或卷标识不符时停止，按原实例恢复。出现证书日期错误时先核对主机时钟，再续签并更换配套文件。出现地址不匹配时核对 IP SAN。出现未知签发机构时核对信任链，避免把错误证书加入系统信任。更换证书后重启 Core 并从客户端重新验证。

停止用 `docker compose -f deploy/local/compose.yaml down`。五个卷均为外部卷，包括新安装自动准备的 files 附件卷。把生效的存储与数据库配套备份，切换和恢复见 [FileStore](../../api/filestore.md)。重新运行初始化工具前停止整套服务。

## 开发者复跑

将 WUMODE_TEST_SETUP_IMAGE 设为由本次代码构建的本地 Core 标签，将 WUMODE_TEST_LOCAL_HTTPS 设为 1，运行 `go test -count=1 -v ./cmd/wumode-setup`。测试通过临时 Docker 卷、专用网络和进程内信任的短期证书检验真实 HTTP 响应。不会使用现有 Hub 账户、系统信任库或已有配对。此项不能证明 Windows 浏览器和 CLI 已信任证书，也没有覆盖另一台设备、真实 Agent 和局域网或 Tailscale 的连接。
