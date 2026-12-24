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
| 输入过滤(`bot.require_cjk`,默认开) | ✅ 去掉物品链接后,首个非空白字符不是中文的玩家悄悄话**和小队发言**都不交给 LLM,事件流记 `filtered`(被过滤的小队发言也不进入小队历史);游戏原生处理完全不受影响。英文玩家需设为 false |
| 真人小队聊天 | ⚠️ | **每条都交给每个启用的 bot 的 LLM**,gateway 不做概率/队伍冷却/随机延迟;是否回复完全由 system prompt 里描述的推荐行为(被点名/被提问/感兴趣才回,命令式短句、他人闲聊保持沉默)+ 模型自己判断;没有冷却(`reply_min_cooldown_seconds` 只限制 ambient 自发评论,被跳过时事件流有 `cooldown_skip`)。回复走小队频道。**对话上下文:** 每个 bot 维护"入队之后听到的小队发言"记录(最近 `bot.party_history_lines` 条,默认 20,含自己和同队其他 bot 的 LLM 回复);bot 入队/退队时清空,新入队的 bot 看不到入队前的聊天;悄悄话和 ambient 事件不带历史。代价:每句话 N 次 LLM 调用,且 token 随历史增加 |
| playerbots 命令(悄悄话和小队聊天) | ⚠️ | 整句等于 playerbots 触发器名字,或空格前的开头部分等于触发器名字(`follow`、`co +tank`、`rti skull`……,内置约 140 个,取自 mod-playerbots master 的 `ChatTriggerContext.h`),**不交给模型**,事件流记 `filtered`;`bot.block_commands` 默认开,`bot.extra_commands` 追加名字;命令仍由 playerbots 原生执行。匹配不区分大小写,和 playerbots 自己的规则一致,但清单随版本可能有出入 |
| 真人悄悄话 bot | ⚠️ | 总是交给 LLM 判断(可能仍选择沉默),不做概率抽样 |
| bot 击杀生物 | ⚠️ | 先过概率门控(`bot.ambient_reply_probability`,**默认 0.1,一般频率;设 0 关闭**;抽中后模型仍可沉默,且每 bot 至少间隔 `reply_min_cooldown_seconds`(默认 60s),回复走普通 /say 频道),抽中才会调用模型 |
| bot 拾取物品 | ⚠️ | 同上 |
| bot 切换区域 | ⚠️ | 同上 |
| bot 被发起交易 | ⚠️ | **不经过 LLM**。注意:mod-playerbots 原生已经处理(见下节),Lua 侧的"仅同队允许"规则与原生规则**重叠**,只是额外兜底 + 上报观测 |
| 其他事件(组队变动详情、死亡、复活、升级、公会消息…) | ❌ | 未接入任何钩子 |

### 2.1 私聊 / 组队聊天 / 交易:playerbots 原生机制 vs 本项目(对照 mod-playerbots 源码)

以下"原生"结论来自 mod-playerbots 源码(`Bot/PlayerbotAI.cpp`、
`Ai/Base/Actions/TradeStatusAction.cpp`、`SayAction.cpp`),**行为细节仍需在真实服务器验证**。

