# 自托管安装维护手册

面向维护 Hub 的开发者和负责官网「快速开始」「下载」的同事。用户操作见 [AI 安装指南](../install.md)。这份手册说明从哪个版本取材料、如何判断可用、改动后怎样复验。发布时机和负责人以当前项目决定为准。生成网页、构建候选包、对外发布和切换现网分别执行。

## 按目标选入口

| 目标 | 从哪里开始 | 交付和边界 |
| --- | --- | --- |
| 调整官网布局、翻译、选项和复制 | [提示词生成器](../deploy/install/plan.mjs) 和下文的离线样例 | 官网负责交互。用户选服务，每台参与设备复制一段文字。页面不执行命令 |
| 更新下载版本和提示词 | [bundle.mjs](../deploy/install/bundle.mjs) | 由维护者在构建时生成一整套材料。访问者无需联网查 GitHub。生成器不会自动修改官网 |
| 修改服务、安装、初始化或恢复 | [离线包说明](../deploy/offline/README.md)、[Go 安装器](../cmd/wumode-setup/)、[构建器](../deploy/offline/build.py) | 重新构建、逐包验证。更新官网文字不能改变已发出的 ZIP |
| 用户现场排障 | [初始化与恢复](offline-setup.zh-CN.md)、[Memory 操作](memory-work.zh-CN.md) | 先识别原实例、版本、架构和数据卷。保留原包与数据，避免重复部署 |

## 1. 先区分三种材料

- **离线安装 ZIP** 内含镜像、许可说明、Compose 配置、`manifest.json` 和两个启动器。包内清单记录完整源码提交、镜像 ID、迁移与文件摘要。外部 ZIP 的 SHA-256 要从可信渠道独立核对。不要向 ZIP 追加网站文件。
- **网站使用的安装材料** 包含 `deploy/install/preview.json`、`plan.mjs`、`setup.ps1`、`setup-server.sh`、`install.md`、相关文档和独立演示页。构建过程中流式校验发行文件，输出目录不保存这些二进制附件。官网链接使用清单中的实际 URL。
- **官网页面** 使用自己的布局、路由和语言系统。独立的 `WuMode-Setup.html` 用于核对行为。页面渲染、复制的文本、脚本、指南和下载链接应使用同一批材料，禁止把演示状态写成已安装或已发布。

维护时记录 Hub 的 `git rev-parse HEAD`、来源仓库、渠道、生成时间和打包文件摘要。使用最新权威 main 的干净检出。构建前用 `git ls-remote origin refs/heads/main` 比对完整提交，`git status --porcelain` 应为空。若后续获准部署，切换前再次比对，main 前移就按新 main 全量重建验证。前后端和部署包用同一版本。历史验证只适用于当时的文件。

## 2. 官网接入和更新

### 离线开发

在 Hub 仓库根目录用 Node.js 24 或 26 执行。下面的输出路径须尚不存在。测试页面需要锁定的 npm 依赖及 Windows Edge 或其他系统上的 Chrome。

```sh
npm ci --ignore-scripts
node --test apps/web/test/install-prompts.test.mjs apps/web/test/install-releases.test.mjs
node deploy/install/standalone.mjs ../WuMode-Setup.html
node deploy/install/check.browser.mjs ../WuMode-Setup.html
```

这条路径读仓库中的 [preview.json 快照](../deploy/install/preview.json)，适合离线回归。快照不能回答今天有哪些附件。独立站点可在 Hub 侧导出静态状态表，按组合查询，用自己的组件渲染。这样官网不需要引用旁边的 Hub 工作树，也无需复制安装判断逻辑。

### 更新网站材料

需要同步真实发行记录时，在 Hub 侧执行以下命令，使用一个全新目录。它只读公开发行记录，不创建 Release、不启动服务。准备网络流量，生成器会下载校验实际附件，包括可用的四个 Hub ZIP。

