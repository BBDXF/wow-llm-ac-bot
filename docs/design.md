# Wow_LLM_AC_BOT — 调研纪要与可行方案

> 本文档迁移自项目早期的本地笔记 `research_summary.md`,是整个项目的设计依据。
> 阶段 0-2(基座验证、AC 侧桥接机制、最小闭环)已经完成,详见下方"实施状态"小节。
> 本文内容保持原调研时的论证过程不变,供后续阶段(3-5)实施时回溯设计原因。

---

# 背景

本文档汇总针对"AzerothCore + mod-playerbots + LLM 交互"设想的调研结论，不涉及本地编译/执行验证，仅基于公开仓库、文档、issue 的调查。目标是回答：

1. 如何在不频繁重新编译 AC 核心的前提下，给 bot 接入 LLM 能力？
2. AC 地图数据体积为什么官方/社区能做到很小，而本地提取要 11G？
3. SOAP 方案的能力边界是什么，能否覆盖全部期望的交互？
4. Eluna/ALE 能否和 mod-playerbots 一起编译使用？
5. ALE 的反向推送（游戏→gateway、gateway→游戏）具体怎么实现，HTTP/SSE 是否可行？
6. 这套设计能否兼容"普通 bot"与"LLM bot"共存，对照实际需求还有哪些 gap？
7. 能否把 bot 能力统一做成一个 MCP 服务供多个 AI Agent 共享，整体消息渠道如何闭环？
8. Agent 编排层如何避免"每个事件都强行给反应"，提示词与工具调用该怎么优化？
9. 最终可行方案是什么（优先"改动量最少"，不处理原项目冗余）？
10. 如果要按计划执行，精简的阶段性目标是什么？

---

# 一、如何不频繁编译，给 bot 加 LLM gateway 能力

### 已有的三条现成路径

1. **mod-playerbots 自带的远程命令接口（已编译好，零修改）**
   `.playerbots exec <bot> <command>`（把文本当 bot 内部指令执行，2026-10-23 新合入 master 的 PR #2920）
   `.playerbots inspect <bot> <query>`（查询固定字段：state/position/tpos/movement/target/hp/strategy/action/values/travel/budget）

2. **SOAP（AC 核心自带，非模块，默认关闭但已编译进二进制）**
   `worldserver.conf.dist` 里 `SOAP.Enabled=0`，开启只需改配置+账号权限，无需重新编译。外部进程可用标准 HTTP POST 调用上面的 `.playerbots` 命令。
   社区已有现成封装：**`azerothcore/azerothMCP`**，一个基于 SOAP 的 MCP Server，提供 `soap_execute_command`、`soap_server_info`、`soap_reload_table` 等工具，可以直接参考其设计甚至复用。

3. **ALE（AzerothCore Lua Engine，Eluna 的官方后继分支）对 Playerbots 有专门支持**
   `mod-ale` 源码里有整块 `#ifdef MOD_PLAYERBOTS` 代码，注册了 `PlayerbotAI / PlayerbotsMgr / RandomPlayerbotMgr / PlayerBotHolder / PlayerBotFactory` 等 Lua API（Say/Whisper/HandleCommand/库存/任务/光环查询等），脚本放 `lua_scripts/` 下，`.reload ale` 热更新，**不需要重新编译 C++**。

### 架构上的硬性风险：同步阻塞

AzerothCore worldserver 是单线程 update loop。无论走 SOAP 还是 Lua，如果在处理聊天的那一刻同步调用外部 LLM（网络请求通常要几百 ms 到几秒），会卡住整个世界的 tick。正确做法是异步化：游戏侧只做"捕获事件 → 丢进队列/本地接口"，外部 gateway 异步处理 LLM 请求，下一 tick 再把结果注入回来。

### 现成的参考范式

官方维护的 **`azerothcore/mod-chat-transmitter`**（依赖 mod-eluna）+ **`azerothcore/chat-transmitter-bot`**（Node.js 配套服务）已经实现了"游戏内聊天 ⇄ Discord 双向转发"：Eluna 钩子捕获聊天事件 → WebSocket 推给外部进程 → 外部进程处理完再推回来。把 Discord 换成 LLM gateway，就是你需要的骨架，不用自己发明事件推送机制。

---

# 二、地图数据体积问题（11G vs 2.3G）

- 官方来源：`wowgaming/client-data`（GitHub release）。AzerothCore 官方 `apps/docker/Dockerfile` 的 `Client Data` 构建阶段直接调用 `inst_download_client_data` 下载这份数据，而不是现场跑 `map_extractor`。
- 体积：官方 Helm chart 文档写明"下载 1.1 GB，解压后 3.1 GB"；社区 docker（`asm0x1/wow-docker`）也写"客户端地图数据 ~2-3GB"，口径一致。
- 原因：标准 `map_extractor` 默认提取客户端里**所有**地图（含未启用的测试图）、全量 vmaps/mmaps，不做裁剪压缩；`wowgaming/client-data` 是社区长期维护、针对 AzerothCore 实际需要裁剪压缩过的发布版。
- 合规性：这是 AzerothCore 官方构建管线直接依赖的数据源，不是盗版资源，可放心使用，版本（3.3.5a）与 Playerbot fork 要求的客户端一致。

**结论：不要自己跑 extractor，直接用 `wowgaming/client-data` 的官方 release 包。**

---

# 三、SOAP 方案的能力边界

| 能力 | SOAP / `.playerbots exec/inspect` 能否做到 |
|---|---|
| 外部→游戏下发指令 | ✅ 可以（`exec`），但文本必须符合 playerbots 自身指令语法，不是自由文本/自然语言接口 |
| 外部→游戏查询状态 | ✅ 部分可以（`inspect`），但只有写死的固定字段（state/position/hp/strategy 等），没有库存、任务、对话历史等 |
| 游戏→外部推送事件（真人聊天给 bot、交易请求、bot 被攻击等） | ❌ **做不到**。SOAP 是纯请求-响应协议，没有订阅/推送能力 |

