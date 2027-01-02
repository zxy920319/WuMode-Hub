# Memory 目录迁移与离线恢复演练

仅限隔离环境。树莓派 5 的本地 main 继续提供生产原文。演练使用临时工作区、无远端的临时裸库、独立 PostgreSQL 17 和新卷。没有生产切换命令。安装包发布、生产切换与清理均需单独安排。

## 复现

在独立测试机上将 WUMODE_TEST_POSTGRES 指向可销毁的 PostgreSQL 17，将 WUMODE_TEST_DRILL_CONTAINER 设为同一个测试容器的名字。测试需要本地 Git 生成旧库样例。运行：

    go test ./cmd/core -run '^TestMemoryWork$|^TestDirectoryKitOffline$' -count=1 -v

检查日志中的两次 isolated restore。没有设置容器时不会执行数据库导出恢复，不能用这次结果验收。迁移子测试只允许 core_test_ 临时 schema。测试结束清理临时数据，输出只供样例核验。

1. 只读预演核对旧状态、源与目标、待处理写入、容量和差异。Inspect 按固定提交读取 registry 和 data 的原始 blob，包含 YAML、Markdown 与附件。路径映射到 SHA-256，报告 missing、modified、added。遇到链接、子模块、路径冲突或超限时停止。每次最多 65536 个文件、128 MiB 原件，索引另有 32 MiB 限制。真实操作还需另查可用空间，预留暂存、备份、数据库和恢复副本空间。
2. 在隔离副本停止外部编辑、同步与所有写入。确认 Writable 为假、Pending 为空、GitHead、Head 和 Index.Active 与预演提交一致。保存裸库全量副本、数据库、配置、遗忘卷。原库包含历史归档。数据库保留权限、个人业务、回执与修订。分别保护密钥和备份。恢复到空库并复核后再继续。
3. Export 在同一私有父目录暂存并复核字节，目标只允许不存在、空目录或逐项完全相同。中断后从固定提交再跑。演练在隔离数据库记录 archive_commit，按已有经验回执定位历史版本，不生成新业务修订。停用旧源配置与作业，仅指定 WUMODE_MEMORY_DIR。先在没有外部写入口的进程核对项目和共享可见 ID、路径、历史、引用、附件与遗忘结果，再考虑开放写入。
4. 开写前可停止目录进程，复核旧库状态并恢复原绑定。开写后须先停写并另存当前目录、数据库、配置、撤销和遗忘状态。逐项核对新增、修改与删除，保留删除意图及新权限，冲突由负责人确认。对账完成前保持冻结，禁止旧库覆盖、整库倒灌或双写。样例只演练保存和比对，不自动合并。

## 无 Git 的离线安装

用 Linux 静态编译的当前 Core 建立本地测试镜像，基础为 scratch，只放 /core，入口为 /core，用户为 65534:65534。预载 postgres:17-alpine，将 WUMODE_TEST_DIRECTORY_IMAGE 设为测试镜像名。运行：

    go test ./cmd/wumode-setup -run '^TestDirectoryKitClone$' -count=1 -v

安装器在新卷创建 /memory/library，原有卷缺失时停止。项目登记使用持久化文件操作，启动可续办。状态应为 source=directory、ready=true，活动版本与目标一致。停机后配套备份将 DIR1 目录归档和 PostgreSQL dump 一起加密，合计上限 128 MiB。外部文件、消息数据和额外状态卷需完整离线备份。仅恢复到新卷，恢复副本撤销旧设备访问。保留原安装包、原卷、恢复密钥和实例目录。旧 Git 包用原安装包在隔离环境恢复后再演练迁移。

未核验生产规模、真实磁盘余量、外部作业停写、整套发行包和浏览器往返。生产变更前需与安装及前端负责人复核同一 main、真实权限矩阵、全部业务卷和回退清单，另获授权。
