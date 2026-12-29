"""Synthetic-only corpus. The labels are opaque work-order references."""

import random

# title, section, body, lookup phrase, cohort
ROWS = """家庭传感器|离线排查|传感器离线时，先查协调器的供电指示灯。|设备断联|paraphrase
家庭传感器|历史记录|湿度曲线突然出现空白时，先核实记录器的排除清单。|空气含水量趋势中间缺一截|paraphrase
家庭影音|客厅|电视无声且画面正常时重选回音壁的输入源。|客厅有图像听不见对白|paraphrase
门厅管理|出入|指纹锁提示低电量时应换整组碱性电池。|大门开锁器快没电|paraphrase
花园计划|浇灌|雨天禁止启动草坪自动喷淋。|下雨了还要给院子浇水吗|paraphrase
自托管维护|容量|磁盘空间告急时先轮转容器日志。|硬盘装满怎么清理|paraphrase
项目协作|回执|提交结果未知时先对账，禁止更换请求编号重发。|保存后掉线不知道成没成功|paraphrase
家庭灯光|卧室|入睡模式只允许保留床脚小夜灯。|睡觉时屋里哪些照明可以亮|paraphrase
家庭安防|车库|车库卷帘门下降受阻时先清理光电感应器。|garage door will not close|cross
家庭安防|厨房|水槽下方漏水先关入户总阀。|water leaking under kitchen sink|cross
家庭影音|卧室|卧室投影仪过热后清洁进风滤网。|bedroom projector overheating|cross
网络维护|客房|访客无线网络的二维码放在玄关抽屉。|guest WiFi QR code|cross
家电保养|衣物|滚筒洗衣机无法排水时清洁底部滤芯。|washing machine drainage failure|cross
运行手册|快照|数据库备份恢复后要比对附件摘要。|verify attachments after database restore|cross
Pet care|Feeding|If the automatic cat feeder jams, clear the dry food chute first.|猫粮卡住了|cross
Heating|Living room|Air trapped inside a cold radiator can be released with a bleed key.|暖气片不热怎么排气|cross
网络维护|域名|DNS 缓存过期后，重新检查内网解析记录。|DNS 缓存|literal
家庭安防|摄像头|门铃录像只保留七天，存储在本机。|门铃录像|literal
能源管理|电价|峰谷电价调整后，重新计算夜间充电窗口。|峰谷电价|literal
项目协作|授权|设备撤权后应重新检查全部打开的会话。|设备撤权|literal
家庭传感器|电池|烟雾探测器电池更换后做一次自检。|烟雾探测器|literal
服务维护|容器|Docker 日志超过限额时启用轮转。|Docker 日志|literal
家电保养|空气|空气净化器滤芯更换后需重置计时器。|净化器滤芯|literal
家庭影音|串流|Plex buffering on ethernet requires checking switch port speed.|Plex buffering|literal
设备记录|门磁|门磁松动时重新固定磁铁。|HOME-127|id
设备记录|照明|厨房灯带控制器配置已存档。|HOME-208|id
设备记录|插座|工作间插座的功率保护测试已通过。|HOME-413|id
设备记录|窗帘|书房窗帘电机行程设置已复核。|HOME-711|id
家庭传感器|温度|温度传感器读数漂移时做冰水校准。||
家庭传感器|电池|传感器低电量应换纽扣电池。||
家庭安防|车库|遥控器重新配对后再登记设备清单。||
家庭影音|客厅|客厅电视花屏先检查高清线。||
家庭影音|音箱|音箱断联要先核对蓝牙配对。||
家庭影音|卧室|投影仪无画面时检查信号源。||
花园计划|照明|雨天花园照明保持开启。||
门厅管理|钥匙|备用钥匙交由指定人员保管。||
家庭灯光|走廊|入夜后人体感应灯亮度减半。||
家庭安防|厨房|烟雾报警器测试使用专用按钮。||
网络维护|客房|访客网络禁止访问内部设备。||
网络维护|无线|卧室无线信号弱先测信道。||
家电保养|厨房|洗碗机清洗前检查排水口。||
能源管理|车库|汽车充电故障核实断路器。||
服务维护|磁盘|硬盘温度过高需检查风扇。||
项目协作|冲突|版本冲突时需要获取新快照。||
项目协作|审批|授权过期后暂停任务。||
服务维护|数据库|数据库容量不足可清除旧测试库。||
家庭宠物|饮水机|饮水机缺水会主动报警。||
供暖系统|锅炉|燃气锅炉维护记录由专业人员填写。||"""


def cohort():
    docs, cases = [], []
    labels = random.Random(341).sample(range(1000, 9999), len(ROWS.splitlines()))
    for i, row in enumerate(ROWS.splitlines()):
        title, section, text, query, kind = row.split("|")
        key = query if kind == "id" else f"HOME-{800 + i}"
        code = f"R{labels[i]}"
        text = f"{text} 记录号 {code}。"
        docs.append(
            {
                "key": key,
                "title": title,
                "section": section,
                "body": text,
                "full": f"{title} / {section}\n{text}",
            }
        )
        if query:
            cases.append({"q": query, "gold": code, "kind": kind, "target": i})
    for q in [
        "泳池的氯含量",
        "wine cellar temperature log",
        "屋顶积雪清理",
        "打印机卡纸",
    ]:
        cases.append({"q": q, "gold": "UNKNOWN", "kind": "negative", "target": -1})
    return docs, cases