**SOAP 只能覆盖"控制面"，覆盖不了"事件面"。** 最核心的场景——"真人对 bot 说话，bot 听到并通过 LLM 回应"——必须靠事件面的机制补上（见第一节的 Eluna 钩子 / mod-chat-transmitter 范式），SOAP 单独无法满足全部期望的交互。

---

# 四、Eluna/ALE 能否与 mod-playerbots 一起编译使用

### 概念澄清：现在有两套"Eluna"

1. **`mod-eluna`（旧版，原版 Eluna 的 AC 分支）**——社区里"不建议和 Playerbots 一起用"的警告（2024-07, issue #347）是针对**这个**说的，当时的问题是编译期 `override` 签名冲突（已有手动修复方法）。
2. **`mod-ale`（AzerothCore Lua Engine，AC 官方团队后继分支）**——明确与原版 Eluna 不兼容，但**专门做了 Playerbots 支持**（见第一节），是官方现在推荐的方向。

### 实测证据（喜忧参半）

- **正面**：第三方预编译发行版 `Kron4ek/AzerothCore-portable-builds`（持续更新到 2026-12-07）的模块列表里，`mod-playerbots` 和 `azerothcore/mod-ale` **一起编译在同一个包里**，证明在它所用的 fork 血统上两者可以成功共存。
- **负面**：`mod-ale` 仓库 issue #289 讨论区，2026-03 有人在 `liyunfan1223/azerothcore-wotlk`（mod-playerbots 官方 Playerbot 分支的上游血统）上尝试接入 ALE 时报了新的编译错误 `fatal error: unknown type name 'ThreatManager'`，没有后续"已解决"的回复。

### 默认预编译包里有没有 ALE/Eluna？

**没有。** 官方 Quick Start（`mod-playerbots/azerothcore-wotlk --branch=Playerbot` + `modules/mod-playerbots`）只有这两个仓库；官方 Docker 的两种 flavor（`vanilla`=核心+mod-ale，`playerbots`=mod-playerbots fork+模块）是互斥的，没有"Playerbots+ALE"合并的官方默认镜像。

**结论：ALE+Playerbots 组合能跑，但不是官方认证的默认配置，需要挑一条已验证过的 fork 血统（Kron4ek 所用的 `Grimfeather/azerothcore-wotlk`），而不是直接在官方 Playerbot 分支上自己试错。**

---

# 五、ALE 反向推送实现方式 & HTTP/SSE 的可行性评估

### 5.1 ALE 自带的双向能力

- **游戏 → gateway（事件面）**：`Global.HttpRequest(method, url, body, contentType, callback)`，官方 API（`azerothcore.org/eluna/Global/HttpRequest.html`），**非阻塞**，请求完成后异步回调 `(status, body, headers)`，不会卡住 world 线程。
- **gateway → 游戏（反应式，即时回复）**：直接复用上面那次请求的回调——gateway 在同一个 HTTP 响应里把 LLM 生成的回复放进 body 返回，Lua 回调里拿到结果后调用 `PlayerbotAI:Say/Whisper/SayToParty/...` 落地成 bot 发言。不需要额外的反向通道。
- **gateway → 游戏（主动式，bot 自主发言）**：ALE 没有"监听入站连接"的能力（`Global` 类只有 `HttpRequest` 这种出站请求，没有 `Listen`/`StartServer`），所以只能反过来，由游戏侧用 `CreateLuaEvent(callback, delay, repeats=0)` 做一个全局重复定时器，定期（如每 2-3 秒）主动 `GET` 一次 gateway 的"待执行动作队列"，取回后执行并 ACK。延迟由轮询间隔决定，建议一个定时器轮询所有 bot，而不是每个 bot 各开一个。

### 5.2 为什么不用 SSE

`HttpRequest` 的底层实现（`HttpManager`，PR azerothcore/azerothcore-wotlk#9782 引入）基于 **cpp-httplib**，在独立的 `HttpWorkerThread` 里同步调用 `client.Get/Post(...)`，语义是"发请求 → 阻塞等响应完全结束（读满 `Content-Length` 或连接关闭）→ 一次性回调"。

这与 SSE"连接长期保持打开、服务端不断吐数据、理论上永不关闭"的模型完全不兼容：
- 用它连 SSE endpoint，大概率会一直卡在"等待响应结束"，**回调永远不会触发**，相当于白白占住一个 worker 线程直到超时/被对端断开。
- `HttpManager` 的工作线程数量有限，300 个 bot 共用，长时间占用会影响其他正常请求。
- 这个接口本身还有稳定性问题：`mod-ale` **issue #166**（SSL 验证失败时 `HttpWorkerThread` 段错误）、**issue #265**（`HttpRequest` 立即崩溃，2025-03 最后更新仍未关闭）、以及一次真实事故 `azerothcore-wotlk` **issue #20341**（Discord webhook 模块用 `httplib::Client::Post` 卡死整个 worldserver）。短请求都已有崩溃风险，不适合再叠加更激进的长连接用法。

**结论：放弃 SSE。事件面继续用一次性异步 `HttpRequest`，动作面（主动发言）继续用轮询，这是 ALE 原生能力范围内唯一可行的组合。**

### 5.3 更进一步：用 WebSocket/gRPC 替代纯 Lua 轮询方案

综合 5.1/5.2 的结论——ALE 原生方案能跑通，但有两个不足：
1. `HttpRequest` 本身稳定性存疑（#166 / #265 / #20341 三个独立证据）；
2. 轮询式的"主动发言"有结构性延迟（受轮询间隔限制），300 个 bot 高频轮询还会有一定请求量开销。

