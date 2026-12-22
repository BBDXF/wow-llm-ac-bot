---
title: "当前支持的功能清单"
---

# 当前支持的功能清单

本文档只回答一个问题:"现在这套系统能做什么、不能做什么"——不重复
`docs/design.md` 的调研论证过程,只列事实。随实现变化持续更新,新增/
删除功能请同步改这里。

状态标记含义:
- ✅ 代码已实现,有自动化测试覆盖(单元测试或 `internal/integration` 端到端测试)
- ⚠️ 代码已实现,但**未经真实环境验证**(无真实 WoW 客户端/真实 LLM/真实
  worldserver 可用,见 `docs/repos.md`"CI 职责划分"),上线后需重点观察
- ❌ 明确不支持(超出当前范围,不是遗漏)

---

## 一、bot 怎么获得 LLM 交互能力(启用/禁用)

| 功能 | 状态 | 说明 |
|---|---|---|
| 组队自动启用 | ⚠️ | 玩家把 bot 拉进队伍,自动获得 LLM 交互;退出队伍自动关闭 |
| 悄悄话手动开关 | ⚠️ | 对 bot 悄悄话发 `!llm on` / `!llm off`,单人测试用的兜底方式 |
| 自动判断"是否是 bot" | ⚠️ | 依赖 `GetPlayerbotsMgr():GetPlayerbotAI(player)` 是否返回非空 |

## 二、bot 会对什么做出反应

| 事件 | 状态 | 门控方式 |
|---|---|---|
| 真人悄悄话 bot | ⚠️ | 总是交给 LLM 判断(可能仍选择沉默),不做概率抽样 |
| bot 击杀生物 | ⚠️ | 先过概率门控(`bot.ambient_reply_probability`,**默认 0 = 完全关闭**),抽中才会调用模型 |
| bot 拾取物品 | ⚠️ | 同上 |
| bot 切换区域 | ⚠️ | 同上 |
| bot 被发起交易 | ⚠️ | **不经过 LLM**:本地规则——仅同队允许,否则自动拒绝(交易窗口内的物品级交互不支持,见下方"明确不支持") |
| 其他事件(组队变动详情、死亡、复活、升级、公会消息…) | ❌ | 未接入任何钩子 |

## 三、bot 说话时的行为约束(无论是直接对话还是 ambient 事件触发)

| 约束 | 状态 |
|---|---|
| 强制二选一:`bot_say` 或 `no_action`,不允许模型输出自由文本 | ✅ |
| 单条消息截断到 255 字节(WoW 聊天上限) | ✅ |
| 过滤 Markdown 格式符号(`*` `_` `#` 反引号) | ✅ |
| 每个 bot 独立的硬性冷却时间(与模型判断无关) | ✅ |
| 按职业/定位(坦克/治疗/输出)动态生成人设,写入 system prompt | ⚠️ |
| 回复渠道 | ⚠️ 仅悄悄话回复给发起者,不支持喊话/公会/小队频道 |

## 四、对外暴露的 MCP 工具(供任意 MCP 客户端/外部 Agent 调用,不只是内置 agent)

**Bot 范围(需要 `botId`,通过 `list_active_bots` 发现合法值)**:

| 工具 | 状态 | 依赖的配置 |
|---|---|---|
| `bot_say(botId, text)` | ✅ | 无(只要 bridge 已连接) |
| `bot_query_profile(botId)` | ⚠️ | 无 |
| `list_active_bots()` | ⚠️ | 无 |
| `bot_exec_command(botName, command)` | ⚠️ | `soap.enabled: true` + AC 侧 `SOAP.Enabled = 1`,未开启时该工具**不会注册** |
| `bot_inspect(botName, query)` | ⚠️ | 同上 |

**全局(不需要 `botId`)**:

| 工具 | 状态 | 依赖的配置 |
|---|---|---|
| `lookup_quest(questId)` | ✅ | `database.dsn`(或 `WOW_LLM_DB_DSN`),未配置时不注册 |
| `lookup_item(itemId)` | ✅ | 同上 |
| `web_search(query)` | ✅ | `WOW_LLM_TAVILY_API_KEY`,未配置时不注册 |

> 注意:内置的 LLM Agent(自动处理悄悄话/ambient 事件的那个)**只用得到
> `bot_say` 和 `no_action` 两个工具**,不会自己调用 `lookup_quest`/
> `web_search`/SOAP 工具——这是刻意的范围限制(docs/design.md 阶段 3 的设计),
> 上面这些全局/SOAP 工具目前只能被你接入的**外部** MCP 客户端调用,内置
> agent 还不会主动查资料再回话。

## 五、底层机制(基本不会再变,阶段2后定型)

| 功能 | 状态 |
|---|---|
| AC ↔ gateway 常驻 WebSocket + JSON-RPC 2.0 连接,断线自动重连 | ✅(mod-llm-bridge 仓库 CI 验证过) |
| `RpcEmit`/`RpcCall`/`RpcRegisterHandler`/`RpcRegisterNotification` 四原语 | ✅ |
| gateway 侧同名的 `Notify`/`Call`/`RegisterNotificationHandler`/`RegisterRequestHandler` | ✅ |
| 通知/请求处理器异步分发(避免 handler 内部回调造成死锁) | ✅ |
| 统一启动脚本 `scripts/start.sh`(检查配置/密钥、按需编译、启动) | ✅ |
| Web 仪表盘(只读事件流 + 在线 bot 列表 + 热加载 cooldown/概率/model) | ✅,默认 `webui.enabled: false` |

## 六、明确不支持(超出当前范围,不是遗漏)

- ❌ ASR/TTS、外置语音聊天软件
- ❌ 交易窗口内具体物品选择的协商(只支持"是否允许发起交易"这一级)
- ❌ `wss://`(TLS WebSocket),目前只支持明文 `ws://`
- ❌ multi-agent 多实例编排(架构上不阻塞,但没有现成代码/配置项去"给不同
  角色分配不同底层模型")
- ❌ 真人喊话/公会频道/团队频道触发 bot 反应(只认悄悄话)
- ❌ 除 kill/loot/zone_change 外的其他 ambient 事件(升级、死亡、复活、装备变更等)
- ⚠️ gateway 的 Docker 镜像(`Dockerfile`,仅本仓库,不含 AzerothCore;本机
  沙箱没有 Docker,未经实际 `docker build` 验证)
- ❌ 把整个 AzerothCore 服务端(worldserver/authserver+地图数据+MySQL)也
  打进同一个离线镜像/compose——需要先在 `AzerothCore-portable-builds` 仓库
  新增镜像发布流程,是单独排期的后续工作,不在当前范围

## 七、如何验证某个功能在你的服务器上到底能不能用

凡标 ⚠️ 的功能,都只经过"协议/代码逻辑层面"的自动化测试,没有对照真实
AzerothCore + mod-playerbots + mod-ale + 真实 WoW 客户端跑过。按
`deploy/deploy.md` 部署后,对照该文档"验收"小节逐项手动确认;发现某个
⚠️ 功能确实工作正常,欢迎把它标记为 ✅ 并发 PR 更新本文档。
