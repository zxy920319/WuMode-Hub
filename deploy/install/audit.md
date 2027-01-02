# 核对 WuMode Preview 发行与实际运行

在已安装 WuMode 的 Windows x64 设备上，从 Hub 仓库根目录执行。需要 Git、Go、PowerShell 7.5 以上、Node 24 或 26，以及 GitHub 和官网的公开读取权限。

```powershell
node deploy/install/audit.mjs D:\release
```

命令读取 GitHub 的 main、标签和发行记录，核对本地附件、官网清单、中英文下载页、本机程序和已有的树莓派 5 观测。它只向标准输出写 JSON，不调用下载包内的程序，不连接 SSH，不发布、安装、切换、发通知或改变证书信任。采用现有安装器的发布者指纹，验签失败时报告缺口。

## 输入

将三个仓库当次 Preview 的全部原始附件分别放到发行目录的 `Cli`、`Deck` 和 `Hub` 子目录，保留原名。不要把不同批次解压到一起。命令用 GitHub 提供的 SHA-256、下载清单和扫描报告核对文件，读取 MSI 产品版本、Go 编译信息、安装向导和套件内层清单。扫描报告只代表发布者当次检测结果。

在构建前和切换前各运行一次 `node deploy/install/audit.mjs --heads`。输出是五个仓库的 main 完整提交号。两次结果分别存入发行目录下 `observations.json` 的 `build` 和 `beforeSwitch`。以下是字段示意，空值会报告证据缺失。

```json
{
  "build": {"cli":null,"deck":null,"hub":null,"messenger":null,"website":null},
  "beforeSwitch": {"cli":null,"deck":null,"hub":null,"messenger":null,"website":null},
  "running": {"hub":null,"messenger":null},
  "memory": {"gitHead":null,"head":null,"active":null}
}
```

- `running` 使用目标树莓派上正在运行的两个容器的完整镜像修订号，取自 `org.opencontainers.image.revision`。不以标签、暂存镜像或健康检查代替。
- `memory` 依次取自同一次 `/core memory-status` 的 `Local.GitHead`、`Local.Head` 和 `Index.Active`，核对树莓派本地 main。无需访问备份分支。
- 命令从 PATH、Deck 进程与已安装的 components.json 核验独立 CLI、Deck 和内置 CLI。官网版本取自 revision.txt。历史快照不能用今天的 main 补填。树莓派与两个阶段的输入由执行者按原授权采集，检查器无法证明采集时间或来源。

## 读报告

退出码 0 表示证据齐全且一致。退出码 1 时先看 `issues` 中的组件与原因。网络中断、附件损坏或资料缺失时保留两个阶段的原始记录，恢复后重跑。若 main 前移，从最新完整主线重建、重新验证并记录新一轮观测。Memory 单列，索引不一致时整体检查失败，但不改变 `softwareCurrent`。

`selections` 分列仓库离线快照、动态选择、官网、Preview 和正式渠道。源码快照允许显式标明 Hub 尚未构建，已发布安装向导必须包含四套 Hub 包。动态选择复用 selectPreview，只检查最新预发布，避免旧包掩盖损坏。正式渠道只列出最新非草稿正式标签，不对该渠道的附件作通过声明。

复测用 `node --test deploy/install/audit.test.mjs`。CLIENT-077 的对照批次为 cli-2026.12.31-2、v0.1.80 和 hub-2026.12.31-2。原先逐仓查看标签、逐包对照摘要和签名、比对页面与设备版本，现在一次汇总。附件准备和受保护的设备观测仍需独立完成。旧批次附件通过不代表后续 main 已发行。
