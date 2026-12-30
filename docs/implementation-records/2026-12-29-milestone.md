# Milestone 集中交付与复跑记录

对应 WuMode Hub #574、Spec 第 2 版。联验使用 #582 合并版 `813d9fccfe80ac4cfd9591ebc187acdd0e5c35e7` 加 #583 的测试、回执和焦点修复。开发这些功能时，#574 是普通父卡，仍逐票走仓库原有 PR 门禁。

## 怎么用

1. 用户在现有父卡填写 Goal 和验收条件，把类型改为 Milestone。后代默认归最近的 Milestone。普通分组照常展开，内层 Milestone 合验后向外层交一份结果。
2. 负责人把需求版本、接口约定、环境和验证方法记入基线。代码项目逐仓确认保护规则，从目标分支准备集成分支。示例为 `main → milestone/M`。无代码时直接核对交付物。
3. 每位执行者在独立目录和任务分支工作。按本票 AC 自检，代码票提交单测、提交号和改动路径，用 `complete` 的 `milestone_result` 交接。执行结束，负责人串行把任务分支合入集成分支。按 #618 的更新，普通代码票经 `milestone_integrate` 核实后正常完成，非代码或存量已集成票可用 `complete` 的 `milestone_child` 完成。里程碑另行合验。仓库要求内部 PR 时按保护规则提 PR。下游从已核实的集成结果继续，显式规定等合并或部署的依赖仍要等。
4. 负责人查看 `milestone_progress`。例如 23/23 只表示全部交出，待集成时仍有缺口。可合验后同步目标分支，对同一候选跑集成、E2E、构建、回归和 Goal 预检。逐仓登记候选，默认每仓开一份从集成分支到 main 的 PR，按原保护要求合并并回读。内层只交给外层。部分仓库失败时只补缺失的仓库。
5. 负责人按原 Goal 在要求的环境复测。用 `milestone_review` 记录缺陷并退回原票，接口冲突和漏拆由负责人协调，新增需求由用户决定。通过后用 `milestone_close` 集中收口。明确要求本人验收或运行版本时需对应证据。回执丢失先查进度与历史，再按原请求键重试。

详见[卡片和归属](../../api/board-properties.zh-CN.md)及[基线、Git 和交接请求](../../api/delivery.zh-CN.md)。已授权 CLI 使用同一设备和项目参数。把以下请求的 UUID 换为卡片 ID，在标准输入交给 `manage` 即可只读检查。

```json
{"kind":"milestone_progress","ticket_id":"<UUID>"}
```

## 复跑

Windows、Go 1.27.5、Node 26、PostgreSQL 17、Git、Chrome。CLI 使用本机编译版 `0de1113ebf3258bcce3c01dc0ba9058841b2235a`。在仓库根目录执行，预先让 `WUMODE_TEST_POSTGRES` 指向可建临时 schema 的隔离数据库。CLI 测试创建临时用户目录，连接测试用 TLS 服务。不要指向生产库。

```powershell
npm ci --ignore-scripts
npm run docs:build
npm run check
$env:WUMODE_TEST_BUSINESS_EXE = (Get-Command wumode).Source
$env:WUMODE_TEST_MILESTONE_NEXT = '1'  # #618，使用支持 next 的 CLI
go test -count=1 -v ./internal/milestonegit ./internal/adapters/postgres ./cmd/core -run 'TestNestedMilestoneCandidate|TestMilestoneManualCheck|TestLocalPreparation|TestSerialIntegration|TestUserScenario|TestDeviceTicketMatrix|TestBusinessSessionCLI'
$env:WUMODE_TEST_OWNER_BROWSER = '1'
$env:WUMODE_TEST_CALENDAR_BROWSER = '1'
$env:WUMODE_TEST_FIRST_GOAL = '1'
go test -count=1 -v ./cmd/core -run '^(TestOwnerSessions|TestCalendarBrowser|TestFirstGoalBrowser)$'
```

检查测试名下有 PASS。未配置数据库、可执行文件或浏览器时，跳过的用例不能计为已验证。下表的“矩阵”指 TestDeviceTicketMatrix，CLI 指 TestBusinessSessionCLI。

| 场景 | 用例与观察 |
| --- | --- |
| MS-01 | 矩阵 milestone 和浏览器。转换保留票号和要求，移动、嵌套、转回后按最近祖先重新读取。普通树无继承。 |
| MS-02 | 矩阵 milestone_code_checkout 和 result_handoff。22/23 指向 TWO-003，23/23 仍待集成，集成后可合验。失败单测被拒绝，最终逐一读回 23 张子票和父卡。 |
| MS-03 | 矩阵 milestone_baseline、milestone_code_checkout 和 CLI。下游在上游集成后读到提交号。换会话保留 Goal、AC 和成果历史，显式 merged、deployed 依赖未放行。 |
| MS-04 | 矩阵 milestone_code_checkout。两份代码贡献共用一条合并证明，成功请求及其重放共读取一次 PR 详情。缺贡献、错误目标及过期清单被拦。其他 Git 核查另计。 |
| MS-05 | CLI 和 TestUserScenario。A 端本地读回一致，B 端缺文件，同端观察无法通过。退回原票后由另一会话补交，B 端逐字节一致才合验。A、B 是临时目录，未使用两台物理设备。 |
| MS-06 | CLI 与浏览器。断开已提交响应后重放，整改前后各保留一个成果。重启服务后 Web 接口与 CLI 记录一致。矩阵拒绝只读写入及旧版本，浏览器覆盖取消、错误保稿和恢复。390 与 1280 像素宽度下，键盘展开证据后主动触发刷新，焦点和展开状态均保留。 |
| MS-07 | 矩阵 milestone_recovery、milestone_code_checkout 和 TestMilestoneManualCheck。无代码可收口。缺 Goal、分组证据或本人确认时无法自动通过。 |
| MS-08 | TestLocalPreparation、TestSerialIntegration 和矩阵。真实临时 Git 裸库、独立工作区产生两次内部合并，重试无额外合并。前移、冲突、强制 PR 均拦截。矩阵另用两个设备身份交出代码。 |
| MS-09 | 矩阵和 TestNestedMilestoneCandidate。第二仓核实失败保留首仓证明，恢复仅补第二仓。内层两项经验证后外层只计一项，外层收口后四卡完成。候选测试拒绝内层重复指向 main。 |
| MS-10 | 矩阵 milestone_recovery 和 CLI。另一身份读回原票整改、跨模块协调、漏项、新需求与待发布的责任。缺运行证据不能宣告可用。 |

GitHub API 的故障、核验次数和跨仓恢复使用 HTTP 替身。开发 PR 在真实 GitHub 上逐票合入 main，见 [#472](https://github.com/zxy920319/WuMode-Hub/pull/472) 至 [#479](https://github.com/zxy920319/WuMode-Hub/pull/479) 及 #583 的工单证据。未在真实仓库制造故障或执行样例汇总 PR，未改保护规则，未部署。
