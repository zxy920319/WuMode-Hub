# WuMode Hub
<!-- wumode:start -->
只读查票直接运行 `wumode brief 676 677`（替换票号），跨项目用 `wumode brief --project hub 676 677`。
Windows 的 brief 需读取用户 AppData 下的授权并联网。若宿主沙箱限制访问，首次运行就通过宿主的权限请求机制为该只读命令申请所需访问，遵守拒绝。
无需预读文件、Skill 或授权列表。查询不得认领或改票。
<!-- wumode:end -->
变更前按[执行与交付规则](docs/agent-workflow.md)核对当前要求、归属和权限。
关联票先读完整上下文，再正式认领、启动并回读。保持身份，不绕过门禁。
保护用户数据、定制与凭证，不扩权。默认只支持当前版本。
独立工作分支经 PR 合并，验证目标与结果，回写证据。未经授权不部署。
产品取舍先核对最新愿景与宪章，Memory 以树莓派 5 本地 main 为准。
网页与 PWA 设计、修改或评审前读 [交互规范](docs/interaction-standard.zh-CN.md)。
独立待办放根层，未经指定不归入改进待办表。
文档变更运行 npm run docs:build 和 npm run docs:check。
