# 从空配置检查发行物

适用于 Hub #469。每次重建先记下仓库提交、平台、构建命令和验证结果。只分享组件名、开关状态和失败步骤。不要附上设备地址、目录、配置原文、配对材料或浏览器会话。

## 空配置应有的行为

|范围|如何判断|
|---|---|
|Core 和 PWA|运行 `/core integration-config`，未配置时 GitHub App、Webhook、Memory 和定期同步均为 disabled。此命令只检查集成配置，不验证数据库或业务可用性。|
|Memory|本地 Git 只显示提交。远端读取成功后，仅当 GitHub App 能按已配置的数字 ID 核实仓库时，才显示该提交下的原文链接。无法核实则保留正文和提交。路径来自授权文档，项目仓库和浏览器均不指定目标。|
|家庭日历|通用镜像不挂载 Messenger 目录。仅在需要时单独提供受保护的 producer 和 collections.json，并将 WUMODE_COLLECTION_TIMEZONE 设为来源的 IANA 时区，如 Asia/Shanghai。旧 WITCHUP_ 前缀仍可用。缺少文件跳过导入，缺少时区或与已有记录冲突时检查日志并修正配置。不要删除旧提醒重建。|
|提醒时刻|检查收集日前一天当地 19 点和收集日零点，分别转成 UTC。跨越时钟调整时，两者间隔可能并非五小时。不存在的民用时间拒绝导入。|
|部署与模板|根 Compose 仅供开发数据库使用。deploy/pi 中的 ARM64、Tailscale、指定数据目录是该方案的条件。备份定时器采用原有伦敦时间，WebDAV 需要另行配置。通用安装不得自动启用这些主机服务、监控或家庭集成。|
|保留项|Go 模块路径、版权、历史仓库迁移和 compat 别名承担构建或兼容职责。变更日志依据既有 API 按伦敦日期分组，不能据此推断日历时区。测试夹具不进入运行包。|

## 复跑

在独立工作树执行以下命令。浏览器测试用独立仓库响应夹具，拦截并检查外部 HTTP 请求，同时验证切换到本地源、拒绝、断网与恢复。它不访问真实用户的私有仓库。

```sh
npm ci
npm run check
WUMODE_MEMORY_ACCESS_TEST=1 npm run test:home -w @wumode/web
go test -count=1 ./cmd/core ./internal/compat ./internal/adapters/githubapp -run 'CollectionZone|WasteClock|MemoryBlobURL|IntegrationConfig|MemorySourceDisabled|MemoryPinned|SlugAndRepoAliases'
```

PowerShell 下先设置 `$env:WUMODE_MEMORY_ACCESS_TEST="1"`，再单独运行浏览器命令。常规检查中的 `apps/web/test/distribution.test.mjs` 扫描应用和部署入口的固定地址。另核对构建后的 PWA、镜像内文件和实际挂载。静态检查不能证明网络隔离，也不能替代新设备安装。

## 相邻组件的责任边界

下表为本次只读检查的源码版本。发行时应对照实际随包版本复核，未将相邻仓库的工具打入 Hub。

|组件及提交|发现和处理|
|---|---|
|Cli 62254e6|checkout.go 的历史仓库映射用于旧名称识别。保留并在新设备接入时核对实际绑定。|
|Messenger 2b989f6、Supervisor 5995446|两处 production/collections_feed.py 仍有固定爱尔兰时区断言。相应组件维护者需在独立发行该导出器前按来源配置验证。通用 Hub 不分发、不运行此脚本。Supervisor 的监控示例含样例网络目标，不作默认配置。|
|Deck a156866|安装和更新程序含上游发行来源，测试与工具也有仓库标识。由 Deck 维护更新来源校验，Hub 安装无需 Deck，也不继承其仓库绑定。|

上述结果不覆盖真实家庭推送、外部 GitHub App 联网、两种架构的完整离线安装或新用户试用。
