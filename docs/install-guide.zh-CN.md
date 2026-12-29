# WuMode 安装与维护指南

## 选择入口

|使用场景|安装材料与身份|当前边界|
|---|---|---|
|在这台电脑使用|与 Docker 服务端 CPU 匹配的离线 ZIP、外部 SHA-256、个人 Owner 口令|只监听 127.0.0.1。Windows x64 本机验证，ARM64 使用模拟。|
|通过局域网访问|Linux AMD64 或 ARM64、受限的私有 IPv4、防火墙及客户端证书信任|在明确的本机私有地址监听，无需 Tailscale。|
|通过 Tailscale 访问|Linux 服务器上已登录的 tailscale0、获准的客户端与组网策略|离线套件仍使用 Owner 口令。已有 Pi 专用配置的免密入口见后文。|
|只连接已有 Hub|可信 HTTPS 地址、核实过的证书和账号|浏览器无需安装服务。AI 客户端另行配对。|

不需要开发者的数据库、账号、设备 ID 或网络。通用项目不要求 GitHub 或 AI。本地 Git Memory 随包初始化，读写另需项目权限。代码票涉及的远端合并校验仍需对应服务可用。启用相关集成前核对授权主体、服务套餐、网络可用性和内容发送范围。AI 在已授权客户端运行，模型或工具费用由所选提供方决定。核对 Docker 许可、存储、备份、DNS、证书以及私有组网费用。安装不会代办账号或订阅。