```sh
node deploy/install/bundle.mjs ../wumode-web-input
node deploy/install/check.browser.mjs ../wumode-web-input/WuMode-Setup.html
```

1. [releases.mjs](../deploy/install/releases.mjs) 在三个仓库里分别按发布时间从新到旧查找非草稿的预发布。文件名、来源 URL、上传状态、大小、GitHub digest、校验文件和实际下载摘要都要匹配。新候选失败时继续找可核验的旧版。查不到时只标记该组件不可用。请求整体失败时保留上次有效输出。
2. 生成器把选中的 CLI 和 Deck 版本写入电脑脚本，导出指南和两端脚本，最后写入 `deploy/install/preview.json`。输出没有该文件时视为未完成。读取 `contract`、`guide`、`components.{hub,cli,deck}` 和 `sha256`。组件含 `hosts`、`requires`、`rejected` 及 `selected` 或 `unavailable`。从 `selected.tag`、`selected.files[]` 取文件名、平台、架构、URL、字节数和 SHA-256。Hub 另按 `notifications` 选版。
3. 核对与上次相比的版本、配套关系、许可和签名。清单按组件选择，不能代替官网现有的 CLI 与 Deck 配套检查。两侧结果冲突时不混搭，保留上一次可核验的组合或提示具体缺项。官网的源码标签和独立下载入口可以保留，但不要用来填充缺失的安装附件。
4. 将核实的输入作为一组纳入 Website 的版本管理或构建材料。保留目录关系，链接到同版指南与脚本。既要核验每份文件，也要保证清单本身来自可信构建。清单的 `sha256` 映射覆盖指南、相关说明、生成器模块及两端脚本，不含清单自身及演示 HTML。网页不要接受访问者提供的清单、下载地址或任意命令。
5. 在官网独立构建中验证双语页面、脚本下载后的字节摘要、旧链接和复制结果。切换失败时整组回到上次已验证的网站构建。回退静态资源不涉及用户实例或数据库。单独运行 Hub 命令不会刷新已上线的页面。

### 提示词输入和返回值

`createPlan(input, catalog)` 第二个参数只接受可信的同版清单，省略时使用模块旁的 JSON。仅传下表字段，三个开关必须为布尔值，语言为 `zh` 或 `en`。

| mode | network | notifications / cli / deck | 输出 |
| --- | --- | --- | --- |
| `split` | `lan` 或 `tailscale` | 通知可选，电脑工具分别可选 | 先 `server`，选任一电脑工具后才有 `computer` |
| `local` | `null` 或省略 | 三项独立可选 | 一段 `local`，复用同一 Hub |
| `existing` | 同上 | 通知关闭，CLI 和 Deck 至少选一个 | 一段 `computer`，不新建 Hub。只用浏览器时直接访问可信地址 |
| `desktop` | 同上 | 仅 Deck 开启 | 一段 `computer`，不配对 Hub |

先处理 `error`，清空旧步骤。存在 `notice` 时说明该组合缺少已核验组件，仍可显示检查提示，不能推荐安装。其余情况按 `steps` 原顺序展示 `target`、`title`、`services`、`text`。使用纯文本，保留换行。每次改选都重算，复制按钮只读取当前步骤的 `text`，失败时选中文字供手动复制。不要通过网址、表单、分析事件或剪贴板模板传递私网地址、令牌、密码、证书私钥、配对码或授权。

以下示例在 **Hub 仓库根目录** 运行。Node.js 将状态表写到新文件。开发时用源码快照，更新时将两个相对导入路径一起指向上面生成的目录。输出覆盖 80 个中英文组合，含非法选择。页面可用六个字段匹配记录，不要用中文标签做键。

