# playerbots 常用命令:nc / co 策略汇总

本文整理"队伍里的 bot 除了跟着打怪,还能怎么指挥"。来源是
[Playerbot Commands wiki](https://github.com/mod-playerbots/mod-playerbots/wiki/Playerbot-Commands)(2026-12 读取)
和 mod-playerbots 源码(`Ai/Base/StrategyContext.h` 等)。**以下命令的游戏内实际效果我们都没有实测**;
标 **[推断]** 的是依据名字或源码做的推断,wiki 没有说明。

## 1. 基本语法

聊天里直接输入(不用装插件):

- **对单个 bot:** 悄悄话给它。
- **对整个队伍:** 小队频道(`/p`)或团队频道(`/r`)。
- **按分组或职业筛选:** 前面加 `@`,如 `@tank follow`、`@dps attack`、`@group1 follow`、`@druid rtsc toggle`;
  可用 `@tank`、`@dps`、`@heal`、`@ranged`、`@rangeddps`、`@meleedps`、`@职业名`、`@group1`,多组写 `@group2-5,8`。

策略分两类,**`co` 是战斗策略,`nc` 是非战斗策略**:

```
nc +策略1,-策略2,~策略3     # + 加入  - 移除  ~ 切换
co +策略1,-策略2
nc ?        # 查询该 bot 当前有哪些非战斗策略
co ?        # 查询战斗策略
nc !        # 把非战斗策略重置为默认(co ! 同理)
```

> **策略会被重置。** 源码里 `ResetStrategies` 会在 bot 登录、重新指定主人、进战场、部分队伍变动时
> 清空所有策略并恢复默认(`PlayerbotAI.cpp`、`PlayerbotMgr.cpp`、`BattleGroundJoinAction.cpp`)。
> 所以你设置的 `nc` 策略可能在这些事件之后失效,需要重新发。

## 2. nc(非战斗)常用策略

下表中带 wiki 说明的是官方文档确认的。

| 命令 | 作用 |
|---|---|
| `nc +new rpg` | 跟随"新 rpg 策略":做任务,与 `grind` 配合 |
| `nc +grind` | 没有目标时自己找附近、等级合适的怪去打 |
| `nc -follow` / `nc +follow` | 取消 / 恢复跟随主人 |
| `nc +food` | 开始吃喝(`-food` 停止) |
| `nc +pvp` | 开启 PvP 模式 |
| `nc +loot` | 拾取所有物品(随机 bot 加减此策略需要 GM 权限;`grind` 也会带上拾取) |

**让 bot 不再只是跟着你,自己练级、做任务**(wiki 原话):

```
/p nc +new rpg,+grind,-follow
```

要点(wiki):
- 玩家自己创建的 bot("Altbot")**默认不会自己练级和做任务**,随机 bot("Rndbot")才会。上面这条命令是让 Altbot
  "大致做到"这一点:先把它们拉进队伍(只有 1 个时在队伍外悄悄话也可以),发命令,然后可以解散队伍。
- 要恢复跟随:把三项反过来,`nc +follow,-new rpg,-grind` **[推断,wiki 没写,按 + / - 语法]**。

源码里还有这些非战斗策略名,wiki 没有逐条说明,用途按名字推测 **[推断]**:

`rpg`(旧版 rpg)、`travel`(去目的地)、`explore`(探索)、`maintenance`(整备:学技能、补消耗品、修理)、
`sit`、`mount`、`gather`(采集)、`fishing`/`master fishing`(钓鱼)、`worldbuff`、`guild`、`group`、`lfg`、`battleground`

## 3. co(战斗)常用策略

| 命令 | 作用 |
|---|---|
| `co +tank` | 用仇恨技能(战士/圣骑/德鲁伊熊形) |
| `co +dps` | 用输出技能 |
| `co +heal` | 专注治疗(萨满/牧师/德鲁伊/圣骑) |
| `co +aoe` / `co +assist` | 同时打多个怪 / 一次集火一个 |
| `co +boost` | 用大招(爆发) |
| `co +threat` | 输出避免拉仇恨 |
| `co +grind` | 战斗里"打任何看得见的目标,然后换下一个" |
| `co +avoid aoe` | 自动躲大部分有害范围技能 |
| `co +save mana` | 治疗保蓝 |
| `co +healer dps` | 治疗蓝够时也输出 |
| `co +behind` | 绕到目标背后 |
| `co +pull` / `co +pull back` | 坦克远程拉怪 / 拉完回到起点 |
| `co +wait for attack` | 战斗开始后等几秒再动手,时间用 `wait for attack time 5` 设置 |
| `co +mark rti` | 给未标记的敌人自动打图标 |

## 4. 常用直接命令(悄悄话或小队)

| 命令 | 作用 |
|---|---|
| `summon` | 把 bot 召唤到你身边 |
| `follow` / `flee` / `stay` | 跟随 / 无视一切跑向你 / 原地不动 |
| `attack` | 攻击你选中的目标 |
| `do attack my target` | 覆盖当前动作,攻击你选中的目标,失败会告诉你 |
| `grind` | 攻击任何可见目标 |
| `release` / `revive` | 死亡时放尸 / 在灵魂医者附近复活 |
| `leave` | 离开队伍 |
| `give leader` | 如果 bot 是队长,把队长交给你 |
| `lfg` | bot 加入你的队伍,补一个坦克/治疗/输出的位置 |
| `help` | bot 告诉你它接受的命令 |
| `stats` / `spells` / `who` | 状态 / 技能 / 简介 |
| `maintenance` | 整备:学全技能、补消耗品、附魔、修理 |
| `autogear` | 自动配装(选项见 wiki) |
| `rti 骷髅` 等 | 设置优先攻击的图标(`skull`、`cross`、`circle`、`star`、`square`、`triangle`、`diamond`、`moon`) |

## 5. rpg 状态命令(wiki "RPG Commands")

`rpg status` 查看当前状态;`rpg status idle` / `rest` / `wander random`(随机漫游)/ `wander npc`(逛附近 NPC)/
`go grind` / `go camp` / `travel flight` / `outdoor pvp` / `do quest`(做日志里第一个能做的任务);
`rpg do quest [任务ID]` 可以直接让 bot 去做任意有效任务。

## 6. 和本项目的关系

- 这些命令由 playerbots 原生执行,**本项目的 Lua 钩子从不拦截它们**。
- 悄悄话和小队聊天里的命令会先经过 `bot.block_commands`(playerbots 命令名单)和 `bot.require_cjk`(中文开头)两道过滤,
  不会交给 LLM,事件流里记一条"过滤"。详见 [`docs/capabilities.md`](capabilities.md)。
- 命令是英文,所以不会和中文对话混在一起;想让 bot 听懂中文指令("去练级吧")需要给 agent 增加"改变行为"工具,
  目前**没有实现**。
- 其他命令速查:wiki 的 [Playerbot Commands](https://github.com/mod-playerbots/mod-playerbots/wiki/Playerbot-Commands)、
  [Playerbot Macro Collection](https://github.com/mod-playerbots/mod-playerbots/wiki/Playerbot-Macro-Collection)(把常用命令做成宏)。