因此最终决定：**不依赖 ALE 的 `HttpRequest` 作为长期方案，改为编写一个薄的 C++ 伴生模块，与 gateway 之间维持一条常驻的 WebSocket（或 gRPC 双向流）连接**，参考官方 `azerothcore/mod-chat-transmitter`（已验证的生产级先例：Eluna 钩子捕获事件 → WebSocket 推给外部 Node.js 服务 → 外部服务处理完再推回来）：

- **事件面**：聊天/游戏事件在钩子里产生后，由 C++ 模块通过常驻连接直接推给 gateway，不走 `HttpRequest`，没有"一次性短请求"的稳定性顾虑，也没有重复建连的开销。
- **动作面**：gateway 任何时候都能通过同一条常驻连接主动推送"bot 该做什么"，彻底消除轮询延迟，真正做到"事件驱动"而不是"定时拉取"。
- **WebSocket vs gRPC**：WebSocket 有 `mod-chat-transmitter` 这个现成先例可以直接抄实现思路，顺风车；gRPC 双向流在类型约束、跨语言 codegen 上更规范。最终选择 WebSocket（已落地，见 mod-llm-bridge）。
- **代价**：这意味着"AC 侧需要新增代码"从"纯 Lua 脚本"升级为"一个小型 C++ 模块（WebSocket client + 几个 Eluna 风格的钩子转发函数）"，比纯 Lua 方案多一次性的编译成本，但换来稳定性和实时性。

### 5.4 消息格式：选 JSON-RPC 2.0，而不是自定义信封

裸 WebSocket 只是字节流，若自己定义 `{"type":...,"id":...}` 信封，等于重新发明一遍 RPC 的轮子（请求/响应配对、方法分发、错误格式都要自己写）。改用现成的 **JSON-RPC 2.0** 规范：

- 请求/响应原生带 `id` 配对（用于"内省/查询"、"动作"）；无 `id` 的消息就是**通知**，天然适合"事件推送"（发了不用等回执）。
- 错误用规范化的 `error` 对象，不用自定义。
- 不需要 IDL/codegen（这点比 gRPC 轻），几乎所有语言都有现成库，C++ 端几十行 `nlohmann/json` 就能撸一个 dispatcher。
- 额外收益：MCP（Model Context Protocol，前面方案里 `azerothcore/azerothMCP` 参考对象）的线缆格式本身就是 JSON-RPC 2.0，整个架构对内对外用同一套消息语义，降低认知负担。
- 传输层依然用 WebSocket（解决了消息分帧问题，且有 `mod-chat-transmitter` 的现成实现可参考）；JSON-RPC 只是跑在 WebSocket 之上的消息格式，两者是正交的两层决策。

### 5.5 关键原则：C++ 只固化"机制"，协议细节完全下放到 Lua

为了避免"协议一有变化就要重新编译 C++ 模块"，C++ 伴生模块**不感知任何具体的 method 名字、事件类型、字段结构**，只提供四个通用原语，交给 Lua 在运行时自由定义协议细节：

| 原语 | 作用 | 调用方 |
|---|---|---|
| `RpcEmit(method, paramsTable)` | 发一条 JSON-RPC **通知**（事件推送，无需回包） | Lua |
| `RpcCall(method, paramsTable, callback)` | 发一条 JSON-RPC **请求**，异步拿到 gateway 回包 | Lua（较少用） |
| `RpcRegisterHandler(method, luaFunction)` | 注册"gateway 调用某 method 时，由此 Lua 函数处理并返回结果" | Lua |
| `RpcRegisterNotification(method, luaFunction)` | 注册"gateway 发来某无需回包的通知时，由此 Lua 函数处理" | Lua |
| （内部自动完成）连接生命周期：建连/断线重连/心跳/网络线程→主线程安全切换 | C++ 固化，Lua 不感知 | — |

C++ 内部只是一张运行时的 `method name → Lua function` 映射表：收到 JSON-RPC 请求查表调用 Lua、把返回值编码为 `result` 回包；查不到就回标准的 "method not found" 错误。**这张表的全部内容由 Lua 启动时注册，C++ 一个具体的 method 名字都不用知道。**

效果：
- 新增事件类型/动作/查询字段：只改 Lua 文件 + `.reload ale` 热更新，C++ 完全不用碰、不用重新编译。
- 真正需要改 C++ 的场景收窄到两类：换传输协议本身，或者需要 Lua 钩子覆盖不到的更底层 C++ 钩子（如 `PlayerbotsServerScript::OnPacketReceived`）——这两类是"机制变化"，和"协议细节变化"清楚分开，不会被混在一起频繁触发重编译。
- 唯一不能下放给 Lua 的，是"网络读线程 → 游戏主 tick 线程"的安全切换队列：这是线程安全层面的硬约束，但它本身也是通用机制，不会因为业务变化而改，写一次就稳定了。

---

# 六、兼容性与需求覆盖度检查：普通 bot vs LLM bot

### 6.1 结论：兼容，而且是"零结构差异"的兼容

本设计里"LLM Bot"不是独立的 bot 类型，而是**任意一个普通 playerbot 被运行时打开了一个开关**：
- 300 个 bot 始终跑同一套 mod-playerbots 原生 AI（combat/questing/looting 不受影响）。
- 区别只在于该 bot 的 GUID 有没有被登记进 Lua 侧维护的"LLM 启用表"：没登记的 bot，钩子里的条件判断直接短路，一次 `RpcEmit` 都不会触发，零开销；登记了的 bot，钩子才转发事件、才接受动作下发。
- LLM 是叠加在原生 AI 之上的"社交/决策增强层"，不是替换。

