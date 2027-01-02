# 已授权用户的六条核心流程

用户回来后能继续工作，接手的 AI 能沿用正确的决定，最终成果能取回并核验。这是 #662 对《产品愿景与宪章》中 Intelligence beyond the model 的六项检验。依据为 Hub 入口第 8 版、共享正文第 12 版（b34a0493）。按用户结果判断通过，避免用在线标记、命令退出码或任务栏状态代替交付证据。

| 流程 | 可观察的结果和反例 | 主要入口 |
| --- | --- | --- |
| 互联 #665 | 同一设备授权下，原生 Deck 接单、调用本地模型并写入 Reviewed。Client 在另一个会话修改同一任务，原会话读回版本。另用配对测试核对真实 Client 交换。 | TestDeckClientJourney、TestDeckBrowserPairing、TestPairingExchangeVerdict |
| 持续使用 #665 | 在临时库把授权时间调到 25 小时前并让接收器租约过期。新进程处理第二张任务，每张只产生一次效果。切项目、换对话、恢复连接后复查身份。撤权后旧请求失败，另一设备正常。 | TestDeckClientJourney、TestBusinessAccess、TestBusinessSessionCLI、Deck 的三个原生用例 |
| 简单任务 #666 | 无仓库、无 Spec、无子任务。模型从任务正文算出红杯补 9、青杯补 4、白杯不补。另一会话经 files 取回并解析 CSV，合计 13。错误版本返回 404，撤权后返回 401。桌面及触屏首个目标入口另测。 | TestBusinessSessionCLI、TestFirstGoalBrowser |
| 复杂协作 #667 | 想法关联 Spec，代码任务依赖正例。第 2 版新增空选集，接手会话保留原结果，只验证新增反例。缺 PR 时拒绝完成，随后通过 GitHub 核验 [#547](https://github.com/zxy920319/WuMode-Hub/pull/547) 的分支、提交和 main 可达性，运行合入的判定逻辑。第三会话核对父子结果和历史。 | TestBusinessSessionCLI 中的 testMergedHandoff 与 milestone_handoff |
| 记忆 #668 | 新会话按来源、提交、适用条件和版本应用经验，重点商品补货量从 4 变到 8，普通商品维持 2。查两版历史。其他项目搜索无命中，不能引用私有来源。共享内容隐藏私有依据。撤权后禁止读写。 | TestMemoryWork/isolated_CLI、TestMemorySpaces |
| 异常恢复 #669 | 文件提交前断线，完成与进度写入后丢回执，换人时旧快照和旧执行都不能写入。检查一份版本、一次完成、一条进度。撤权后离线草稿不落库。 | TestBusinessPickupRecovery、TestBusinessSessionCLI、TestDeviceTicketMatrix |

恢复时先在 Client 查看 context、evidence 和文件版本。待同步的进度使用原会话的 sync，保留原请求编号。换会话先核对允许接续的执行编号，用 take 接续。要求已变时重新读取并确认当前快照。撤权后停止重放。

## 分层复跑

- 业务规则与模拟 GitHub 响应可离线跑 `go test -count=1 -v ./internal/adapters/githubapp -run '^TestIntegration$/^merge$/(missing_PR|branch|diverged)$'`。PR 返回 404 时结果为未知，目标错误、合并提交不可达时为失败，三者都不能证明已交付。
- 数据库层仅使用可丢弃的 PostgreSQL，设置 WUMODE_TEST_POSTGRES 后逐条运行下列命令。每次新建测试 schema。历史降级检查具体表和约束，再清除该项数据，防止后来的保护条件掩盖旧约束。
- 产品流程与真实外部联验见下方完整入口。固定样例不能代替真实 PR。核对每个目标子用例的 RUN 和 PASS，分别记录缺配置、未命中、SKIP 和失败。

```sh
go test -count=1 -v ./cmd/core -run '^TestOwnerSessions$/^unified_device_consent$'
go test -count=1 -v ./cmd/core -run '^TestOwnerSessions$/^historical_downgrade$'
go test -count=1 -v ./cmd/core -run '^TestDeviceTicketMatrix$/^competing_continuations_and_replay$'
go test -count=2 -shuffle=on -v ./cmd/core -run '^TestOwnerSessions$/(historical_downgrade|unified_device_consent)$|^TestDeviceTicketMatrix$/^competing_continuations_and_replay$'
go test -count=1 -v ./cmd/core -run '^TestOwnerSessions$'
```

## 复跑

跨端授权、接续、记忆、文件或交付门禁变化时运行相应场景，候选发布前运行下列完整入口。Windows 上准备已安装的 Client、Edge、Git、Go、Rust、Python、本地 Ollama 和完整 Hub Git 历史。仅用一次性 PostgreSQL 实例和测试数据。清除指向外部存储的 WUMODE_FILE_WEBDAV。公开 PR 核验需要访问 GitHub。脚本只读该 PR。

设置 WUMODE_TEST_POSTGRES 指向 127.0.0.1 的临时库，连接密码通过受保护配置传递。将 WUMODE_TEST_CLI_ROOT 设为当前 Client 源码目录的绝对路径。以下在 Hub 根目录运行，示例中 Deck 与 Hub 目录并列。

```powershell
npm ci --ignore-scripts
npm run build -w @wumode/web
$env:WUMODE_TEST_BUSINESS_EXE = (Get-Command wumode).Source
$env:WUMODE_JOURNEY_MODEL = 'muse-glimmer-1.5:30b'
$build = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid().ToString()))
$env:PAIR_TEST_BINARY = Join-Path $build.FullName 'pair.exe'
go -C $env:WUMODE_TEST_CLI_ROOT test -c -o $env:PAIR_TEST_BINARY ./cmd/wumode
$env:CARGO_TARGET_DIR = Join-Path $build.FullName 'cargo'
cargo test --manifest-path ../WuMode-Deck/Cargo.toml --locked --no-run -p wumode-core --lib
$env:WUMODE_TEST_DECK_EXE = (Get-ChildItem $env:CARGO_TARGET_DIR -Recurse -Filter 'wumode_core-*.exe' | Select-Object -First 1).FullName
python scripts/check_core_journeys.py
```

[完整入口](../scripts/check_core_journeys.py) 要求命中指定用例和子用例。缺配置、跳过、没有匹配、模型答案不符或 GitHub 核验失败均不能计为通过。单独调试用 `go test -count=1 -v ./cmd/core -run '^TestBusinessSessionCLI$'`，开启 WUMODE_TEST_MERGED_HANDOFF=1 才包含真实 PR 核验。未配置 WUMODE_JOURNEY_MODEL 时，单独运行的 CSV 测试使用固定数据，记忆测试不做模型判断。

## 证据边界

2027-01-01 本地联验基线为 Hub bf6f415e 加本次测试改动、Client 884c251a、Deck 0.1.83（a13c13f3）、PostgreSQL 19、Go 1.27.5、Edge 159 和上述本地模型。最终提交及检查结果记录在 WuMode #662–669。

Hub 使用临时 HTTPS 服务和独立数据库，Memory 使用临时 Git 库。进程实际重启，Hub 处理器重建，时间和网络故障由测试注入。原生 Deck 测试宿主加载隔离的配对资料。模型只接收合成任务，测试程序负责调用 Client 和生成文件。复杂任务使用已合并的受控样例，Spec 发布在隔离库中完成。不同对话使用同一本地模型的独立请求。浏览器测试和文件交付分段验证。没有在真实个人工作区操作，也没有验证整机重启、跨自然日等待、不同云提供商、官网下载、首次安装或全部界面功能。
