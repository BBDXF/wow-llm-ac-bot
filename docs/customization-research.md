# 3.3.5a 私服定制:参考资料与可行性分析

整理于 2026-12。资料来自联网搜索结果,**多数链接没有逐个打开核实,也没有在本镜像里实测**;
文中凡写"未验证"的都是推断。

## 1. 参考资料

### 私服现状(3.3.5a 仍是主流)
- privateserverhub 统计:WotLK 约 92 个服在线、约 6.2 万玩家;Vanilla 约 1.7 万;其余版本都在几千人以下。
  <https://www.privateserverhub.com/wow-private-servers-in-numbers>
- 3.3.5a 的内核仍是 AzerothCore / TrinityCore。<https://wowprivateservers.vercel.app/blog/tracker-snapshot-august-2026>
- 官方正式服 12.1.7(至暗之夜),私服里 Cata 以后版本稀少且不完整。

### 官方文档
- 安装模块:<https://www.azerothcore.org/wiki/installing-a-module>(中文 `/wiki/cn/installing-a-module`)
- 模块目录(数百个模块):<https://azerothcore.org/catalogue.html>
- 创建模块:<https://www.azerothcore.org/wiki/create-a-module>
- Eluna 用法:<https://github.com/ElunaLuaEngine/Eluna/blob/master/docs/USAGE.md>;API:<https://azerothcore.org/pages/eluna/>
- mod-ale(AzerothCore 自己的 Lua 引擎,不是原版 Eluna 的无条件替代):<https://github.com/azerothcore/mod-ale>
- 配置文件说明:<https://www.azerothcore.org/wiki/how-to-work-with-conf-files>;
  全部倍率:`worldserver.conf.dist`

### playerbots 调参(最实用)
- 配置 wiki:<https://github.com/mod-playerbots/mod-playerbots/wiki/Playerbot-Configuration>
  (`MapUpdate.Threads = 4~6`、`PlayerLimit = 0`、`LeaveGroupOnLogout.Enabled = 1` 等)
- 安装指南(含 MySQL 调优:`skip-log-bin`、`innodb_buffer_pool_size` 约占内存一半、`READ-COMMITTED`):
  <https://github.com/mod-playerbots/mod-playerbots/wiki/Installation-Guide>
- 排错(bot 从 50–200 起步;多模块冲突在副本里崩溃):<https://github.com/mod-playerbots/mod-playerbots/wiki/Troubleshooting>

### 现成组合方案(可对照模块清单与默认配置)
- lathcf/azerothcore-playerbots-docker-automated(`.env` 调倍率和 bot 数,含 AI 聊天):
  <https://github.com/lathcf/azerothcore-playerbots-docker-automated>
- Jslquintero/azerothcore-linux-repack(默认组合很全):<https://github.com/Jslquintero/azerothcore-linux-repack>
- nennas/singleplayer-wow(1700 bot 实测,"生机度"参数):<https://github.com/nennas/singleplayer-wow/blob/main/docs/GUIDE.md>
- uStOoPiA 搭建指南(模块推荐):<https://www.ustoopia.nl/world-of-warcraft/build-a-world-of-warcraft-wotlk-server-on-ubuntu-using-azerothcore-with-playerbots-in-2026>
- linux.org.ru 俄文系列(一套验证过的版本组合):<https://www.linux.org.ru/articles/games/18260586>
- 空队问题的三种思路(PartyBots / Playerbots / 单人缩放):<http://realmlist.org/resources/guides/how-private-servers-fill-empty-groups>

### 与我们方向相近的项目
- mod-ollama-chat(用本地 Ollama 让 bot 聊天):<https://github.com/DustinHendrickson/mod-ollama-chat>
- mod-pbc(角色向的 LLM + Playerbots 集成):<https://github.com/deseven/mod-pbc>

### 中文教程
- AZCore Blog 的模块开发、Eluna 进阶、playerbots 指南:<https://blog.azcore.top/azerothcore/>
- awesome-wow-335-dev 服务端开发(配置 → SQL → Lua → C++ 模块 → 改核心的取舍):
  <https://github.com/haha2345/awesome-wow-335-dev/blob/main/docs/zh-CN/06-server-development.md>
- 客户端定制(DBC + MPQ):<https://sogladev.github.io/articles/azerothcore-modding>

## 2. 我们已有的基础

基础镜像 `build-server.sh` 已经**编译进**这些模块:playerbots、individual-progression、autobalance、
mod-ale、ah-bot-plus、solo-lfg、random-enchants、TimeIsTime、weather_vibe、transmog-plus、multibot-bridge、
mod-llm-bridge。入口脚本 `allinone-entrypoint.sh` 已经会按环境变量改写 `playerbots.conf`
(`set_conf`),网关有"延后重启"能力。

所以多数定制只是**改配置**,不需要重新编译基础镜像。这些模块在镜像里默认开没开、默认值是多少,**未核实**
(要看镜像内 `etc/modules/*.conf`)。

## 3. 分类分析