```js
import { writeFile } from "node:fs/promises";
import { createPlan } from "./deploy/install/plan.mjs";
import catalog from "./deploy/install/preview.json" with { type: "json" };

const flags = [false, true];
const rows = [];
for (const language of ["zh", "en"])
  for (const mode of ["split", "local", "existing", "desktop"])
    for (const network of mode === "split" ? ["lan", "tailscale"] : [null])
      for (const notifications of flags)
        for (const cli of flags)
          for (const deck of flags) {
            const input = { language, mode, network, notifications, cli, deck };
            rows.push({ input, plan: createPlan(input, catalog) });
          }
await writeFile("../install-plans.json", JSON.stringify({ catalog, rows }, null, 2), { flag: "wx" });
```

可将代码经标准输入传给 `node --input-type=module`。若保存成 `.mjs`，按脚本位置修正导入路径。测试中的模拟下载地址不得进入官网生产构建。

例如，用户选择私服、局域网、消息和 CLI，未选 Deck。查找 `{ mode: "split", network: "lan", notifications: true, cli: true, deck: false, language: "zh" }` 对应行。当两项均可用，第一段只处理私服，选择消息版并带 `--notifications`，第二段只接入并带 `-Cli`。Hub 缺包时，同一行仍有两段检查文字，此时按钮应标明“复制检查提示”，不能根据段数认定安装可用。

按当前规则共 24 个非法组合、56 个有效组合。若 Hub 不可用而 CLI 和 Deck 均可用，其中 48 个有效组合只有检查提示，8 个可给出电脑端命令。服务状态变化后重新生成，不能把这些计数作为线上常量。

## 3. 构建自托管候选包

以下是维护者复现流程。只更新网页或核对提示词时可跳过。使用隔离机器、合成数据和独立输出目录，切勿在现网 Docker 上跑安装测试。

| 环境 | 实际依赖 |
| --- | --- |
| 构建机 | Git、[go.mod](../go.mod) 指定的 Go、Node.js 24 或 26 与 npm、Python 3.11+、本地 Linux 容器引擎，能运行 amd64 和 arm64 容器 |
| Linux 私服 | amd64 或 arm64、Bash、本机 Docker Engine 和 Compose v2+。只在选用 Tailscale 时要求该网络已登录可用 |
| Windows x64 一机安装 | PowerShell 7 x64、Docker Desktop 的 Linux 引擎和 Compose v2+。选择 Deck 时需要 WebView2 |
| Windows 只接入 | PowerShell 7 x64，按需选择 CLI 或 Deck。只看网页无需安装客户端。此路径不启动 Docker |

Core 与安装器由 Go 编译，PWA 由 Node 构建，Python 组织构建和隔离测试。安装机无需为此安装编译工具链。基础版运行 Core 与 PostgreSQL，Core 内置 Git，Memory 用独立卷。消息版另含 Messenger 和 MQTT Broker。Messenger 的 Python 在容器内，两项消息服务与 Core 共用网络命名空间，不对外发布独立端口。Supervisor 不在这套安装路径中。

1. 记录 Hub 完整 main 提交。确认 [build.py](../deploy/offline/build.py) 中的 `PG`、`GIT` 两组镜像摘要，消息版另核实 [messaging.py](../deploy/offline/messaging.py) 的 `REVISION`、`BASE`、`BROKER`。消息构建只从指定的 Messenger 提交导出 Dockerfile、依赖表和程序目录。核对该提交与权威 main，发生变化时先验证兼容性并通过 PR 更新固定值。不要直接打包开发目录。
2. 确认 Docker 指向本机 Unix socket 或 Windows 命名管道，未设置远程 `DOCKER_HOST` 或全局架构覆盖。按每个映射的键和完整值使用 `docker pull --platform linux/<arch> <image@sha256:…>` 备齐镜像。消息服务构建还需联网安装容器内依赖。
3. 在干净的 Hub 根目录依次运行以下命令，按实际路径替换 Messenger 仓库位置。构建脚本内部会执行 npm ci 和前端构建，避免在同一目录同时运行两个构建。