### 6.2 对照原始需求逐项核对后发现的 4 个 gap

1. **缺一个显式的"LLM 启用/禁用注册表"机制**：需要 Lua 维护 `llmEnabledBots[botGuid]` 表，由"组队事件"（`GROUP_EVENT_ON_MEMBER_ADD`）或"玩家显式选中/指令激活"触发开启，脱离队伍/超时自动关闭；所有事件钩子在 `RpcEmit` 前先查这张表。

2. **任务攻略/物品/材料查询不该走 bot 桥接通道**：这类是静态游戏知识查询，与具体 bot 实时状态无关，不需要经过 WebSocket/JSON-RPC。应该让 gateway **直接只读连接 AzerothCore 的 `acore_world` 数据库**（`quest_template`、`item_template`、`creature_loot_template` 等现成表），比走桥接简单得多，且对 AC 侧零改动。

3. **内省能力清单遗漏了 bot 人设信息（职业/定位/性格）查询**：需要 gateway 能查到 bot 的 class/race/role。这些能力已经存在（ALE `PlayerBot` Lua 方法 `IsTank/IsHealer/IsDps/IsRanged/IsMelee/IsCaster` + 标准 Eluna `Player:GetClass()/GetRace()/GetName()`），只是之前没有列进内省能力清单，补一个 `bot.query.profile` method 即可。

4. **交易（trade）交互点只探到一半**：`Hooks.h` 里的 `PLAYER_EVENT_ON_CAN_INIT_TRADE` 可以用来做"是否同意发起交易"这一级决策通知，但交易窗口内具体选择物品如何与 playerbots 自身交易逻辑对接，尚未深入调研。建议作为 MVP 之后的独立子任务（先用"允许/拒绝 + 简单规则"兜底），不阻塞主线。

### 6.3 已确认无 gap、不用额外设计的部分

- **multi-agent 多角色调度**：纯 gateway 内部编排问题，与 AC 侧无关，所有消息都带 `botGuid` 做路由，gateway 想拆成多少个 agent 实例处理不同 bot 都不受限制。
- **事件驱动的自主发言**（bot 根据 events 自己决定说俏皮话）：机制已覆盖，后续只需在 Lua 里对已启用 LLM 的 bot 多注册几个钩子（击杀/拾取/换区域/进战斗，`Hooks.h` 里都有现成事件号），配合已有的"动作面随时推送"机制，不需要新机制。
- **ASR/TTS**：完全是外置语音软件 + gateway 的事，不经过 AC，与这套桥接设计没有交集。

---

# 七、统一 MCP 服务与整体消息渠道闭环

### 7.1 为什么要统一成一个 MCP Server

前面几节分别设计了 WebSocket/JSON-RPC 桥接、SOAP（azerothMCP 风格）、本地数据库查询、联网搜索这几块能力，这一节把它们收拢成**一个统一的 MCP Server**，由 gateway 对外提供，供运行中的多个 AI Agent 实例共享调用。

### 7.2 工具分两类

**Bot 范围的工具（必须带 `botId` 参数，用来区分操作的是哪个 bot）**：

| MCP 工具 | 内部实现 |
|---|---|
| `bot_say(botId, channel, text)` | 转发到 WebSocket/JSON-RPC 桥接的 `bot.say`（复用第五节设计） |
| `bot_query_state(botId)` | 同上，`bot.query` |
| `bot_query_profile(botId)` | 同上，`bot.query.profile`（见第六节 gap 3） |
| `bot_exec_command(botId, command)` | 走 SOAP `.playerbots exec`（azerothMCP 风格） |
| `bot_inspect(botId, query)` | 走 SOAP `.playerbots inspect` |
| `list_active_bots()` | 查"LLM 启用表"，返回当前在线且启用 LLM 的 bot 列表及基础人设，供 Agent 启动时发现合法的 `botId` |

**全局工具（不需要 `botId`）**：

| MCP 工具 | 内部实现 |
|---|---|
| `lookup_quest/item/loot(...)` | 直连 `acore_world` 数据库（见第六节 gap 2） |
| `web_search(query)` | 联网搜索，结果需经 LLM 二次总结后才能用于回话，不能把搜索原文直接转发进游戏 |

此前分别描述的"WebSocket 桥接通道"、"SOAP 通道"、"数据库查询"不再是三条并列的、Agent 需要分别对接的通路——它们被统一吸收成这一个 MCP Server 内部的不同工具实现，**Agent 只认识一套 MCP 工具接口**，不需要关心某个工具背后到底是查数据库还是连 AC。

### 7.3 落地细节

- **传输方式必须选支持多客户端并发的**：MCP 的 stdio 传输是一对一进程绑定，不适合"多个 AI Agent 共享一个服务"，要选 HTTP-based 传输（Streamable HTTP / SSE）。
- **`botId` 合法性校验**：收到 bot 范围的工具调用后，先查"LLM 启用表"确认该 bot 当前在线且已启用 LLM，不合法返回标准 MCP 错误。
- **MCP 只管"Agent 主动调用能力"这个方向，不替代"事件推送"方向**：真人对 bot 说话产生的是一个事件，这个方向仍然是 C++ 伴生模块通过 WebSocket/JSON-RPC 主动推给 gateway（见第五节），不会变成"Agent 通过 MCP 轮询有没有新消息"。

### 7.4 整体消息渠道闭环