### A. 只改配置(容易移植,不用编译)——优先
| 功能 | 做法 | 与目标契合度 |
|---|---|---|
| 经验/金币/掉落/声望倍率 | `worldserver.conf` 的 `Rate.*`,入口脚本用 sed 改写,做成 `WOW_XP_RATE` 等环境变量 | 高:单人/小队体验最直接的开关 |
| bot 生机度 | `RandomBotRpgChance`、`RandomBotInvitePlayer`、`RandomBotGuildNearby`、`RandomBotAutoJoinBG` | 高:让随机 bot 更像真人,会主动邀请玩家,和 LLM 聊天互补 |
| bot 等级范围/分布 | `RandomBotMinLevel/MaxLevel`、`LevelBrackets.*`(已并入 playerbots,**未核实**) | 高:避免全是满级或全是 1 级 |
| 性能 | `MapUpdate.Threads`、`PlayerLimit = 0`、MySQL 调优(`skip-log-bin` 等) | 高:一键镜像里 MySQL 是自带的,调优能直接改善卡顿 |
| autobalance / solo-lfg | 确认已启用;`.ab setoffset` 调难度;`.reload config` 可热加载 | 高:一个人带 bot 下副本需要它 |
| ah-bot-plus | 开启并设置物品数量 | 中:让交易、LLM 的物品查询更有内容 |
| Warden 关闭 | `Warden.Enabled = 0` | 中:局域网自用没必要 |

做成网页的"游戏参数"面板,写入配置后用"延后重启"生效,复用现有机制,改动小。

### B. 只改网关/Lua(容易,与 LLM 目标最契合)
| 功能 | 说明 | 契合度 |
|---|---|---|
| 让 bot 按对话切换行为 | 做成 LLM 工具,把"去练级""跟着我"翻译成 `nc +grind` / `nc +follow`(命令表已在 `docs/playerbots-commands.md`)。需要设计防误触和白名单 | 很高:这是玩家的直接反馈 |
| LLM NPC | Eluna 放一个 NPC,点击对话转给网关。不改服务端 | 高 |
| bot 人设/记忆 | 全在网关里做 | 高 |
| 网页常用 GM 命令 | 已完成 | — |

### C. 需要重新编译基础镜像(中等,收益较小)
junk-to-gold、learnspells、no-hearthstone-cooldown、reagent-bank、账号通用坐骑/成就、npc-beastmaster、
assistant、dungeonmaster 等。多是独立小模块,但:每个都可能要手动补数据库表;基础镜像 CI 很久;
每增一个模块,升级时就多一份冲突面。建议只在玩家明确提出需求时再加,每次一个。

### D. 不建议
- **individual-progression 与 playerbots 同时重度使用**:多个来源提到副本里崩溃;模块已编译进镜像,但应
  确认它的默认状态(**未核实**),若默认启用,需要评估是否关闭。
- 改核心源码/协议、客户端 MPQ 补丁:维护成本高,和"便于合并上游"的原则冲突。
- 移植到其他版本(Cata 以后):bot 生态缺失。

## 4. 建议的优先顺序

1. **核实现状**:进入运行中的容器,看 `etc/modules/` 下各模块 conf 的默认值,特别是 individual-progression、
   autobalance、solo-lfg、ah-bot 是否启用。
2. **加"游戏参数"环境变量**:经验/金币倍率、bot 生机度、等级范围、`MapUpdate.Threads`、Warden,
   写进入口脚本和部署文档(一次小改动)。
3. **MySQL 调优**:检查自带 MySQL 的配置,加入 `skip-log-bin` 等。
4. **让 bot 按对话切换行为**:LLM 工具 + 白名单,需要先设计。
5. 视玩家反馈再决定要不要加 C 类模块。

## 5. 风险与未验证项
- 所有搜索资料的链接和说法没有逐个核实;模块版本会随时间变化。
- 配置项名称在不同 playerbots 版本里可能不同(`Playerbots.` 与 `AiPlayerbot.` 前缀都出现过),
  入口脚本现有 `set_conf` 用的是 `Playerbots.` 前缀,新增前需对照镜像内实际文件。
- 修改倍率是否影响 bot(`RandomBotXPRate` 会再乘一次)未验证。

## 6. 已落地(A 类 + B 类第一项)

- 随机 bot 默认 60 个;等级以真人平均等级为中心(60% 在 ±10 级、10% 更低、30% 更高),每次服务器启动应用一次,网页按钮可重做,`internal/levelmgr`。
- 网页「设置」页:bot 等级分布、游戏参数(`internal/gameparams`)。
- 可选游戏参数环境变量(倍率、线程数、Warden、bot 邀请/战场/公会/活跃度),见 `deploy/deploy.md`。
- `bot_act`:按对话切换 bot 行为(follow / stay / roam),`internal/agent/behavior.go`、`internal/botctl`。

## 7. "bot 更像人"目标下,各参考方案可借鉴的点

见对话记录;要点:lathcf 方案的 `.env` 驱动、nennas 的"生机度"参数、官方 LevelBrackets 动态分布、
mod-ollama-chat / mod-pbc 的 LLM 接入方式(对比我们的事件过滤与冷却设计)、Jslquintero 的账号通用坐骑/成就与 ah-bot。