| 场景 | playerbots 原生已有 | 本项目(gateway/LLM)补充 | 注意 |
|---|---|---|---|
| 悄悄话 / 小队聊天 | `HandleCommand` 把消息当**命令**解析(follow、attack、`+`/`-` 策略、logout 等),按安全等级校验发送者;命令之外的聊天交给 `ChatReplyAction`,从 `ai_playerbot_texts` 取**预设台词**回复(命令类、含 `+`/`-` 的消息在黑名单里不回复) | 悄悄话:LLM 生成自由对话回复(已实现)。小队聊天:已接入(`PLAYER_EVENT_ON_GROUP_CHAT`),见上表 | 同一句悄悄话可能**同时**触发原生命令/预设台词和 LLM 回复,出现"双回复"或把指令当闲聊;是否需要关闭原生闲聊回复、或让 LLM 忽略命令式文本,待真实环境观察后决定 |
| 交易 | `TradeStatusAction`:对非主人、非队友的真人玩家直接密语"I'm kind of busy now"并取消交易;对主人/队友自动处理物品、接受交易;随机 bot 交易可由 `EnableRandomBotTrading` 关闭 | 无需 LLM 参与——这是同步钩子,也无需重复实现。Lua 的 `ON_CAN_INIT_TRADE` 规则只是额外兜底 + 观测上报 | 原生已覆盖,后续可考虑删掉 Lua 规则避免两套逻辑;LLM 对交易结果"发表感想"可作为 ambient 事件另做 |
| 主动闲聊 | `RandomBotTalk`、`RandomBotSayWithoutMaster`、`EnableBroadcasts` 等配置控制的预设台词播报 | `ambient_reply_probability` 控制的 LLM 台词(kill/loot/zone) | 两套主动发言并存时,注意语气/频率叠加;必要时在 playerbots 配置里关掉原生的 |
| 预设台词回复(玩家说话后 bot 自己回一句) | `RandomBotTalk` 全局开关控制;回复入口不检查任何策略 | 基础镜像对 playerbots 打了一个小补丁(`AzerothCore-portable-builds` 的 `playerbots-llm-nochat.patch`,约 25 行):新增空策略 `llm-nochat`,有它的 bot 不回预设台词。本仓库的 Lua 在 bot 启用 LLM 时给它加 `+llm-nochat`、禁用时去掉,并在所有会触发预设回复的聊天钩子里先补设(悄悄话、小队、玩家的说话/喊话)和环境事件时补设——playerbots 的预设回复只是对聊天的反应,而 ALE 的聊天钩子在 bot 处理这句话之前执行,所以不需要定时器(`ResetStrategies` 会清空策略,入队后 playerbots 找到主人时也会重置)。这样只静音 LLM bot,其他 bot 继续闲聊 | 补丁只在基础镜像重建后才存在;没有补丁时 Lua 调用无害,但 LLM bot 会和预设台词双回复。镜像默认保留全局闲聊(`WOW_NATIVE_CHAT=1`),设 0 才全局关闭。**补丁未经真实构建/运行验证** |

## 三、bot 说话时的行为约束(无论是直接对话还是 ambient 事件触发)

| 约束 | 状态 |
|---|---|
| 强制二选一:`bot_say` 或 `no_action`,不允许模型输出自由文本 | ✅ |
| 单条消息截断到 255 字节(WoW 聊天上限) | ✅ |
| 过滤 Markdown 格式符号(`*` `_` `#` 反引号) | ✅ |
| ambient 自发评论的每 bot 硬性冷却(玩家直接说的话不受限) | ✅ |
| 按职业/种族/性别/名字生成**人设**:气质(职业)、说话风格(种族 + 按名字哈希稳定选一种聊天习惯)、性别(自称一致)、**音色描述**(种族×性别,如"低沉沙哑的慢声"),写入 system prompt;同名 bot 重启后人设不变 | ✅(逻辑)/⚠️(`GetGender`/`GetLevel` 等 Lua 调用未经真实服务器验证) |
| 音色:**只是文字描述**,用来影响用词/节奏,并可供外置 TTS 选择音色参考;本项目不合成语音 | ✅ |
| 会话开始时的**自查**:每个 bot 的第一次决策前拉取 `bot.query.state`(等级、血量、金币、装备、背包前 24 项、队员的职业/等级/定位),写入 prompt 的"What you know";之后每 `bot.state_refresh_seconds`(默认 300 秒)刷新,入队/退队重置;拉取失败则省略该段、不影响回复。提示词要求"只根据这份自查说话,不知道的不要编"(实测解决了"编造背包里有水"的问题) | ✅(协议/逻辑)/⚠️(Lua 里读装备/背包的调用未经真实服务器验证) |
| **上下文守卫**:每次调用前估算 prompt 大小(无分词器,CJK 约 1 token/字,ASCII 约 3.5 字符/token);超过模型上下文窗口的 `bot.context_reset_ratio`(默认 0.8)就**记日志并写入 Web 界面事件流(`session_reset`),然后直接重开该 bot 的 session**(清空队伍聊天历史和自查状态,只带最新一句重新评估,最新一句作为新历史的起点)。窗口大小:`llm.context_tokens`,为 0 时启动时从 `GET {base_url}/models` 自动探测(vLLM 的 `max_model_len`、llama.cpp/llama-swap 的 `meta.n_ctx` 等;实测本地 llama-swap 探测到 262144);探测不到则守卫关闭并在日志提示。若 prompt 自身(规则+`prompt.extra`)就超预算,重开也没用,日志会提示缩短 | ✅ |
| **API 并发控制**:`llm.max_concurrency`(默认 4)全局限制在途请求;超出的进有界优先级队列(`llm.queue_size`,默认 32),优先级 悄悄话 > 点名的队伍发言 > 其他队伍发言 > ambient;队列满时丢弃最低优先级中最旧的;排队时间计入超时(悄悄话/点名 45 秒、其他队伍发言 20 秒、ambient 15 秒),过期即放弃,不回答已过时的话题;429/5xx 按退避重试(尊重 `Retry-After`,最多 `llm.max_retries`=2 次)。队员数大于并发上限时不会失败,只是回复排队变慢,并且后面的 bot 往往能看到前面 bot 的回复 | ✅ |
| 自定义提示词:`prompt.extra`(全员追加)、`prompt.extra_file`(从文件读,启动时读一次)、`prompt.bots.<角色名>`(单个角色追加);Web 界面可编辑 `extra`(保存后需重启)。自定义内容放在提示词最末,可调整风格/行为,但不能改写 `bot_say`/`no_action` 输出约束 | ✅ |
| 模型"思考"模式 | ✅ | `llm.enable_thinking`,默认关闭;以 `chat_template_kwargs.enable_thinking` 发送(vLLM/SGLang/Qwen 约定),不会发给 api.openai.com;其他厂商开关用 `llm.extra_body` 合并进请求(如 DeepSeek `thinking: {type: disabled}`) |
| 回复渠道 | ⚠️ 悄悄话→悄悄话回复"最后一个私聊过它的人"(多人同时私聊同一 bot 会串);小队聊天→小队频道;环境评论→普通 /say;不支持公会频道。回复投递结果由 AC 回报(`bot.say_result`),失败在交互记录里标红 |