```
① AC: 真人对 bot 说话 → Lua 钩子 → RpcEmit("bot.event.chat", {...})
         │ (mod-llm-bridge 维持的 WebSocket/JSON-RPC 常驻连接)
         ▼
② gateway: 收到事件 → 按 botId 找到/唤醒对应的 AI Agent 实例，把事件内容作为输入喂给它
         │
         ▼
③ Agent 运行：根据输入推理，需要能力时调用 MCP 工具（bot_say / lookup_quest / web_search / bot_query_state ...）
         │
         ▼
④ gateway 的 MCP Server：
         ├─ 全局工具 → 内部查 DB / 调搜索 API，结果返回给 Agent 继续推理
         └─ bot_say(botId, text) 等 bot 范围工具 → 复用①那条同一条 WebSocket/JSON-RPC 连接发回 AC
                  │
                  ▼
         AC: mod-llm-bridge 收到 → 切回主 tick 线程 → 调 PlayerbotAI:Say/Whisper → bot 真正开口说话
```

**关键点**：①事件推送和④动作下发，底层走的是同一条 WebSocket/JSON-RPC 常驻连接，只是分别由"Lua 钩子主动推"和"MCP 工具被调用时 gateway 主动发"触发——这是一条双向通道承担两个逻辑角色，而不是两套独立机制。

---

# 八、Agent 编排层：响应门控与提示词/工具调用优化

> 本节内容完全发生在 gateway/Agent 编排层，和前面的 AC/MCP 机制设计相互独立，可以单独迭代，不涉及 AC 编译。

### 8.1 问题：LLM 天然倾向于"每次都给点反应"，但大多数事件不该触发回应

Agent 收到事件不代表它必须"说点什么"——真实需求里，多数环境事件（击杀、拾取、换区域）应该是沉默的，只有小概率/特定场景才需要 bot 开口。但 LLM 被训练得"乐于助人"，天然倾向于每次都产出点内容，必须用结构性机制而不是单纯 prompt 叮嘱来保证"沉默"是一个被正常采纳的结果。

### 8.2 分层防御：事件前置过滤 → 结构化工具选择 → 内容校验 → 频率兜底

1. **事件前置过滤（成本最低、最关键的一层）**：不是每个事件都要进 Agent。
   - 规则过滤：真人直接搭话（whisper/say 指向 bot）→ 必然放行；常规拾取/移动/普通战斗 tick → gateway 直接丢弃，不转发给 Agent。
   - 概率/频控过滤：对"ambient 事件"（击杀、换区域这类"可能可以说句俏皮话"的场景）只按较低概率（如 5%-10%）才真正触发一次推理，未抽中直接跳过。
   - 可选：先过一个便宜的小分类器（二分类"值不值得理会"），值得才交给完整对话模型生成内容，省调用成本。
   - 真人直接搭话 vs bot 自主环境事件要走不同的过滤阈值和 prompt 框架，不要用同一套判断逻辑。

2. **结构化工具选择，而不是靠自由文本**：
   - 给 Agent 一个 `no_action()` 工具，和 `bot_say()` 放在同一个工具列表里、同等优先级描述，而不是让 `no_action` 显得像"兜底下策"。
   - **强制 `tool_choice` 必选**，杜绝模型绕开工具调用、直接回一段游离文本——否则会同时存在"工具调用"和"自由文本回复"两条可能说话的通道，等于没解决问题。只信任工具调用的结果，任何工具调用之外的文本一律丢弃。

3. **即便有了"说话"工具，内容本身仍要校验，不能完全信任模型输出**：
   - 长度截断（WoW 单条聊天约 255 字节上限）。
   - 清洗 Markdown/格式符号（模型习惯性加的 `**`、列表符号在游戏聊天框里是乱码）。
   - 过滤"出戏"内容（"作为一个AI模型..."之类破坏人设的元话术、系统提示词泄露）、基础敏感词过滤。
   - **枚举/引用类字段要服务端二次校验**：schema 的 `enum` 只保证模型选了列表里的值，不保证这个值在当前语境下合理（比如 bot 没加入公会却选了 `guild` 频道，或 whisper 目标已下线）——模型输出也是一种不可信输入，要像对待用户输入一样防御性校验。
   - 限制单轮里工具调用的数量（如一轮最多一次 `bot_say`），避免模型一次生成多条消息刷屏。

4. **无论模型怎么决定，gateway 层做硬性兜底限流**：每个 bot 的"自主开口"设置最小冷却时间，和模型判断完全独立，防止 prompt/分类器失效时出现刷屏的最坏情况。

### 8.3 提示词结构：拆成"静态人设"与"动态上下文"两部分

- **静态部分（System Prompt，同一套模板给所有 bot 复用，填充人设变量）**：
  - 人设：职业/定位/性格，通过 `bot_query_profile` 动态填模板，不为每个 bot 单独写 prompt。
  - 行为准则要写**具体可操作的判断标准**（例如："只有以下情况才调用 `bot_say`：① 有人直接对你说话；② 刚获得稀有掉落且周围有队友；③ 队友即将因装备/等级不足陷入危险。其余一律 `no_action`"），并配几条正例/反例的 few-shot，不要写"请适当回应"这类模糊指令。
  - 语气/长度规范（简短口语化、符合国服聊天习惯、禁止 Markdown）与禁止事项（不许暴露 AI 身份、不许输出 URL）。
  - 静态前缀可以利用 provider 的 prompt caching 降低延迟和成本（300 个 bot 共享同一套人设模板结构，只是填充变量不同）。
- **动态部分（每次调用现填，不缓存）**：触发事件本身 + 必要的最小上下文（最近几条聊天、当前战斗状态），不要把整个 bot 状态都塞进去——信息越多，模型越容易觉得"有很多东西可以评论"，反而更容易多嘴，缺什么应该让模型主动调用查询工具去要，而不是一次性塞给它。

### 8.4 工具定义与调用优化