```sh
python deploy/offline/build.py ../kit-base
python deploy/offline/build.py ../kit-messages --messenger ../WuMode-Messenger
```

两次分别得到一份 `SHA256SUMS` 和两个 ZIP。文件名为 `wumode-<12位小写提交前缀>-linux-<amd64或arm64>[-messages].zip`。方括号代表可选后缀。按 **Docker Linux 引擎架构** 选包，用 `docker version --format '{{.Server.Os}}/{{.Server.Arch}}'` 确认。Windows x64 使用包内 `wumode-setup.exe`，Linux 使用 `wumode-setup`。消息功能要同时选消息包和对应的启动开关。

### 文件与版本核对

- 每个 ZIP 先核对外部摘要，再解压到独立目录，检查内部 `manifest.json` 的 `Revision`、`Arch`、`Messaging`、镜像和文件摘要。用包内启动器运行 `--verify`。文件名前缀不能代替完整提交。
- **两份构建清单和一份发行清单用途不同。** 若将来获准预发布，将四个原始 ZIP 放在同一层，逐个重新计算 SHA-256，与各自构建清单核对。合并为单一 `SHA256SUMS.txt`，每行依次是 64 位小写十六进制摘要、两个半角空格、纯文件名。四个文件名各出现一次，无目录、星号或 BOM。四包必须同一提交且覆盖两种架构和两种消息选择。缺一项会拒绝整组 Hub 候选。
- 当前渠道只收 GitHub 的公开预发布。Hub 标签为 `hub-YYYY.MM.DD`，可加 `-数字`。新兼容版本在发行正文单独一行写 `WuMode-Install: preview-v1`。只在确认脚本、签名人、客户端配对和 Hub 协议兼容后声明。CLI 和 Deck 的历史例外、标签和附件规则以 [releases.mjs](../deploy/install/releases.mjs) 为准。
- 对照[发行物检查](distribution-audit.zh-CN.md)和[第三方说明](../THIRD_PARTY_NOTICES.md)核对许可、对应源码、签名状态、隐私和扫描记录。扫描报告绑定具体文件和摘要，重新打包后重做。哈希相符不能证明系统信任或排除恶意软件。真实对外发布后才能通过匿名下载复检，不能把本地包或模拟结果当作该证据。

## 4. 隔离部署、验证与恢复

只在获准的空测试环境验证。先确认原实例、端口、存储和备份。主机可用时按 [install.md](../install.md) 运行已核对的同版脚本。密码只由本人在受保护的本机入口输入。不要改系统签名策略、自动导入证书或跳过 TLS。

**Windows 发布者迁移。** 新 CLI 和 Deck 使用 WuMode，证书指纹为 `7659F19EFED17A64E7D5FF38842D7B8823412D34`。安装器同时核对发行文件 SHA-256、系统签名状态和发布者。历史 Witchup 仅保留清单中 `cli-2026.12.28` 与 `v0.1.68` 原文件的例外。已有相同旧 CLI 可复用，其他旧包停止并保留现场。自签名只在明确授权信任的测试设备上验证。新设备未信任时应停止，开发机的信任不会传递。更新清单、下载地址和官网须等实际发布后核验。

维护者在干净的 WuMode-Cli main 检出中核对版本，执行 `go build -trimpath -o <输出目录>/wumode.exe ./cmd/wumode`。记录并复核未签名文件的 SHA-256。使用 [sign-cli.ps1](../deploy/install/sign-cli.ps1) 的 `-Source`、`-Sha256`、`-Destination`（新目录）和 `-SignTool`（微软 SDK 完整路径）签名。工具使用当前账户的 WuMode 证书并请求 DigiCert 时间戳，失败时丢弃该次输出。将**签名后**的摘要及发布者登记到 Deck 的 Client 策略，随附与独立 CLI 使用同一份字节。重新签名需要重新核对摘要和配套关系。