## 四、对外暴露的 MCP 工具(供任意 MCP 客户端/外部 Agent 调用,不只是内置 agent)

**Bot 范围(需要 `botId`,通过 `list_active_bots` 发现合法值)**:

| 工具 | 状态 | 依赖的配置 |
|---|---|---|
| `bot_say(botId, text)` | ✅ | 无(只要 bridge 已连接) |
| `bot_query_profile(botId)` | ⚠️ | 无 |
| `list_active_bots()` | ⚠️ | 无 |
| `bot_exec_command(botName, command)` | ⚠️ | 默认**不注册**:需 `mcp.allow_soap: true` + `soap.enabled: true` + AC 侧 `SOAP.Enabled = 1` |
| `bot_inspect(botName, query)` | ⚠️ | 同上 |

**agent 自带(不是 MCP 工具)**:`bot_act(mode, text)`——玩家明确要求"跟着我 / 在这等 / 自己去练级"时,模型切换 bot 行为(follow / stay / roam,固定命令,不能写命令)并回一句话。`bot.allow_behavior` 默认开;一键镜像走 worldserver 控制台 `playerbots exec`,其他部署需要 `soap.enabled`。⚠️ 未在游戏里实测。

**全局(不需要 `botId`)**:

| 工具 | 状态 | 依赖的配置 |
|---|---|---|
| `lookup_quest(questId)` | ✅ | `database.dsn`(或 `WOW_LLM_DB_DSN`),未配置时不注册 |
| `lookup_item(itemId)` | ✅ | 同上 |
| `web_search(query, domain?)` | ✅(逻辑)/⚠️(搜索引擎页面解析依赖第三方页面结构,仅在内网机器验证过) | 无需配置(免 key);引擎由 `bot.search_engines` 选择(默认 so360 + bing-cn,RRF 融合、去重、降权内容农场、WoW 站提权、WoW 查询额外搜 db.nfuwow.com、前 2 条附页面摘录);百度/搜狗/DuckDuckGo 等不可用的默认关闭 |
| `http_get(url)` | ✅ | 无需配置;GBK/GB18030/Big5 解码,简易正文抽取,拒绝内网地址 |

> **工具只在 MCP server 定义一份。** 内置 LLM agent 在进程内调用同一份注册表,由 `bot.agent_tools` 选择开放哪些
> (默认 `web_search`、`http_get`、`lookup_quest`、`lookup_item`、`bot_query_profile`、`list_active_bots`;不含 `bot_say`——agent 有自己带频道的 `bot_say`——
> 也不含 SOAP 两项;未注册的名字自动跳过)。研究只在私聊和点名的小队提问时可用,每次回复最多 `bot.research_max_calls`
> 轮(默认 3,可到 10),单个工具返回截断到 3000 字,ambient 评论不开放研究。
>
> MCP 默认只监听 `127.0.0.1:8788` 且**无认证**;`bot_say` 没有单独开关,对外开放端口前请注意。

