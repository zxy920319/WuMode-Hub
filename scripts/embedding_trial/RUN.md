# 复跑 MI-F01a

使用单独的临时工作目录。Python 3.11+、NumPy、Go、Docker、Ollama。Hub 基线 bf6f6ad238b80cda810f43fd51b00098793c479a，WuMode-Cli 基线 837a4f3bb76e075412c5b67092161063bf3003b2。Go 测试通过 overlay 插入临时测试文件，保持两仓源码不变。CLI 的测试夹具替代传输，调用真实的 planRecall、knowledge 和 pack.Compile。候选来自指定问题的单次检索，额外规划词返回空列表。

1. 令 S 为当前脚本目录的绝对路径，H 和 C 分别为 Hub 与 CLI 源码根目录。所有命令从单独的空白试验目录运行，勿在生产库上操作。WUMODE_TEST_POSTGRES 指向临时 PostgreSQL 17。运行 `python "$S/fixture.py" lexical "$H"`，得到 corpus.json 与 lex.json。测试仅使用临时 schema 和连接私有表。
2. 从 Ollama 官方 registry 的 library/qwen3-embedding:0.6b 取得模型层，保存为 qwen.gguf。两端都校验 SHA256 为 `06507c7b42688469c4e7298b0a1e16deff06caf291cf0a5b278c308249c3e439`。模型权重和运行日志不提交。树莓派使用 measure.py 中的 ARM64 llama.cpp 镜像，预先拉取固定 digest，检查 18341 回环端口及 wm341-embed 容器名未占用。
3. 树莓派上准备两个独立目录 pi 和 paced，分别放入相同权重或指向权重的符号链接。复制 cases.py、measure.py 和 rank.py。仅在获准的设备上使用真实 Hub 主机名和端口（不带协议），不提供任何凭据。首选在 paced 内运行 `python3 "$S/measure.py" "$HUB_HOST_PORT" --paced`。确认无压力后才考虑在 pi 内运行 `python3 "$S/measure.py" "$HUB_HOST_PORT"`。温度达到 78°C、可用内存低于 1,800 MiB 或交换增加超 64 MiB 则终止，保留已有结果。初温高于 67.5°C 不启动。确认退出后容器已删除。双线程原始测试在百条批次安全退出，此前已保存 48 条三种输入的向量。若尚无完整 vectors.npz，停止后续评分。
4. 将 lex.json 复制到 pi 内，从该目录运行 `python3 "$S/rank.py"`。前五候选用 1/(60+排名) 融合并截取五条。将 rank.json 复制回试验根目录，同时把 pi、paced 下的 timing.json、monitor.jsonl、vectors.npz 或 queries.npz 按子目录带回。无需带回模型。
5. 电脑端在 pc1000 子目录以相同模型启动下面的临时服务。服务就绪后运行 `python "$S/measure.py" pc`。退出时停止本次创建的容器。模型输入为固定合成短文，批量测量追加序号防止重复输入。

```sh
docker run --rm --name wm341-pc --cpus 4 --read-only --cap-drop ALL \
  --security-opt no-new-privileges -p 127.0.0.1:18341:8080 \
  -v "$MODEL_FILE:/model.gguf:ro" ghcr.io/ggml-org/llama.cpp@sha256:f5a0ce219f7923ece9c23dbfef6cce3115dbd70339092d8e442cc47066b83343 \
  -m /model.gguf --embedding --pooling last -t 4 -tb 4 -c 2048 -b 512 -ub 512 -np 1 --host 0.0.0.0 --port 8080
```

6. 回到试验根目录，在电脑临时服务停止后运行 `python "$S/offline.py"` 核对词法回退和模拟撤权。运行 `python "$S/fixture.py" compiler "$C"`。确认 arms.json 中只含合成材料。在回环地址的 Ollama 上准备 muse-glimmer-1.5:30b，实验摘要为 3f2693b5ab12fd2daa553a1ea6f1866cde3c0e3687283c31a637ffdff82e2edf。依次运行 `python "$S/muse.py"` 和 `python "$S/muse.py" --chat`。计分文件以独占新建模式写入，重跑请用新目录。避免其他推理任务同时占用显卡。
7. `python "$S/results.py"` 生成 output 下的统计与逐题 CSV。stats 中查询数组依次为条数、token 总数、每次请求的毫秒 P50/P95、净计时秒数。sample 数组为采样数、成功数、入口毫秒 P50/P95、最高温度和平均系统 CPU 百分比。retrieval 中为第一名和前五命中数。保留合成结果，清理临时模型、容器和文件。不得删除既有服务或用户数据。