| 场景 | 入口与观察点 |
| --- | --- |
| 本机 | `setup.ps1 -Mode Local` 传 ZIP 和外部摘要，首次指定独立实例目录。默认只监听 `127.0.0.1:9443`。选消息时加 `-Notifications` |
| 私服 | `bash setup-server.sh "$kit" "$instance" "$ip"`，三个变量分别为解压目录、实例目录和实际分配的私网 IPv4。选消息时加 `--notifications`。只允许 RFC1918 或 tailscale0 上的专用地址。核对防火墙和端口转发，不映射公网 |
| 接入 | 仅交接可从电脑访问的私有 HTTPS 地址、版本、指纹核对方式和检查结果。在另一台设备独立验证 TLS 和访问范围。使用 `-Mode Existing`，不新建实例。设备信任和新授权由本人完成 |
| 独立桌面 | `-Mode Desktop -Deck`。验证程序打开，不绑定 Hub。已有兼容版本优先复用 |

**验收分层记录。** 检查就绪接口、监听范围和数据库隔离，确认匿名访问受限。登录后建项目和任务。授权会话保存带唯一标记的经验，重启或保留卷重装，在另一授权会话核对正文、项目和来源提交，并验证无权、撤销后的拒绝。Core 内运行 `/core memory-status`，确认可写、无待处理提交、`Local.GitHead`、`Local.Head` 和 `Index.Active` 一致。消息版再用合成通知检查读回与第二页看板刷新。真实 AI 配对、产生可打开的成果和新会话接续要单独验证。

**自动复测入口。** 在 Windows x64 独立实验机、已准备浏览器依赖的 Hub 工作树中运行。将占位符换为对应绝对路径和可信摘要。以下两条分别覆盖原生 AMD64 和模拟 ARM64，测试消息包时在相应命令后追加 `--messaging`。

```text
python deploy/offline/smoke.py <amd64-zip> <sha256> --windows-local --windows-script
python deploy/offline/smoke.py <arm64-zip> <sha256> --windows-local --simulate-arm64
```

记录 `result`、`stage`、`revision`、架构、仿真与否、会话数、消息读回、保留身份和清理结果。模拟测试不能替代树莓派真机。虚拟私网测试不能证明物理设备或 Tailscale 可达。隔离验证不写入真实用户资料。

**恢复。** 用户操作与脱敏报告见[安装与维护指南](install-guide.zh-CN.md)。 先保留原 ZIP、实例目录、版本、IP、端口和服务选择。使用同版启动器的 `--check-local`、`--down`、`--up` 加实例路径排查。首次可通过 `WUMODE_INSTALL_PORT` 选空闲端口。保留数据卸载使用 `--uninstall-keep-data`，重装沿用同一脚本参数和原目录。基础版六个外部卷为 db、keys、socket、tls、memory、files，消息版另有 messages、message-keys、message-config、broker-keys。缺卷、分叉、证书异常或版本冲突时停止写入，按原备份和[套件说明](../deploy/offline/README.md)恢复。保留卷不等于备份或撤销设备，换包重跑不能当作升级。

### 无 GitHub 的任务交付与代码门禁

普通任务可以在未绑定仓库的项目中完成。用已授权的 Agent 读取、认领并启动一张备货任务。按目标库存算出缺口，报告进展后将完整的小型 CSV 写入对应验收项。用 `context` 核对完成状态，再从 `evidence` 的 `Outcomes` 取回 CSV，检查顺序、数量和合计。只返回执行电脑上的本地路径，其他会话可能打不开。大文件应另验约定的附件交付路径。

代码任务可以先记草稿。仅有本地 Git、添加远端地址或填写仓库网址都不足以就绪。先完成 [GitHub 仓库绑定](external-agent-login.zh-CN.md)，再核对工作分支、目标分支及基线。完成时按[交付协议](../api/delivery.zh-CN.md)核实真实 PR 和合并提交。其他托管服务的兼容性未验证。