## 五、底层机制(基本不会再变,阶段2后定型)

| 功能 | 状态 |
|---|---|
| AC ↔ gateway 常驻 WebSocket + JSON-RPC 2.0 连接,断线自动重连 | ✅(mod-llm-bridge 仓库 CI 验证过) |
| `RpcEmit`/`RpcCall`/`RpcRegisterHandler`/`RpcRegisterNotification` 四原语 | ✅ |
| gateway 侧同名的 `Notify`/`Call`/`RegisterNotificationHandler`/`RegisterRequestHandler` | ✅ |
| 通知/请求处理器异步分发(避免 handler 内部回调造成死锁) | ✅ |
| 统一启动脚本 `scripts/start.sh`(检查配置/密钥、按需编译、启动) | ✅ |
| Web 控制台:**交互记录**(一行一事件,按 bot 一次交互分组,含发送者/接收者、模型消息摘要、查询、投递回执、错误)、**Gateway 日志**、**在线角色**(汇总 + 在线玩家 + LLM bot)、**设置**(热字段 + 完整配置只读,密钥打码;**保存后需重启 gateway 生效**) | ✅,默认开启;未设密码时启动自动生成一次性密码并打印到日志;在线玩家需 `database.dsn`,查询标准 AC 库表,未在真实库验证 |
| 日志封顶:容器内游戏日志超过 `WOW_LOG_MAX_MB`(默认 50)每 5 分钟清空一次;compose 配了 json-file 轮转(50MB × 3) | ⚠️ 未在容器里实测 |

## 六、明确不支持(超出当前范围,不是遗漏)

- ❌ ASR/TTS、外置语音聊天软件
- ❌ 交易窗口内具体物品选择的协商(只支持"是否允许发起交易"这一级)
- ❌ `wss://`(TLS WebSocket),目前只支持明文 `ws://`
- ❌ multi-agent 多实例编排(架构上不阻塞,但没有现成代码/配置项去"给不同
  角色分配不同底层模型")
- ❌ 喊话/公会/团队(raid)频道触发 bot 反应(只认悄悄话和小队聊天)
- ❌ 除 kill/loot/zone_change 外的其他 ambient 事件(升级、死亡、复活、装备变更等)
- ✅ 一键镜像 `ghcr.io/bbdxf/wow-llm-ac-bot`(AC + gateway + Lua,`docker-compose.yml`),基础镜像 `ghcr.io/bbdxf/azerothcore-portable` 由 AzerothCore-portable-builds 仓库 CI 构建发布;一键镜像**只在打 `v*` 版本 tag 后**构建发布;CI 冒烟测试已覆盖"启动、AC 连上 gateway、Lua 无报错、Web 界面认证";真实客户端/真实 LLM/卷持久化未验证,见 deploy/deploy.md

## 六点五、模拟测试(`cmd/simulate`)

`go run ./cmd/simulate` 扮演 AC 端连到本地 gateway,发送一段悄悄话 + 队伍聊天脚本(3 个 bot、一个队伍),打印 bot 的回复。2026-12 用自建 llama.cpp 上的 `qwen4-35b-a3b`(自签 TLS,`llm.insecure_skip_verify: true`)实测:点名的 bot 回复、命令式短句(`follow`、`+tank`)沉默、多 bot 各自回应并能引用上文;发现并修复了模型偶尔切英文、虚构背包物品的问题(提示词末尾加语言提醒)。**这只验证了 gateway↔LLM 这一半,没有验证 Lua/真实游戏那一半。**

## 七、如何验证某个功能在你的服务器上到底能不能用

凡标 ⚠️ 的功能,都只经过"协议/代码逻辑层面"的自动化测试,没有对照真实
AzerothCore + mod-playerbots + mod-ale + 真实 WoW 客户端跑过。按
`deploy/deploy.md` 部署后,对照该文档"验收"小节逐项手动确认;发现某个
⚠️ 功能确实工作正常,欢迎把它标记为 ✅ 并发 PR 更新本文档。
