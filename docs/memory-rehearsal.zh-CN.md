# Memory 本地导入演练

先用 git status --short、gh pr list 和 memory-status 分别核对未提交文件、在途 PR 和在线索引。记录差异，工作区和未合入的 PR 不视为 main。用 git clone --bare --no-local 将原库读取到独立临时目录。保留源快照和旧 Hub 供比对。

运行 `python -B api/memory/rehearse.py source.git copy.git <在线索引完整提交>`。只使用受信任的本地裸仓库和专用空闲路径。比较全部分支与标签、可达对象数与摘要、main 和根树。相同树包含相同文件、稳定 ID 和注册表。已有目标只核对，不覆盖。输出只描述副本，不能作为切源批准。

隔离 Hub 中按项目授权读同一文档并测试无权项目。Idea 只在原 Hub 查询。调用 reference_status 时传入关联和实时读取的 id、version、attachment_refs 以及实时 authorized、withdrawn。无权或读取失败显示不可用，版本或附件变动时重新读取，撤回时隐藏内容。该函数不联网，不保存正文，也不模拟授权。

出错立即停止，保持现有源，检查旧索引和 Hub 读权限。重新取得快照或改用新的演练目录再跑。不要把已有差异覆盖掉，也不要用演练副本回写原库。
