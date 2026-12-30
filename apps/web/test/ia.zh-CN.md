# M1 入口与项目历程的本地回归

在仓库根目录构建候选版，使用有 Edge 的 Windows 环境。测试在独立浏览器上下文中拦截应用请求。无需登录或连接真实项目。

```powershell
npm run build -w @wumode/web
node --test apps/web/test/ia-features.test.mjs apps/web/test/history-pages.test.mjs
node apps/web/test/board-navigation.browser.mjs
node apps/web/test/calendar-workspace.browser.mjs
try {
  $env:WUMODE_IA_TEST = "1"
  node apps/web/test/home.browser.mjs
  $env:WUMODE_IA_TEST = "timing"
  node apps/web/test/home.browser.mjs
} finally {
  Remove-Item Env:WUMODE_IA_TEST -ErrorAction SilentlyContinue
}
```

时间从导航开始算到首页项目行、任务输入和快记选项同时出现。预热后交错测量两组各十次，分别取中位数。对照组关闭三个入口开关，仍使用同一份候选包。这个对照无法测出与旧包相比增加的下载时间。记录个人记忆、想法、变更接口是否在点击前被调用。

## 开关与回退

开关只影响当前浏览器和站点。逐组设置，先保存或取消编辑，再刷新。设为 `off` 关闭，设为 `on` 开启。不要清除站点数据。历程单独试用并核验 N25–N30，未核验前不发布。

| localStorage 键 | 关闭后检查 |
| --- | --- |
| `wumode.ia.history` | 概况隐藏历程，仍能看项目动态、交付与变更来源。查看概况不读历程。 |
| `wumode.ia.projects` | 关闭概况快捷入口及关联跳转。项目菜单和原想法关联操作保留。 |
| `wumode.ia.memory` | 关闭新增导航、搜索动作和写笔记入口。由首页原入口核对同一条笔记和版本。 |

草稿按原会话和保存目标保留。浏览筛选独立于保存位置。合并日期按伦敦时区分组，交付和操作按本地时间展示。搜索只使用既有合并索引。筛选日期只涉及已载入记录。项目动态仅能在最近 500 条中筛选。

## 需另行验证的环境

浏览器回归使用模拟数据和浏览器视口。双版本检查用本机独立回环端口和真实 Service Worker。将环境变量 `WUMODE_OLD_PWA` 设为可信旧包的 `calendar-dist` 目录，运行 `node apps/web/test/ia-pwa.browser.mjs`。旧页保留草稿和未确认请求，切换资源版本、断网再恢复，核对 ID、请求体与最终条数。模拟服务按 ID 去重，检查恢复后没有新增提交。另在手机和读屏环境检查触控、焦点和浏览器缩放。不要使用生产数据演练。测试脚本中的放大采用 CSS 缩放。
