# WuMode installation prompts · AI 安装指南

[中文](#中文) · [English](#english) · [Offline preview](#offline-preview)

## 中文

**先确定 Hub 在哪里运行，再选要用的服务。** 在每台参与安装的设备上，把该设备的整段提示词粘贴给有本机操作权限的 AI 一次。普通聊天工具没有设备访问权时，只能提供指导。安装过程中仍需本人输入密码、核对信任和批准授权。

| 场景 | 在哪里粘贴 |
| --- | --- |
| 私有服务器 + 电脑 | 先服务器，验证成功后再电脑。选择私有局域网或已授权的 Tailscale 网络。 |
| 全部在这台电脑 | 一段合并提示词。仅本机访问，复用同一套 Hub。 |
| 已有 Hub | 只在电脑接入。只用浏览器时直接打开可信地址，不安装任何程序。 |
| 独立桌面版 | 只在 Windows x64 安装 Deck，不创建或绑定 Hub。 |

先看同版[内测清单](deploy/install/preview.json)。只使用所选组件的 `selected` 附件。`unavailable` 表示该项缺包或未通过核验，页面仅给出检查提示。已有 Hub 和独立 Deck 可单独选择。

**发行限制**　[Hub 2026.12.28](https://github.com/zxy920319/WuMode-Hub/releases/tag/hub-2026.12.28) 只有源码。缺少匹配的官方套件时，停止相关安装并报告缺少的附件。不要猜下载链接、临时构建替代或把本机套件当私服套件。[离线候选包说明](deploy/offline/README.md) 只适用于已独立核验的对应候选包。本版源码可构建内置本地 Git Memory 的普通套件，也可选含 Messenger 和 MQTT 的消息套件。下文是目标和检查方法，不能据此判定功能已交付。

在提示词旁展开「核对文件与扫描报告」，按文件名、版本和 SHA-256 匹配。没有报告时无法确认扫描状态。发布者也可明确标注未扫描。仅在了解限制后决定是否继续。若报告失配、扫描失败或发现风险，停止安装并联系发布者。未检出仍有风险。Windows 预览版使用自签名证书，系统不信任时停止安装，保留防护设置。

### 服务器

使用 Linux amd64 或 arm64、Bash 和本机 Docker Engine 及 Compose v2+。先核对官方 ZIP 的独立 SHA-256、匹配版本的 [setup-server.sh](deploy/install/setup-server.sh) 及来源，解压到独立目录并保留执行权限。AI 在服务器本地设置三个变量，分别指向解压目录、独立实例目录和当前机器的私有 IPv4。选择通知时才加最后的开关。

```bash
bash setup-server.sh "$kit" "$instance" "$ip" --notifications
```

使用有访问限制的局域网或已登录的 tailscale0 地址。先核对主机防火墙、Docker 转发和路由器，确保只允许预期客户端访问，不配置公网映射。首次设置在终端输入密码。仅使用返回的 origin、revision、证书 SHA-256 和检查结果交接，不发送实例目录或密钥。服务端自检不能证明另一台电脑已经信任或可访问。详见[私服与消息说明](deploy/offline/README.md#私有服务器与可选消息)。

> 在这台私有 Linux 服务器上检查架构、Docker、Compose v2+、磁盘、端口和已有实例。按本指南的发行核验步骤，只用与架构和私有访问方式匹配的可信套件部署 Hub、PostgreSQL 和本地 Git Memory。复用已确认的实例，保留数据和授权，不开放公网。引导我在本机设置密码并核对证书。检查首个项目、Memory 的写入和索引状态。仅在授权的空测试实例中验证重启后按来源读回项目经验。将验证结果、私有 HTTPS 地址、版本和指纹核对方式交给我，不传密钥、令牌或配对凭据。失败时说明停在哪一步和如何恢复。

选中通知与看板同步时，服务器提示词会额外要求配套的 Messenger 和 MQTT 容器，以及使用合成通知和看板变化验证两条路径。未选时不要安装它们。只安装服务器时取消电脑上的两项工具。

### 电脑

在 Windows x64 上，AI 可使用同版 [setup.ps1](deploy/install/setup.ps1)。先独立核对脚本来源和摘要，遵守本机签名与执行策略。已验证 PowerShell 7。脚本未签名，系统拒绝时停下，不修改执行策略。网页按勾选生成一条调用，以下为三种示例，每次只选一条。

```powershell
.\setup.ps1 -Mode Existing -Origin $origin -Fingerprint $fingerprint -Cli -Deck
.\setup.ps1 -Mode Local -Kit $zip -Sha256 $sha256 -Cli
.\setup.ps1 -Mode Desktop -Deck
```

已有 Hub 使用服务器交接的私网 IPv4 或解析至局域网、Tailscale IPv4 的 HTTPS 地址和独立核对的 64 位证书 SHA-256。该路径不调用 Docker。独立桌面只需要 Deck 和 WebView2。本机模式使用匹配的官方 ZIP 路径和外部摘要，默认实例目录为 `%LOCALAPPDATA%\WuMode\LocalHub`。首次可用 `-Instance` 指定空目录，重跑沿用原目录、原包和原选项。仅有支持消息的套件才能加 `-Notifications`，不支持时在启动前停止。

加 `-CheckOnly` 可检查所选组件。本机模式会校验并解包，已有 Hub 模式仅匿名检查 TLS、指纹、就绪和协议。选 CLI 时检查已验签客户端的 Skills，缺少时正常运行会安装到用户的 `.local\bin`。Deck 使用 Windows 安装向导。新设备授权、系统信任、实际项目访问和第二次会话验证仍需分别完成。脚本不会修改 PATH 或替用户批准授权。

> 在这台 Windows x64 电脑接入我的已有 Hub。不要创建第二个实例或安装 Docker。先检查现有客户端和授权，按本指南核对官方 CLI、Deck 下载和签名，按选择安装。先验证私有 HTTPS 地址、证书指纹和版本，再引导我亲自确认设备和权限。不要把密码或令牌发到聊天中。核对项目身份和实际权限。连接 AI 时确认所使用工具、费用和外发数据，验证 CLI、Skills、首次读取项目及新会话接续。报告各项实际结果，未验证的步骤单列。

可只选择 CLI 与 Skills，或只选择 Deck。不要把 Deck 的内置客户端当成外部 AI 已能调用的命令。分机时只在本机提供地址，不能使用服务器的 localhost。已有 Hub 无法连接时保留原绑定并排查网络和信任。

### 发行核验与恢复

1. 先查 [Hub 实际附件](https://github.com/zxy920319/WuMode-Hub/releases) 和同版指南。核对系统、架构、版本配套、独立 SHA-256 和适用的签名信任。缺附件、摘要不符或不兼容时，停止受影响步骤。不要关闭 TLS 校验、自动导入证书或自行批准设备。当前 Windows 预览版使用自签名证书。
2. 有受支持的套件后，按对应版本说明初始化。重跑前先核对原目录、卷、实例标识和备份。只使用受支持的恢复命令，不能清卷重建或替换原绑定。服务就绪不能证明项目记忆可用。
3. 配对前先检查现有路由。按 [CLI 接入说明](docs/external-agent-login.zh-CN.md) 核对身份、权限与目标。只有本人批准后才使用新授权。按 [Memory 验证说明](docs/memory-work.zh-CN.md) 核对写入回执、来源提交和索引。在第二个已授权会话检索唯一标记并核对原文，另用无权身份验证隔离。没有测试权限时记录缺口。
4. 保留脱敏记录，列明设备角色、版本、架构、实际完成的检查、失败原因和可继续项。分开记录本机或模拟、真实设备、安装成功、连接成功与真实 AI 接续结果。

## English

Open **Review files and scans** beside the prompt. Match the filename, release tag and SHA-256. A missing report means the scan status is unknown. A publisher may also explicitly mark a file as unscanned. Review those limits before deciding whether to proceed. Stop on mismatches, errors or detections. A scan can miss threats. Windows previews use a self-signed certificate. Stop if untrusted and keep protections enabled.

Choose where Hub runs, then select the services. Paste one complete prompt into an AI tool with access to each participating device. A chat without device access can only guide you. Enter passwords locally and review trust and device grants yourself.

- **Separate server and computer** — run the server prompt first on Linux amd64 or arm64. Use a private LAN or an authorized Tailscale network. Hand off only the reachable private HTTPS address, version and fingerprint verification method. Never hand off localhost or credentials. Deselect both computer tools for server-only setup.
- **One computer** — use the combined prompt once. Keep the listener on loopback.
- **Existing Hub** — connect from the computer only. For browser-only access, open the trusted address directly.
- **Standalone desktop** — install Deck on Windows x64 with WebView2. Leave Hub unbound.

**Availability** — [Hub 2026.12.28](https://github.com/zxy920319/WuMode-Hub/releases/tag/hub-2026.12.28) shipped source only. Kits built from this source include Git Memory. An optional build includes Messenger and MQTT. A prompt describes requested checks and does not prove availability.

### Server prompt

On Linux amd64 or arm64, verify the official ZIP against an independent SHA-256 and verify the matching [server script](deploy/install/setup-server.sh). Extract the kit with executable permissions. Run `bash setup-server.sh "$kit" "$instance" "$ip"` with the extraction directory, a dedicated instance directory and an assigned private LAN or tailscale0 IPv4 address. Add `--notifications` only with a messaging kit. Check firewall and forwarding rules first. Share only the HTTPS origin, revision, certificate fingerprint and check results. Verify reachability and trust separately on the client.

> Inspect the OS, CPU architecture, Docker, Compose v2+, ports, storage and existing instances on this private server. Use only a verified official kit supporting this platform and access mode. Follow its matching guide to provision Hub, PostgreSQL and local Git Memory. Reuse an existing verified instance and preserve data. Never expose a public listener. Guide me through local password entry and trust checks. Verify the first project, Memory writability and index status. Test retrieval with source after restart only in an authorized fresh test instance. Give me the verified handoff details or explain the blocker and recovery.

Selecting notifications also requests Messenger and MQTT containers, synthetic notification retrieval and a board refresh check. Otherwise omit both.

### Computer prompt

Use the matching [Windows script](deploy/install/setup.ps1) after verifying its source and SHA-256. Tested on PowerShell 7 x64. If policy rejects this unsigned script, stop and retain the policy. The selector generates one command with the selected tools.

- `Existing` checks the private LAN or Tailscale IPv4 HTTPS origin and the independently verified certificate SHA-256, with no Docker dependency.
- `Local` takes the official ZIP path and external SHA-256. Keep the same kit, options and instance directory on retry. Notifications require a compatible kit.
- `Desktop -Deck` checks WebView2 and uses the MSI wizard without binding a Hub.

Use `-CheckOnly` to inspect prerequisites. It may extract the local ZIP or probe a private Hub anonymously. Verify project access and a new session separately. The owner handles trust and pairing.

> Connect this Windows x64 computer to my existing Hub. Do not start a server or install Docker. Check existing clients and grants, verify the selected official client releases, and install only the requested tools. Verify private HTTPS reachability, certificate fingerprint and version. I approve new grants myself. Keep secrets out of chat. Verify project identity, permissions and workspace access. For AI, explain costs and data sharing, check CLI and Skills and read the first project in a fresh session. Separate verified results from blockers.

### Verification and recovery

Check [actual Hub assets](https://github.com/zxy920319/WuMode-Hub/releases), platform compatibility, independent SHA-256 and applicable signature trust before running anything. Stop affected steps for missing or untrusted artifacts. Do not substitute source builds, bypass TLS or automatically import certificates. The Windows previews are self-signed. Preserve original directories, volumes, backups and bindings on retries. Distinguish readiness from authorized access. Check a unique lesson against its source commit from a second authorized session and verify denial separately. Report sanitized observations and unavailable tests.

Use the matching [preview manifest](deploy/install/preview.json). Only use assets under `selected`. An unavailable service stops affected commands. An existing Hub connection or standalone Deck can still be selected separately.

## Preview bundle · 内测清单

维护者每次构建下载页前运行 `node deploy/install/bundle.mjs ../new-bundle`。输出到新目录，保留上次有效版本。网页、电脑脚本、服务器脚本、指南与 `deploy/install/preview.json` 配套交付。按清单中的 `sha256` 核对同版文件，不混用旧脚本。此命令只生成本地文件，不发布、不轮询。离线导出沿用随源码保存的快照。

Run the bundle command above at each download-page build. It reads public GitHub releases including prereleases and streams the assets for verification. Keep the previous directory on failure. Only select a bundle with a complete manifest. Use its guide and scripts together. Never pass form data as a manifest.

Release publishers can declare compatibility by including an exact line `WuMode-Install: preview-v1` in the prerelease body. This contract requires support for the matching scripts, Windows signer, CLI pairing and current Hub protocol. The previously checked CLI 2026.12.28 and Deck 0.1.68 are also recognized by pinned hashes. Each repository needs a flat `SHA256SUMS.txt` with two spaces before each filename. Hub publishes four ZIPs with a common 12-character commit prefix, one per Linux architecture and messaging choice. Drafts, incomplete sets, incompatible releases and digest mismatches cannot replace an older verified preview. Verify signature trust on the installation device.

### 扫描报告 · Scan reports

维护者在签名和打包完成后，逐个核对 CLI EXE、Deck MSI 和四个 Hub ZIP 的最终字节。用批准的扫描器检查，保留工具原始记录。遇到扫描上限、跳过文件或未能读取时，记录 `error`。不要将容器归档的文件扫描当成镜像漏洞审计。不要上传个人资料或写入主机路径。

每个发布附件可配一个同版本的 `<完整文件名>.scan.json`，上限 64 KiB，例如 `wumode.exe.scan.json`。报告来自发布者。清单构建程序只验证和展示报告，不能代替扫描。支持以下 UTF-8 JSON 字段。

| 字段 | 记录要求 |
| --- | --- |
| `tag`、`file`、`sha256` | 精确的版本标签、附件名和该文件的 64 位小写十六进制摘要。重新签名、换包或换标签均需重新扫描。 |
| `engine`、`version` | `Microsoft Defender Antivirus` 或 `ClamAV`，以及 2 至 5 段数字版本号。 |
| `utc` | 扫描时间，UTC 整秒，格式为 `YYYY-MM-DDTHH:mm:ssZ`。 |
| `result` | `no-detection` 本次未检出，`detected` 发现风险，`error` 扫描异常。明确未扫描用 `not-scanned`，省略工具、版本和时间。 |

预览构建时校验 GitHub 报告附件的大小和摘要，再核对报告内的版本、文件名和安装包摘要。提示词列出报告地址和报告自身的 SHA-256。报告有误、扫描出错或发现风险时不提供安装命令。旧版无报告不补写检测结论。官网接入可按设备读取 `createPlan(...).steps[].reports`，把 `summary` 当纯文本，仅在 `url` 非空时显示报告链接。重新生成清单和页面后，在下载入口逐文件回读核验。

## Offline preview

从仓库根目录生成可单独打开的网页。此命令供维护者使用，用户打开已生成的 HTML 即可。页面不发起安装或网络请求。

Maintainers can generate a self-contained HTML preview from the repository root. Open the resulting file directly. It makes no network requests and starts no installation. Use a new output path on each run.

```sh
node deploy/install/standalone.mjs ../WuMode.html
node --test apps/web/test/install-prompts.test.mjs
# With locked npm dependencies and Edge on Windows or Chrome on Linux
node deploy/install/check.browser.mjs ../WuMode.html
```

[createPlan](deploy/install/plan.mjs) accepts `mode` (local, split, existing, desktop), `language` (zh, en), boolean `notifications`, `cli`, `deck`, and `network` (lan or tailscale for split, omitted or null otherwise). It returns ordered `steps` with `target`, `title`, `services` and plain `text`. Invalid combinations return an `error` with no steps. Never put hostnames, secrets or free-form installation commands into the selector.