- **工具描述要写清楚具体的调用时机和参数约束**，不要只写函数签名——模型很依赖 `description` 决定何时调用、怎么填参数。
- **按场景动态裁剪可用工具列表**：bot 不在交易中就不暴露交易工具，不在战斗中就不暴露战斗指令工具。工具越少，模型越不容易幻觉调用不相关能力。
- **工具返回值格式保持一致、结构化**，方便模型在多步场景里继续推理（如先 `lookup_quest` 查到信息，再决定要不要用这个信息去 `bot_say`）。
- **Agent 循环要有步数预算**，不要做成开放式 think-act-observe 循环：建议最多 1-2 轮工具调用就必须给出最终结果，控制延迟。工具调用失败（如 botId 已下线）要把错误当作观察结果喂回模型，而不是让流程直接中断或让模型瞎编。
- **决策与生成可以拆成两次调用**：先用便宜/快的模型或规则判断"值不值得理会"，真正要回应时才调用效果更好的模型组织语言——成本和质量的平衡，在 300 个 bot 规模下值得做。

### 8.5 模型/解码参数与评估迭代

- 决策阶段（要不要说话）用较低 temperature，追求行为稳定可预测；生成实际台词可以适当调高，避免千篇一律。
- 如果 provider 支持严格的结构化/受限解码，优先开启，比单纯指望模型"遵守 schema 描述"更可靠。
- 建一个小的离线测试集（事件 → 期望动作），每次改 prompt/工具描述先跑一遍这个测试集再上线；记录每次调用的完整轨迹（事件、prompt、工具调用、最终动作）方便复盘。
- 由于协议和人设全在 gateway 侧，prompt 改动不涉及 AC 编译，可以通过"LLM 启用表"先对个别 bot 做小范围实验，验证效果后再推广到全部启用 LLM 的 bot。

---

# 九、最终可行方案（优先改动量最少）

> 原则：复用已验证可行的现成组合，不去动原项目里的"冗余"模块或结构，只在其基础上叠加必需的最小改动。

### 基座：fork `Kron4ek/AzerothCore-portable-builds`（已完成，见 docs/repos.md）

- 这是唯一已被验证过 `mod-playerbots` + `mod-ale` 能一起编译、且持续维护更新的组合，避免自己去踩官方 Playerbot 分支上 ALE 的 `ThreatManager` 编译坑。
- 保留它现有的全部模块列表不做精简——改动量最少优先。
- 直接复用它现成的 `build-server.sh` 和 GitHub Actions 发布流程作为 CI 基座。

### AC 侧代码：一个通用的 JSON-RPC/WebSocket 桥接模块（已完成，即 mod-llm-bridge）

> 根据第五节的结论：C++ 模块只承担"连接管理 + JSON-RPC 编解码 + 方法分发表 + 线程安全切换"这几个通用机制，不感知任何具体的事件/动作/字段——那些完全交给 ALE Lua 脚本定义，热更新，不触发重编译。

详见 `mod-llm-bridge` 仓库的 README 和本仓库 `lua_scripts/`。

### 对外接口：统一收拢成第七节设计的 MCP Server（本仓库，待实施）

- 之前分别描述的"SOAP 控制面（参考 azerothMCP）"、"WebSocket/JSON-RPC 桥接"、"数据库查询"、"联网搜索"，不再对 Agent 暴露成分散的通道，而是统一包装成第七节设计的那一个 MCP Server 的工具集。
- `azerothcore/azerothMCP` 的 SOAP 封装思路直接作为这个统一 MCP Server 里 `bot_exec_command`/`bot_inspect` 两个工具的实现参考。

### 业务面：全部放在本仓库的 gateway 服务里（Go）

- LLM 调用、prompt 模板、multi-agent 路由、ASR/TTS 全部在 gateway 里实现和迭代，与 AC 编译完全解耦。
- 任务攻略/物品/材料查询**不走** WebSocket/JSON-RPC 桥接，而是作为 MCP 的全局工具，内部直接只读连接 `acore_world` 数据库完成，对 AC 侧零改动。
- 联网搜索作为另一个 MCP 全局工具，由 Agent 按需调用，结果须经 LLM 二次总结后才能用于回话。
- 交易（trade）场景先只接 `PLAYER_EVENT_ON_CAN_INIT_TRADE` 做"是否同意发起交易"的通知级决策，交易窗口内的具体物品选择逻辑作为 MVP 之后的独立子任务，不阻塞主线。
- gateway 对 AC 只有一条真正的常驻连接（WebSocket/JSON-RPC，事件面+动作面复用同一条）；对 Agent 则统一通过 MCP Server 暴露全部能力，不区分底层实现。

### 数据：地图直接用官方 release 包

- 不自己跑 `map_extractor`，直接下载 `wowgaming/client-data` 的 release 包。

---

# 十、精简执行计划（按阶段推进，严格控制每阶段范围）

> 原则：每个阶段都要有一个可验证的"完成标志"，不往后一个阶段堆功能；明确推迟的项不是遗漏，是有意为之。

### 阶段 0：基座验证 ✅ 已完成

- Fork `Kron4ek/AzerothCore-portable-builds` → `BBDXF/AzerothCore-portable-builds`。
- **完成标志**：`mod-playerbots` + `mod-ale` 同一个二进制里都正常工作，没有撞上 `ThreatManager` 类的编译坑。GitHub Actions `run 50811225673` 成功。

### 阶段 1：AC 侧通用桥接机制 ✅ 已完成

- `mod-llm-bridge` 仓库：WebSocket 常驻连接 + JSON-RPC 2.0 编解码 + 四原语 + 网络线程→主 tick 线程安全切换队列。
- **完成标志**：模块能连、断线重连有效、Lua 脚本能调用四个原语且不崩溃。GitHub Actions `run 50840224249` 成功。

### 阶段 2：最小闭环打通 ✅ 已完成