先按[安装入口](../install.md)核对同版清单。公开包缺失时停在核对步骤。本文针对已独立验证摘要的离线套件。用户无需安装 Python、Go 和 Node。基本服务为 Hub、PostgreSQL 和内置 Memory，通知版另有 Messenger 与 MQTT。具体兼容条件见[套件说明](../deploy/offline/README.md#本机模式)。

## 路径一 · 本机 Docker

1. 按[包内 README](../deploy/offline/README.md)选择 ZIP，核对外部摘要并解压。用本机 Linux 容器上下文和私有空目录执行 `--verify`、`--offline`、`--up`。安装口令只通过受保护的标准输入传递。ZIP 不需要源码或在线构建。
2. 执行 `--check-local`。核对 127.0.0.1 端口、证书指纹和信任状态。系统未信任时先由设备所有者核验。访问同源 `/owner/`，登录后在工作区设置中保存语言、名称与日程时区，建一个通用项目、一张任务，刷新后检查任务和日历。中断后可在同一标签页重开草稿。已登录的无界面调用见[设置接口](offline-setup.zh-CN.md)。
3. 单独安装兼容的 WuMode CLI，在预期的工作目录用 `wumode connect` 加上检查返回的完整 HTTPS 地址。本人核对来源、设备和权限后再批准。见[外部会话接入指南](external-agent-login.zh-CN.md)。验证时分别记录建项、授权、AI 生成可打开的成果和新会话接续。未配对时不要声明 AI 流程通过。
4. 安装包 README 列有更改端口、保留数据卸载、重装和证书到期处理。首次证书有效期三个月。使用 `--diagnose` 检查到期预警。轮换采用停机备份并恢复到新目录，保留旧卷，核对新证书，重新授权设备。系统信任单独维护。
5. 用原包停止服务，在对应的支持备份的包中使用 `--backup`、`--backup-status` 核对受保护的快照。使用 `--restore` 创建升级副本，在打开写入前核对任务、文档、附件、成果及授权。失败时保留副本，停掉新服务，用原包启动原目录。基础版归档包括数据库与 Memory 历史，合计限 128 MiB。使用消息版或外部文件时，该命令会停止。升级、换证前先单独验证全部数据卷与附件的恢复。完整演练条件见[复验步骤](../deploy/offline/REHEARSAL.zh-CN.md)。

## 路径二 · 局域网或 Tailscale 私服

1. 在 Linux 服务器上运行 docker version 和 docker compose version。使用本地 Unix 套接字、Linux 容器和 Compose v2 或更新版。选择与 Docker 服务端匹配的架构，保留原 ZIP、SHA-256、脚本、版本和数据盘。确认防火墙与 Docker 转发仅允许预期客户端，默认端口为 9443。不得配置公网映射。
2. 按[服务器命令](../install.md#服务器)选择同版安装脚本和空实例目录，用该机的局域网 IPv4 或已获授权的 tailscale0 IPv4。仅选择通知时使用消息版及 --notifications。首次在服务器本地设置 Owner 口令。自签 HTTPS 证书绑定所选 IP，无需另购域名。不要把密码或密钥交给电脑端。
3. 核对 --check-local 返回的来源、版本和证书摘要。电脑端独立核验证书后，按[已有服务接入](../install.md)访问同一来源的 /owner/。再核对登录、首个项目、任务和重启后读回。网络连通、系统信任和本人批准设备是三项独立检查。
4. 将套件和实例目录分别保存。重跑保持地址、端口、版本和消息选项一致。停止用 --down，启动用 --up，保留数据卸载用 --uninstall-keep-data，均传原实例目录。不要删除卷。恢复到私网须明确设置 WUMODE_SERVER_IP 并使用 --restore-private。具体命令、限制和回退见[备份说明](../deploy/offline/README.md#本机备份升级与回退)。

5. 确保数据盘先于 Docker 挂载。私服按 Docker 的 `unless-stopped` 策略恢复。主机重启后等待原私网地址和 Docker 就绪，执行 --check-local，核对首个任务和经验。无法恢复时按[服务器重启说明](../deploy/offline/README.md#服务器重启后)检查卷和服务，不要重新初始化。

## 已有 Pi 专用部署

以下仅适用于原有 deploy/pi 方案，不与离线套件混用。使用受信渠道交付的 ARM64 Core 镜像、PostgreSQL 17 Alpine 镜像和同一版本的 deploy/pi 文件。请勿使用本机 ZIP 的 Compose。以下步骤用于准备全新实例，已有服务按[服务器维护说明](../deploy/pi/README.md)另行核对升级。

|配置|自行准备与核验|
|---|---|
|主机与访问|Linux ARM64、Docker、Compose v2、本机 tailscaled 和 /var/run/tailscale。管理员有部署权限，Core 保持 UID 65534。防火墙和组网策略仅允许授权设备访问所选 HTTPS 端口。|
|IMAGE|用 docker load 导入已核实的交付镜像，核对镜像 ID 与交付记录，设置对应的本地标签。预装同架构 postgres:17-alpine。|
|PI_ROOT|仓库外新建私有绝对目录，核对存储挂载。postgres 子目录为空、UID 70、0700。admin 文件保存独立随机数据库管理口令，仅 UID 70 可读。|
|设备密钥|在 PI_ROOT 的 secrets/device 目录内以安全随机源分别生成 verifier.key 和 signing.key，各 32 个二进制字节。目录属 UID 65534、0700，文件属同一用户、0400。禁止复用别处的密钥。|
|PI_WORKSPACE、PI_PROJECT|新实例在服务器用 uuidgen 生成工作区 UUID 并离线留存，首次不设 PI_PROJECT。已有实例沿用原标识。|
|PI_ORIGIN|完整私有 HTTPS 来源，包含私有 DNS 主机名和端口，例如 9443。TLS 链和匹配的私钥置于 PI_ROOT 下 tls/cert.pem、tls/key.pem，限制访问并保证 UID 65534 可读。|
|PI_TAILSCALE_USER_ID|在自己的受信设备本地查看 Tailscale 数字 UserID，只使用本人已核实的值。不共享完整状态输出。|

将配置变量仅在部署终端或受保护的环境文件中设置。确认以上路径均为新实例专用，存储有数据库、备份暂存与恢复副本空间。进入受信交付的 deploy/pi 目录，每步检查退出状态，失败即停。

```bash
export COMPOSE_FILE=compose.yaml
docker compose config -q
docker compose up -d --wait db
docker compose run --rm --no-deps core migrate
docker compose run --rm --no-deps -T core bootstrap-owner </dev/null
docker compose up -d --wait core
docker compose exec -T core /core healthcheck
```

bootstrap-owner 仅用于新实例首次登记。浏览器按 Tailscale 身份登录，先在本人未打标签的设备上访问 PI_ORIGIN 的 /owner/，再验证其他身份无法登录，检查 /app/#board 和 /app/#calendar。该配置不使用本机 ZIP 的 Owner 口令。验证私有监听和未暴露公网，不启用 Funnel。无法登录先查 DNS、系统时间、证书链、tailscaled 套接字、设备标签和数字 UserID。不要公开 29457 的本机健康检查端口。

证书到期前按当前签发方式续期，核对匹配的名称、有效期、权限与证书链，保留原文件，在维护窗口更新并重启 Core，重验健康、登录及拒绝路径。故障时恢复仍有效的旧证书。备份、定时器状态和恢复见[加密恢复说明](../deploy/pi/RECOVERY.md)。升级先停写并验证独立备份，再用隔离副本演练迁移，保留旧镜像和原数据。卸载前另存备份、撤销相关设备并停止备份计时器，核对 Compose 项目后运行 `docker compose down`，保留数据目录。切换前确认只有一个写入实例。

## 移除试用环境

默认保留数据。选原套件和原实例目录执行 `--uninstall-keep-data`。若只需临时停用，执行 `--down`。两者都不撤销授权。永久清除需要另行确认，按[停止、卸载与清除数据](../deploy/offline/README.md#停止卸载与清除数据)核对卷名、存储标识、引用和其他实例。不要删除共享镜像或执行全局清理。

## 分享诊断

离线套件仅分享 `--diagnose` 的标准输出，先自行复核。其他服务器只报告版本、架构、失败环节及检查是否通过。勿附原始日志、证书、用户标识、私有域名、令牌、密钥、数据库内容或全部环境变量。实机、跨设备迁移、系统信任、真实 AI 配对和定时备份触发需另行验证。