在 Windows 上使用可丢弃的 PostgreSQL 17，将 `WUMODE_TEST_POSTGRES` 指向该测试库，`WUMODE_TEST_BUSINESS_EXE` 指向已安装的可信 CLI 绝对路径。运行以下命令，确认两项都通过且日志含 `Unbound project`，跳过不计通过。

```powershell
go test ./cmd/core -count=1 -v -run '^(TestBusinessSessionCLI|TestOwnerSessions)$'
```

第一项在临时 HTTPS Hub 验证无仓库交付、重复提交、另一会话取回原文及代码卡准备被拒。第二项在隔离库验证代码合并门禁，使用模拟的托管服务响应。两项均使用测试数据。另行记录真实 Agent 操作、实际仓库合并和新设备配对各自的结果。

## 5. 改动后同步哪些地方

| 发生变化 | 同步内容 | 最少复核 |
| --- | --- | --- |
| 服务选项、网络或提示词 | `plan.mjs`、安装指南、站点状态表与控件 | 中英文、组合顺序、撤销勾选、空选、缺项、键盘与手机复制 |
| 标签、附件名、兼容关系、签名人 | `releases.mjs`、`setup.ps1`、同版清单和官网配套规则 | 测试草稿、不兼容、摘要错误、缺包及回退。核对安装设备签名 |
| 镜像、卷、初始化或恢复 | 构建脚本、Go 安装器、Compose、[套件说明](../deploy/offline/README.md) | 四包重测，核对升级边界、隔离、数据与授权 |
| 仅改文档 | 文档地图、相关指南与站点使用的副本 | `npm run docs:build`、`npm run docs:check`、相对链接及示例。若改了随附指南，重新核对其摘要 |

代码变更另跑 `npm run check` 及受影响的专项检查。通过 PR 记录实际命令、结果、未覆盖范围和合并提交。保留每次交付的已核验材料，避免验证记录和下载版本错位。

## 在线核对运行实例

在工作区设置打开「服务与连接」里的「自托管 Hub」。点击「核对服务器」只重读这一部分。离线套件显示运行中 Core 的提交短号，可对照包内 manifest.json 的 Revision。未注入版本的旧镜像显示未知。文件状态只检查当前位置可访问性，写入请到文件存储单独测试。Memory 检查本地 Git、受管提交、待写入项和索引，不包含任何经验内容。证书按服务启动时加载的证书判断有效期，反向代理入口需独立检查。客户端是否信任仍由客户端核对。

有现成受保护的所有者会话时可从同一 HTTPS 来源读取 `GET /owner/maintenance`。请求使用现有所有者会话，响应禁止缓存。不要抄出 Cookie。不要使用 Agent 令牌。无权访问或超时后先恢复登录或服务，不得沿用旧状态。服务返回 401、403 或 503 时不使用响应体中的历史值。

|字段|含义|
|---|---|
|checked_at、revision|本次检查开始时间和可选的完整提交号。超过五分钟、时钟明显超前或时间无效时重新检查。|
|files|reachable 表示当前存储可访问，unavailable 需核对挂载和存储设置。|
|memory|indexed 为可写且索引一致。pending、read_only、unavailable 分别提示同步未完成、只读、不可用。external 与 not_configured 不证明外部索引就绪。|
|certificate、expires_at|within_validity、renew_soon、outside_validity、unknown。14 天内到期即提示续期。无法观测时省略截止时间。|
|backup|check_on_host。Core 不持有主机归档及其密钥，无法确认最后一次备份。请在主机按原套件说明运行 --backup-status，单独演练还原。|

升级、备份、诊断和恢复按[套件说明](../deploy/offline/README.md)选择正确的模式。开发验证时可在隔离环境给 [smoke.py](../deploy/offline/smoke.py) 添加 `--server-status`，核对首次启动与重启后的匿名拒绝、授权响应、桌面与窄屏，以及无权访问、服务异常、过期和重试。