- `lua_scripts/llm_bridge_echo_test.lua` + `test/gateway_stub.py` 假网关 + CI 集成测试脚本。
- **完成标志**：自动化 CI 测试里，四原语全部完成一次真实 WebSocket+JSON-RPC 往返。GitHub Actions `run 50940099354` 成功，日志含 `PASS: all round-trip markers found`。

### 阶段 3：接入 MCP Server + 单一 LLM Agent ✅ 代码完成,待真实 LLM/游戏联调

- gateway(本仓库)实现了最小 MCP Server(`internal/mcpserver`)：`bot_say`、
  `bot_query_profile`、`list_active_bots`、`lookup_quest`/`lookup_item`(直连
  数据库,`internal/worlddb`)。
- 接了一个 LLM(`internal/llm`，OpenAI 兼容 Chat Completions API),工具集只给
  `bot_say` + `no_action` 两个(`internal/agent`)。
- 实现了第八节的最低限度门控：强制 `tool_choice=required`、内容长度截断
  (255 字节)、过滤 Markdown(`mcpserver.SanitizeOutboundText`)、每 bot 硬性
  冷却限流。
- `lua_scripts/llm_bridge_bot.lua`：真实协议实现(手动 `!llm on/off` 开关 +
  悄悄话转发 + bot.say/bot.query.profile/bot.list_active 处理器)。
- **完成标志(代码/自动化测试层面)**：`internal/integration` 下的
  `TestStage3ClosedLoopBotSay`/`TestStage3ClosedLoopNoAction` 用真实 WebSocket
  连接 + 真实 JSON-RPC 编解码 + 真实 agent 决策逻辑(只有 LLM 换成脚本化假
  实现),完整跑通"收到 bot.event.chat → agent 决策 → bot_say 或沉默"的闭环。
- **尚未验证(需要真实环境)**：真人在真实 WoW 客户端里私聊 bot、真实 LLM
  API、真实 mod-ale Lua API 调用(`GetPlayerbotsMgr`/`PlayerbotAI:Whisper` 等,
  见 `llm_bridge_bot.lua` 文件头注释)——这些无法在当前 CI 环境里自动化验证,
  需要在实际部署后人工确认，详见 `deploy/deploy.md`"已知限制"小节。

### 阶段 4：扩大启用范围 + 补齐事件门控 ✅ 代码完成,待真实游戏联调

- `lua_scripts/llm_bridge_bot.lua`：`llmEnabledBots` 的触发方式从"手动指令"
  换成了 `GROUP_EVENT_ON_MEMBER_ADD`/`GROUP_EVENT_ON_MEMBER_REMOVE` 自动开启/
  关闭(手动 `!llm on/off` 仍保留作为单人测试时的兜底)。
- 补充了 ambient 事件钩子：`PLAYER_EVENT_ON_KILL_CREATURE`、
  `PLAYER_EVENT_ON_LOOT_ITEM`、`PLAYER_EVENT_ON_UPDATE_ZONE`，统一走
  `RpcEmit("bot.event.ambient", {botGuid, kind, detail})`。
- `internal/agent`：ambient 事件在调用模型**之前**先过概率门控
  (`Bot.AmbientReplyProbability`，默认 0 即完全关闭,需要显式配置打开)，
  比"调用模型后再丢弃"成本低得多，严格对应第八节 8.2.1 的分层防御顺序。
