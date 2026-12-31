<img src="assets/wumode-hub.svg" alt="WuMode Hub" height="76">

# WuMode Hub

[English](README.md) · **简体中文** · [快速开始](#快速开始) · [官网](https://wumode.com/zh/)

**WuMode 的协作与管理中心。**

WuMode Hub 是一个自托管的工作空间，集中管理项目、需求、关键决定和 AI 参与的工作。在这里，你能看到最初的目标、负责的人和 Agent，以及证明成果已经交付的记录。

开启新对话时，接手者可以查到已经做出的决定、交付的成果和仍未解决的问题。你也能从一项成果追溯到它原本要满足的需求。

## 关于 WuMode

**WuMode 是一个独立于特定 AI 模型的个人智能工作环境。** 无论更换模型、电脑，还是开启新对话，你的知识、决定、工作方法、项目历史和执行任务的能力都应当留在自己手中。

### 超越模型的智慧

**AI 可以更换，而你积累的智慧始终留存。** 你可以和一个 AI 完善想法，委派另一个 AI 在电脑上执行，用手机核对结果，再把经验存入 Memory。几个月后，即使换了模型，新的 AI 也能根据你分享的记录继续工作。

| 核心原则 | 含义 |
| --- | --- |
| **模型可替换** | 更换模型或服务提供方时，已有成果可以保留。 |
| **角色可延续** | 接手的 Agent 能知道自己负责什么，以及怎样才算完成。 |
| **技能有版本** | 有效的工作方法可以保存、测试并持续改进。 |
| **知识在授权内共享** | Agent 可以在你允许的范围内复用以往的经验。 |
| **关键决策可追溯** | 重要决定的原因、证据与后续影响有据可查。 |
| **自主权靠实证赢得** | 你根据实际表现决定委派范围，Agent 不能自行扩大权限。 |

### 无界面操作

WuMode 的设计目标是让获得授权的 Agent 通过正式 API 和命令行工具发现能力、读取上下文、执行操作、跟踪进度、恢复中断并验证结果。即使关掉浏览器，日常工作也应能继续，无需模拟点击。你可以管理和撤销授权。

## 核心能力

- **想法与规格。** 先记下想法，需要共同依据时再发布需求。
- **任务归属。** 分配工作，查看每次执行的进度、阻碍和交接情况。
- **项目知识。** 在授权范围内，从 Memory 取回与当前工作有关的资料。
- **交付证据。** 对照验收条件查看测试结果、改动和合并记录，单独核对部署情况。

## 系统架构

```mermaid
flowchart LR
    Web[React 网页与 PWA] --> Core[Go 核心服务]
    Agents[AI 智能体] --> Client[WuMode Client] --> Core
    Core --> DB[(PostgreSQL)]
    Core <--> Memory[Memory 索引与 Git]
    Core <--> Deck[WuMode Deck]
    Core --> Messenger[WuMode Messenger]
```

[网页工作区](apps/web/README.md)和已授权的客户端通过[核心服务](api/README.md)访问项目。核心服务检查权限，在所有者模式下将项目状态保存在 PostgreSQL 中。

上下文编译器会选取调用方有权读取的需求、决定和执行记录。交付代码时，Hub 还会核对仓库和目标分支，帮助审核者区分已提出的改动和已合并的成果。

## 快速开始

自托管请参阅[安装指南](install.md)。如需先在本地预览，请准备 Go 1.26.8、Node.js 24 或 26 以及 Python 3，在仓库根目录运行以下命令。

```sh
npm ci --ignore-scripts
npm run check
npm run dev
```

不设置所有者配置，打开[本地预览](http://127.0.0.1:8080)。若页面未加载，可检查[服务就绪状态](http://127.0.0.1:8080/api/v1/health/ready)。预览数据只保存在内存中。长期使用请配置[所有者模式、HTTPS 和 PostgreSQL](api/README.md)。

<details>
<summary>验证与可选集成测试</summary>

`npm run check` 构建 PWA 和 Go 包，运行 Go、网页、迁移及 MagicMirror 测试，并检查历史规格。

- 用 `WUMODE_TEST_POSTGRES` 指向一次性 PostgreSQL 17 测试库。浏览器、迁移与恢复参数见 [CI 配置](.github/workflows/go-core.yml)。
- Windows 远程 CLI 测试在 WuMode-Cli 中运行。使用 Docker Linux 容器，设置 `WUMODE_TEST_REMOTE=1`，并将 `WUMODE_TEST_HUB_ROOT` 指向本仓库。
- 使用 `MI_ACCEPTANCE` 验证 Memory 归档时，另将 `WUMODE_TEST_CLIENT_ROOT` 指向含有 `cmd/wumode` 的 WuMode-Cli 绝对路径。

</details>

## WuMode 产品体系

![Hub 协调工作，连接 Deck、Client、Memory 和 Messenger](assets/wumode-ecosystem.svg)

| 组件 | 定位 | 职责 |
| --- | --- | --- |
| **WuMode Hub** | 协作 | 管理项目、需求、决定与交付证据。 |
| [WuMode Deck](https://github.com/zxy920319/WuMode-Deck) | 执行 | 连接电脑、本地资源与 AI Agent。 |
| [WuMode Client](https://github.com/zxy920319/WuMode-Cli) | 接入 | 为 Agent 提供命令行接口和官方 Skills。 |
| WuMode Memory | 知识 | 保存知识、经验和工作方法。 |
| [WuMode Messenger](https://github.com/zxy920319/WuMode-Messenger) | 通信 | 投递通知并在设备间同步状态。 |

---

**文档与贡献** · [文档地图](docs/README.md) · [Agent 接入](docs/external-agent-login.zh-CN.md) · [树莓派部署](deploy/pi/README.md) · [贡献指南](CONTRIBUTING.md)

**恢复与迁移** · [数据库恢复](deploy/pi/workspace-transfer.sh) · [含私人文件的树莓派恢复](deploy/pi/recovery.sh) · [离线 SQLite 迁移](cmd/legacy-import/README.md) · [桌面版历史源码](https://github.com/zxy920319/WuMode-Hub/tree/9a44915d396a65cb0e0f7b1fd0bbadae5da4356f)

本版本的第一方作品采用 [MIT + No Capture License 1.1](LICENSE)（`LicenseRef-MITNC-1.1`），属于源码可用许可。第三方材料保留各自许可，历史版本以随附许可为准。参见[第三方声明](THIRD_PARTY_NOTICES.md)。
