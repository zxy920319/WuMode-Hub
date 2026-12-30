# 按操作核对项目

在项目概况展开「下一步」，可选择记录目标、自己打开 AI 或从 WuMode 派发。项目概况不自动发起派发或调用模型。复用已有任务时，按编号打开原任务查看证据。无法使用 CLI 时可复制只读核对要求。选择「仓库保护与电脑状态」后，按实际操作查看结果。项目偏好由 project-summary 和 savePolicy 单独读写，偏好不证明仓库保护生效。

## 浏览器读取

沿用 POST /owner/assistant 的本人会话和 CSRF 校验。action 为 projectHealth，projectId 为当前项目，operation 可取 record、repository、manual、hook、development。设备操作传入 list 返回的 deviceId。缺少设备时仍可记录。撤权后指定原设备返回 403。

返回 project_id、device_id、operation、expires_at 和 checks。每项含 code、scope、operation、state、source、observed_at、revision、reason、next_action。时间为 Unix 秒，revision 对应绑定版本。状态为 ready、attention、blocked、unknown 或 not_applicable。超时后重新读取。检查不授予工具权限。

- repository 分开列出 PR_ENFORCED 和 TICKET_ENFORCED。仅对 GitHub App 已选仓库使用原有只读权限，核对绑定和目标分支及其生效规则。off 表示分支未保护，active 表示读到交付需 PR 的生效规则，仍需核对例外权限。受保护但无法确认具体规则时为 unknown。
- 对 wumode/ticket-v1，unbound 表示没有限定状态来源，mismatch 表示与 App 身份不符，configured 只代表来源配置匹配。还需试点核对拦截和放行样例、例外权限，不能据此宣布强制验票。
- manual、development、hook 只返回当前操作相关的设备检查。没有摘要权限或新鲜报告时，不从项目偏好推测设备状态。只读评审的可用性单独显示。

## Deck 的可选报告

POST /assistant/v1/readiness 沿用当前配对的 Authorization、Origin、projectId、deviceId、instanceId、leaseId 和全新 requestId。handoff 数组直接使用 WI-119 的 readiness.handoff，每次 1 至 4 项，同一操作和绑定版本。只接受当前授权、未撤销、租约有效、已允许摘要的项目。报告不会续租或触发执行，旧客户端的 register 和 renew 无需新增字段。

每项仅含 code、operation、state、observed_at、revision。允许 PROJECT_MATCH、TOOL_APPROVED、CLIENT_COMPATIBLE、HOOK_WORKING。仅在当前 Hub 进程中使用，最长有效 60 秒，重新配对、换租约、变更读取授权或绑定后重新核对。不要传工具输出、路径、会话标识或对话内容。当前 Deck 仅在本机生成此摘要，未经授权不上传。

## 回归入口

构建 PWA 后，在桌面和触屏环境分别以 WUMODE_SETUP_TEST=desktop 和 WUMODE_SETUP_TEST=mobile 运行 npm run test:home -w @wumode/web。隔离 PostgreSQL 的 TestAssistant 覆盖设备接收与回读。TestReadProtection 使用独立规则样例。真实设备授权与真实交付验收另行核对。

## Doctor 与受保护的 Cursor Hook

在项目健康检查中选择会话发现及已连接的电脑。电脑需有有效租约、项目摘要权限、Deck 上独立启用的本项目 Hook 修复和已核实的 Client。用户在正常 Cursor 环境执行 `wumode doctor protect --for hook` 才能保护当前注册。缺少任一能力时保留手动交接。

浏览器使用原本人会话和 CSRF 的 POST /owner/assistant。doctorStatus 读取本项目、电脑的最近运行。doctorCheck 只检查注册与事件，不恢复文件。doctorRepair 在用户明确操作后恢复丢失的受保护注册。doctorRefresh、doctorResume 和 doctorCancel 分别核对、继续或取消原运行。使用 projectId、deviceId、requestId（原运行 UUID）和 dispatch（本次操作 UUID）。收到请求后保留原键，结果不明先查记录。仅在原宿主产生新事件后继续复验，不能将 pending 或 awaiting_event 当作恢复成功。

Deck 在 reconcile 发现 doctorVersion 1 后，可在已授权项目的 register 或 renew 声明支持，沿用当前 leaseId。仅返回当前授权及租约内的一分钟有效请求。POST /assistant/v1/doctor 在原设备和租约下回报 run_id、command_id、状态、受限原因、回退及实际时间。无外部文本、任意命令或登录信息。记录由现有 assistant_events 和本机 Client 的受保护日志保存。断线后通过原编号核对，既有能力缺失时不改派。