- 新增 per-bot 人设模板化：调用 `bot.query.profile` 拿到职业/定位后动态拼进
  system prompt(`internal/agent/prompt.go` 的 `BuildSystemPrompt`），不再是
  所有 bot 共享完全相同的台词人格。
- 多 bot 并发：`Agent` 内部状态（冷却计时、`lastAmbientEmit`）本来就是按
  `botGuid` 分别维护的 map，扩大到多个 bot 不需要额外改动。
- **完成标志(代码/自动化测试层面)**：`internal/integration` 新增
  `TestStage4AmbientEventClosedLoop`/`TestStage4AmbientEventGatedOut`，验证
  概率门控为 1 时正常走完整决策链路、为 0(默认)时完全不调用模型。
  `internal/agent` 新增人设模板化 + 概率门控的单元测试。
- **在实现这一阶段时额外发现并修复了一个真实并发 bug**：`internal/bridge`
  的通知/请求分发原本是在读循环里同步调用处理器的——一旦某个处理器（比如
  agent 为了拿 profile）反过来发起 `Call` 并等待回包，会把自己唯一能收到
  这个回包的读循环线程堵死，形成死锁。修复方式是把分发改成各自开
  goroutine（`internal/bridge/bridge.go`），并补了专门的回归测试
  `TestNotificationHandlerCanCallBackWithoutDeadlock`。
- **尚未验证（需要真实环境）**：真实队伍场景下的组队启用/禁用、真实击杀/
  拾取/换区域事件的参数形状（`llm_bridge_bot.lua` 里用 `pcall` 做了防御性
  读取，但具体字段是否如预期仍需真实部署确认）。

### 阶段 4 补充：队伍聊天、对话上下文、思考开关

- **队伍聊天**:`PLAYER_EVENT_ON_GROUP_CHAT` → `bot.event.party`,每条发言对队伍里每个启用 LLM 的 bot 各发一个事件。gateway **不做**概率/队伍冷却/随机延迟/仲裁(曾设计后因"与正常 team 聊天不一样"而否决),是否回复完全由 system prompt 里的推荐行为 + 模型自己判断(`no_action` 即沉默);不再有任何冷却(冷却只作用于 ambient 自发评论)。
- **上下文**:每个 bot 只维护"入队之后听到的小队发言"(含自己和同队其他 bot 的 LLM 回复),最近 `party_history_lines` 条;入队/退队通过 `bot.event.session_reset` 清空——真人队友中途入队同样看不到此前聊天。悄悄话、ambient 不带历史。文本用 `%q` 引用,防止玩家伪造多行记录。回复走 `bot.say` 的 `channel:"party"`。
- **思考开关**:`llm.enable_thinking`(默认 false),以 `chat_template_kwargs.enable_thinking` 发送,不发给 api.openai.com;`llm.extra_body` 合并任意厂商字段。
- 局限:playerbots 原生(非 LLM)bot 的小队发言不在记录里;多 bot 并发评估时互相看不到对方"正在思考"的回复,可能说相近的话。

### 阶段 4 补充二：提示词重构、自查、人设、可定制

- **提示词结构**:Who you are(人设)→ Output contract → When to speak → How to speak → Examples → What you know(自查)→ 运营者追加。语言提醒放在 user message 末尾(小模型会被英文 system prompt 带偏)。
- **自查**:不引入工具调用循环(`tool_choice=required` 的两选一契约不变),而是由 gateway 在会话第一次决策前通过 `bot.query.state` 取一份快照拼进 prompt,按 TTL 刷新、入退队重置。代价是每次刷新多一次 RPC;收益是模型有据可依,不再编造背包/队友。
- **人设**:`BuildPersona` 由种族(说话风格 + 音色)、职业(气质)、性别、名字哈希(聊天习惯)确定性生成。音色只是文本描述,不做 TTS。
- **可定制**:`prompt.extra` / `extra_file` / `bots.<name>` 追加在提示词最后。
- 模拟验证(`cmd/simulate`,qwen4-35b-a3b):有水的 bot 说有、没水的 bot 说"只有毒,水没带",各 bot 口吻不同,`prompt.bots` 的江湖气生效。

### 阶段 4 补充三:上下文守卫与 API 并发控制

- 上下文:用估算而非分词器(省依赖,宁高勿低);超过窗口 80% 则重开 session(日志 + 事件流提示),不做 LLM 摘要(游戏聊天短,摘要多一次调用且易丢事实)。窗口大小取配置或 `/models` 探测,取不到则关闭守卫。
- 并发:`llm.Limited` 包装 Client——全局并发上限 + 有界优先级队列(满则丢最低优先级最旧者) + 429/5xx 退避重试;队列等待计入调用方 ctx 超时,过期请求自动放弃。优先级通过 ctx 传递(`llm.WithPriority`)。
- 模拟验证:`max_concurrency: 2`、3 个 bot 同时评估一句话,全部正常回复,且后评估的 bot 能引用先回复者的话。

### 阶段 5（原计划"明确推迟"，现已按用户要求提前实现，代码完成待真实环境联调）

- **联网搜索**：`internal/websearch`（Tavily 客户端，可替换实现）+ MCP
  `web_search` 工具（`internal/mcpserver/tools_stage5.go`）。只有配置了
  `WOW_LLM_TAVILY_API_KEY` 才会注册这个工具；未配置时优雅跳过，不报错。
- **SOAP 封装**：`internal/soap`（参考 azerothcore/azerothMCP 思路的最小
  SOAP 客户端）+ MCP `bot_exec_command`/`bot_inspect` 工具。只有
  `soap.enabled: true` 才会注册。这两个工具用 bot **名字**而非 GUID 识别
  （因为 `.playerbots exec/inspect` 命令语法本身就是按名字），这是刻意的、
  有文档说明的差异，不是疏漏。
- **交易场景**：`PLAYER_EVENT_ON_CAN_INIT_TRADE` 是**同步**钩子，必须在当前
  tick 内返回布尔值，这与"异步 RPC 往返 gateway/LLM"天然冲突（会违反第一节
  "不能同步阻塞 world 线程"的核心约束）。这正是第六节 gap 4 所说"尚未深入
  调研"的点，现在的结论是：**交易允许/拒绝这一级决策完全留在 Lua 本地规则
  完成**（当前实现：仅同队允许），不经过 LLM/gateway；只用一条 fire-and-forget
  的 `RpcEmit("bot.event.trade_decision", ...)` 做纯观测性上报，不等待也不依赖
  其结果。交易窗口内的具体物品选择仍然推迟，不在当前范围。
- **multi-agent 角色化编排**：按原方案第六节 6.3 的结论，这本来就"无 gap"——
  所有消息按 `botGuid` 路由，当前实现的 per-bot 人设模板化（阶段 4）已经让
  不同 bot 表现出不同性格，不需要为此拆分出多个独立 agent 实例。如果以后
  需要"不同角色用不同底层模型"这种更强隔离，当前没有现成配置项，需要时在
  `internal/config`/`internal/agent` 里加一个按角色选模型的映射即可，架构
  上不受限制。
- **ASR/TTS**：维持原计划的"明确排除"——这完全是外置语音软件的事，不经过
  这套设计，没有新增任何代码。
- **完成标志(代码/自动化测试层面)**：`internal/soap`、`internal/websearch`
  各自的单元测试（用 `httptest` 模拟 SOAP/Tavily 响应），以及
  `internal/mcpserver` 对应工具的注册/调用/错误路径测试。
- **尚未验证（需要真实环境）**：SOAP envelope 的具体 XML 形状是否与真实
  worldserver 完全一致；真实 Tavily API 响应结构；真实交易发起时
  `PLAYER_EVENT_ON_CAN_INIT_TRADE` 的参数行为。

### 验收与迭代方式

- 每个阶段结束都应该能回答"这一步改了什么、怎么验证它工作了"，不要几个阶段的代码混在一起再统一测试。
- 阶段 2 之后，AC 侧代码原则上定型，阶段 3-5 的所有改动都应该只发生在本仓库（gateway/Lua 脚本）里，如果发现又要碰 C++（mod-llm-bridge），先回头检查是不是把"协议细节"误放进了"机制"里（参考第五节 5.5 的判断标准）。
