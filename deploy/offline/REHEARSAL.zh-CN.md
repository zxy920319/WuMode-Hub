# 从交付 ZIP 复跑本机安装

## 备份、恢复与回退演练

在下述 Windows AMD64 演练环境，准备含 `--check-local` 的源包、含 `--restore` 的同一提交双架构目标包及三份独立核实的摘要。额外提供旧版 00102 包可验证迁移。每个源包的 PostgreSQL 镜像必须与 AMD64 目标包一致。用绝对路径替换参数。

```powershell
python deploy/offline/recovery_drill.py "源-AMD64.zip" <源摘要> "目标-AMD64.zip" <目标摘要> "目标-ARM64.zip" <模拟包摘要> --upgrade-from "00102-AMD64.zip" <旧版摘要>
```

使用一次性目录和数据库，旧版演练先正常升级，再在另一份空白旧库构造表名冲突，验证迁移失败时副本不可启动，旧库仍能启动且版本保持 102。该冲突只在临时演练库生成。未传 `--upgrade-from` 时跳过这两项。

往返演练由浏览器创建项目和任务，在测试库加入文档、内嵌附件、执行成果、模拟设备和授权，使用随机密钥备份。错误密钥、篡改密文、同名归档和已有目标目录均应被拒绝。在 ARM64 模拟与返回 AMD64 的副本上，先检查旧 Owner 会话及授权已撤销，再用原口令登录、回读任务和日历。最后重启原包，原数据和原授权应保持不变。浏览器还会验证新会话能按权限找回原始经验和相同的提交。默认全部使用回环。在专用隔离网络中，可追加 --private-ip <本机虚拟网卡私有地址>，仅将模拟服务器的副本绑定到该地址，经 HTTPS 登录后再迁回回环实例。仅限受控测试网络，不能作为物理机或跨公网证据。

仅 `result=passed`、`stage=complete`、`cleanup=ok` 且关键步骤均出现在 seconds 中才算对应流程通过。外部文件、定时器触发、强制断电、实机跨设备与本人配对单独验证。

供 #480、#206 共用。每次创建新的临时目录、随机 Owner、独立浏览器和独立 Docker 卷。无业务种子，不使用现有 Hub、已配对的 CLI、真实模型或账号。退出时关闭测试栈，核对本轮实例标识、卷标签和占用后仅移除本轮卷。保留导入的无标签镜像，不执行全局清理。本工具用于一次性演练，不能用来启动需要保留工作的环境。

## 运行条件

- 先核对交付版本、来源及可信渠道提供的 SHA-256。不要从未核实的归档内取得期望摘要。使用同版脚本和包含 memory.yaml 的新版套件。旧版请按对应版本复验。安装机只需要发行说明的条件。复验机另需 Python 3.11+、Node、项目锁定的 playwright-core 及 Windows Edge 或 Linux Chrome。
- 在测试检出中运行 `npm ci`，本机 Docker 上下文使用本地管道或套接字。不要配置远程 DOCKER_HOST。正常测试选与 Docker Engine 一致的架构。AMD64 Windows 测 ARM64 需 Docker Desktop 支持模拟，单独记录。
- 在仓库根执行下方命令。将 ZIP 路径和 64 位十六进制摘要替换为**同一份交付物**的信息。每轮保存不同的输出文件。退出码为 0、result 为 passed、stage 为 complete 且 cleanup 为 ok 才表示本机流程跑通。

```powershell
python deploy/offline/smoke.py "<AMD64 ZIP>" <sha256> > smoke-amd64.json
python deploy/offline/smoke.py "<ARM64 ZIP>" <sha256> --simulate-arm64 > smoke-arm64.json
```

同一条命令可重跑。脚本校验归档、解压、检查端口冲突并全新初始化。先确认服务只映射 127.0.0.1、数据库无网络，以实例公证书校验 readiness。临时浏览器仅为本实例公钥设置例外，不修改系统信任。从登录页新建首项目与任务，核对看板、日历和 API。执行 --down 再 --up，重开独立浏览器重新登录，核对项目和任务。两个浏览器会话先验证未经会话授权不能读项目经验，再明确开启访问。第一次保存合成经验，第二次核对正文、项目范围、来源和原提交。memory_sessions 应为 2，lesson_commit 应与两个阶段的 Git、受管分支和活动索引一致。没有绑定 AI 或 GitHub。

## Windows 本机专项

对支持 `--diagnose` 的包，在 smoke.py 命令末尾添加 `--diagnose`。演练在首次启动、停机和重新启动时检查 JSON 的全部键和值。停机时预期退出码非零、stage 为 services_or_ports。就绪时只允许五个字段，保留系统信任的真实结果，确认证书不在 14 天内到期。

对支持 --check-local 的新版 ZIP，在上述命令后加 `--windows-local`。测试额外核对 Windows TCP 监听仅为 127.0.0.1、实例证书、匿名 Owner 与 Agent 被拒绝、数据库网络隔离。首轮结束改用 --uninstall-keep-data，重新 --offline 后比对实例记录与证书，再登录读取原项目和任务。报告中的 system_trust_observed 仅记录操作系统校验结果。此操作不更改证书信任，不签发设备凭据。测试结束后仍只清理本轮临时卷。

## 记录与排查

选用消息版时添加 `--messaging`，在本轮随机实例中写入仅限测试用户的通知，验证 Hub 授权读取、MQTT 看板游标变化、第二个已打开页面自动出现新任务，以及重启后再次读到通知。另去掉该参数验证只启动两个容器。此命令验证回环发布。私服另用同版 Linux 安装命令在专用测试网络执行两次，独立记录另一设备的 TLS、登录与项目验证。不得把本机的 WSL、浏览器或模拟结果当成树莓派真机证据。

在有 PowerShell 7 x64 的 Windows 电脑上，使用 `--windows-local --windows-script` 复验电脑提示词中的本机入口。要求本地引擎没有其他 WuMode 安装卷。脚本使用独立临时目录，首次和保留数据重装后各重复调用一次，验证运行中的实例不会被重复初始化。另用 `deploy/install/check-pc.ps1` 验证错误参数、回环地址和错误摘要均被拒绝。

JSON 中的时间是从开始到各步骤的累计秒数。记录镜像 ID、源码、迁移、浏览器、Docker 和工具版本、端口、模拟标志及未验证项。失败时记录失败阶段和类别，不输出口令、Cookie、页面内容、用户路径或原始 Docker 错误。archive 失败先核对来源与哈希。local_engine 核对上下文。offline 或 start 检查磁盘、资源与 Compose。tls 先检查时钟。browser、login、project、task 或 readback 核对安装包与脚本版本。若 cleanup 失败，或进程被强制终止，先在 Docker 中检查 wumode.install 标签与容器挂载，确认本次新建的对象后单独处理。不要按名称前缀批量清理。

真实 AI 演练需要保留环境时，用相同摘要的 ZIP 按 [安装说明](README.md) 在另一个新目录执行 --offline 和 --up。由本人核对证书和设备指纹，单独授权。不要复用回归脚本中的临时口令、会话或卷。后续只在 #206 记录真实模型任务、成果与接续。在同一交付版本上引用本次安装证据，并记录额外的人工操作。系统证书信任、WuMode Agent CLI 配对、真实 AI、局域网、Tailscale、断电重启和陌生用户验收均需单独验证。
