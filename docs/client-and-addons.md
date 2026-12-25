# 3.3.5a 客户端与 playerbots 配套插件

本文整理"用什么客户端连、有哪些配套插件、它们和本项目(LLM 网关)怎么互相影响"。
来源是各项目的官方文档、仓库 README 与源码(2026-12 调研);标 **[源码确认]** 的是读源码得到的结论,
标 **[社区]** 的是社区通行说法,标 **[推断]** 的是依据源码做的推断、没有实测过。

## 1. 客户端

- **版本**:WotLK 3.3.5a,构建号 **12340**(AzerothCore wiki `realmlist` 表的 `gamebuild` 字段)。
- **获取**:AzerothCore 官方不提供客户端,wiki 只说"自行寻找干净的 3.3.5a 客户端"
  ([client-setup](https://www.azerothcore.org/wiki/client-setup),有[中文版](https://azerothcore.org/wiki/cn/client-setup))。
  本项目也不分发客户端。
- **常见第三方来源**(2026-12 搜索所得,**我们没有下载或校验过,链接可能失效,请自行判断安全性并杀毒**):

  | 来源 | 说明 |
  |---|---|
  | [WoWDL 客户端列表](https://wowdl.net/files/clients) | 3.3.5a.12340 的 zhCN / zhTW / enUS 等多语言完整客户端(约 16 GB);单页形如 `https://www.wowdl.net/client/World-of-Warcraft-3.3.5a.12340-zhCN`;国内访问可能需要代理 |
  | [WoW Modding:3.3.5.12340 enUS Windows Client](https://www.wowmodding.net/files/file/374-wow-33512340-enus-windows-client/) | 整理过的"干净"enUS 客户端,附完整性检查脚本;自带一个打了修复补丁的 `Wow_fixed.exe`(原版 `Wow.exe` 仍在);2024-12 发布 |
  | [MangosClients](https://github.com/MangosClients/MangosClients) | GitHub 上的种子链接汇总,3.3.5a 为英文版 |
  | 私服社区磁力/种子(Warmane、ChromieCraft、WoWMania 等) | 聚合页:[DivineTop](https://www.divinetop.com/blog/wow-wotlk-3-3-5-client-download)、[DKPminus](https://www.dkpminus.com/blog/wow-wotlk-3-3-5a-download-wrath-of-the-lich-king-client/);约 16.5 GB,种子比直链快 |
  | [NFU 怀旧社区客户端文章](https://www.nfuwow.com/strategy/detail/artid/252.html) | 国内,提供简体/繁体/英文/Mac 版及高清、汉化补丁,多为网盘,易失效;注意其中部分整合包带第三方补丁 |

  选择建议:
  - 下载后登录界面左下角应显示 `Version 3.3.5 (12340)`;用 `Wow.exe` 启动,**不要点 `Launcher.exe`**(可能触发更新)。
  - 服务端用 enUS 数据,客户端语言任意:想要中文界面选 zhCN,想少折腾选 enUS。
  - 部分中文客户端需要换专用 `wow.exe` 才能登录某些服务器(NFU 页面的说法);连本项目的一键镜像是否需要,没有验证过。
  - 整合包可能夹带登录器、插件或改过的文件,优先选"干净"版本。
- **连接**:编辑 `<客户端目录>\Data\<语言>\realmlist.wtf`(中文客户端是 `Data\zhCN`),首行写
  `set realmlist <服务器地址>`。一键镜像里地址就是你设置的 `REALM_ADDRESS`(要和 `realmlist` 表里的 address 一致)。
  用 Launcher.exe 的话还要同步改 patchlist(官方 wiki)。
- **账号**:一键镜像首次启动建好 `player1`–`player3` 和 `gm`(GM 3 级),密码 `wowllm`。

### 中文客户端要注意

- **服务端 DBC 必须是 enUS,客户端语言可以任意**:mod-playerbots 官方安装指南说明 bot 的技能系统依赖英文技能名
  ([Installation Guide](https://github.com/mod-playerbots/mod-playerbots/wiki/Installation-Guide))。
  一键镜像用的是基础镜像里的 enUS 数据,不用改。
- **想看到中文任务/物品文本**:数据库需要汉化,社区有 [gswxy/AC_db_chinese](https://github.com/gswxy/AC_db_chinese)
  **[社区]**。本项目的 `lookup_quest`/`lookup_item` 读的是服务端数据库,库里是什么语言返回就是什么语言。
- **聊天 255 字节上限 [源码确认]**:AzerothCore playerbot 分支的 `ChatHandler.cpp` 对超过 255 字节的消息直接丢弃,
  mod-playerbots 的 `SayAction` 也按 255 字节截断。中文一个字 3 字节(UTF-8),**一条消息最多约 85 个汉字**。
  本项目的回复清洗也按 255 字节截断。
- **GBK / UTF-8**:中文客户端聊天线上编码是否为 GBK,没有找到一手来源 **[社区]**;playerbot 分支源码按 UTF-8
  边界处理尾字节。本项目没有在真实中文客户端上验证过中文聊天的编码,联调时请重点确认悄悄话里的中文在
  gateway 日志里没有乱码。
- **字体**:未查到官方说明;中文客户端自带字体,英文客户端显示中文需要自行换字体(本项目未验证)。

### Linux / Wine **[社区]**

Wine 下 3.3.5a 客户端一般开箱可用(如 [Kron4ek/AzerothCore-portable-builds](https://github.com/Kron4ek/AzerothCore-portable-builds)
的说明);需要时用 DXVK。多开、高分辨率靠社区做法(每个客户端独立 WTF 配置),本项目未验证。

### 通用 UI / 功能插件包(大脚、魔盒、ElvUI 等)

3.3.5a 客户端自带界面比较朴素,玩家一般会装整合插件包。下面是 2026-12 搜索所得的来源,
**我们没有下载或校验过,网盘链接尤其容易失效,请自行判断安全性并杀毒**。安装方式都一样:
解压后把里面的文件夹放进 `<客户端目录>\Interface\AddOns\`,在**角色选择界面**点左下角"插件",
勾选"加载过期插件",再启用需要的。最常见的失败原因是文件夹套了两层。

**中文整合包**

| 插件包 | 说明 | 地址 |
|---|---|---|
| **大脚 3.3.5**(国服大脚) | 最常用的中文整合包,含界面、聊天、地图、战斗等一大批插件 | PVP100 直链:`http://pvp100.com/addons/BigFoot-3.3.5.zip`(下载页 `http://pvp100.com/download`) |
| **魔盒 3.3.5** | 多玩魔盒整合包,功能类似大脚 | PVP100 直链:`http://pvp100.com/addons/WowBox-3.3.5.zip`;NFU 整合包:`https://nfuwow.com/plugin/detail/artid/146.html` |
| **NFU 大脚整合版** | 在大脚上加了技能 ID 显示、SexyMap 小地图增强、Mendeleev 物品来源等;页面标注累计下载约 132 万次,2017-04 更新;百度网盘,页面给出的密码 `7372` | `https://nfuwow.com/plugin/detail/artid/228.html`;更多单体插件(如 Skada 3.3.5)见 `https://www.nfuwow.com/plugin/lists/catid/3.html` |
| xspio 大脚(含问号物品显示) | 2016 年的百度网盘分享,密码 `9m2v` | `http://pan.baidu.com/s/1kVjVTMB`(来源页 `https://www.xspio.com/魔兽世界3.3.5a(12340)版本插件`) |

> 大脚官网(`https://bigfoot.178.com/`)提供的"国服怀旧服(wlk)插件绿色包"面向的是官方国服怀旧服客户端,
> **不是 3.3.5a(12340)私服客户端 [推断,未核对版本号]**,不要直接当 3.3.5a 插件用。

**开源 / 可核对来源(GitHub)**

| 插件 | 说明 | 地址 |
|---|---|---|
| **ElvUI(WotLK 回移植版)** | 整体替换默认界面:头像、动作条、背包、聊天、小地图 | `https://github.com/ElvUI-WotLK/ElvUI`(zip:`.../archive/refs/heads/master.zip`) |
| **WeakAuras(WotLK 版)** | 自定义增益/冷却/触发提示 | `https://github.com/NoM0Re/WeakAuras-WotLK/releases/latest/download/WeakAuras2.zip` |
| **3.3.5a 插件合集** | 一份精选清单,每个插件附下载链接 | `https://github.com/NoM0Re/WoW-3.3.5a-Addons` |
| **SpectralWoW Addon Pack** | 一整包:DBM、Questie、Recount、AtlasLoot、Bartender4、Bagnon、Omen、GTFO、Grid、HealBot 等 | `https://github.com/spectralwow-dev/SpectralWoW-Addon-Pack` |
| **Warperia 3.3.5 插件库** | 3.3.5 版 Questie、Details!、Skada、Postal 等,按类别检索 | `https://warperia.com/wotlk-addons` |

**常见必备(按用途)**

- **任务/练级:** Questie(在地图上标任务点)、OmniCC(技能冷却数字)、AtlasLoot(副本掉落表)。
- **副本:** DBM(首领技能预警)、Skada / Recount / Details!(伤害统计)、Omen(仇恨)、GTFO(站在范围伤害里报警)。
- **治疗:** Grid、VuhDo 或 HealBot,配 Clique(点击施法)。
- **界面:** ElvUI,或者 Bartender4 / Dominos(动作条)+ Shadowed Unit Frames。

**注意事项**

- **不要同时装两套整合界面。** 例如 ElvUI 和 Bartender4 / Dominos 会出现双动作条,ElvUI 和 SexyMap 都改小地图
  (来自 WoW Prime 的实测说明 **[社区]**)。大脚/魔盒是整合包,和 ElvUI 同时用要自己取舍。
- **聊天增强类插件可能改写你发出的话 [推断,未验证]。** 如果某个插件给你发出的消息加前缀(时间戳、频道标记、表情替换),
  `bot.require_cjk` 看到的首字符就不是中文了,这句话会被过滤。遇到"明明是中文却被过滤"时,先到交互记录里看
  原文里有没有被加东西,再关掉相应插件。
- **插件和玩家命令没有关系:** 装这些插件不影响 playerbots 命令,也不影响 gateway。控制 bot 的插件见下一节。
- 中文客户端看不到"交易"和"综合"频道(NFU 页面说明 **[社区]**)。

## 2. playerbots 配套插件(装在 `Interface/AddOns/`)

官方 wiki 的推荐列表:[Playerbot Addons and Sub-Modules](https://github.com/mod-playerbots/mod-playerbots/wiki/Playerbot-Addons-and-Sub%E2%80%90Modules)。
"状态"取自 GitHub 仓库最近推送时间(2026-12 查询)。

| 插件 | 功能 | 中文客户端 | 状态 |
|---|---|---|---|
| [**MultiBot**](https://github.com/Macx-Lio/MultiBot)(Macx-Lio) | 命令面板:召唤/组队/策略/背包/阵型等 | 含 zhCN 语言文件 **[源码确认]**;README 只称实测过 enUS/deDE | 2025-07 |
| [**MultiBot-Chatless**](https://github.com/Wishmaster117/MultiBot-Chatless)(Wishmaster117) | 同样的面板,改走结构化 addon 消息,需要服务端 [mod-multibot-bridge](https://github.com/Wishmaster117/mod-multibot-bridge) | 8 种语言含 zhCN | 2026-12 活跃 |
| [**Playerbot Manager**](https://github.com/Lichborne-AC/PlayerbotManager)(Lichborne-AC) | 装备/装等/天赋/策略/团队配置管理 | 未说明 | 2026-09 |
| [**UnBot**(liyunfan1223)](https://github.com/liyunfan1223/unbot-addon) | mod-playerbots 作者基于 UnBot 改的控制插件:命令栏、策略、装备控制;需要同时安装 `UnBot` 和 `YssBossLoot` 两个目录 | README:"目前仅对中文客户端有较好支持" | 2023-12 后没有更新,仓库未归档 |
| [UnBot(noisiver 英文分支)](https://github.com/noisiver/unbot-addon) | 上面那个的英文分支 | 英文 | 仓库已归档(2024-07) |
| [PlayerbotsPanel / Broker](https://github.com/azcguy/PlayerbotsPanel) | 原生风格管理面板,自定义 addon 协议 | 未说明 | 自述 EARLY ALPHA,2024-06 后无更新 |
| [wow-addon-playerbots](https://github.com/whipowill/wow-addon-playerbots) | 命令手册 | 未说明 | 2023-05 |

**这些插件覆盖了哪些"让 bot 别只跟着你"的行为**(读它们的 Lua 源码,没有逐个在游戏里看界面):

| 行为 | MultiBot | Playerbot Manager | UnBot |
|---|---|---|---|
| `grind`(自己找怪打) | 有"Grind 模式"按钮 | 策略页有 | 策略说明里有 |
| `new rpg`(自己做任务) | 源码里搜不到 | 搜不到 | 搜不到 |
| `travel` | 搜不到 | 只看到"旅行时使用坐骑"这类条目 | 搜不到 |
| 跟随 / 停留 / 逃跑 | 有 | 有 | 有 |

所以想让 bot **自己练级、做任务**,插件基本帮不上,要直接发命令(例如 `nc +new rpg,+grind,-follow`),
见 [`docs/playerbots-commands.md`](playerbots-commands.md)。

**不装插件也能用**:所有操作都可以直接打字。命令文档见
[Playerbot Commands](https://github.com/mod-playerbots/mod-playerbots/wiki/Playerbot-Commands):

- 管理(聊天里输入):`.playerbots bot add 名字` / `remove 名字` / `add *` / `remove *` 等。
- 对单个 bot(悄悄话)或全队(小队频道):`follow`、`stay`、`attack`、`summon`、`flee`、`grind`、`stats` 等。
- 策略:`co +策略`(战斗)、`nc +策略`(非战斗),`-` 关闭、`~` 切换,`co ?` / `nc ?` 查询。

## 3. 这些插件对本项目有什么影响

### 插件是怎么给 bot 发命令的 **[源码确认]**

| 插件 | 通道 |
|---|---|
| MultiBot、UnBot、Playerbot Manager | **普通聊天**:悄悄话 / 小队 / 说话(统计 MultiBot 里 `SendChatMessage` 166 处、`SendAddonMessage` 0 处) |
| PlayerbotsBroker/Panel、MultiBot-Chatless + bridge | **addon 消息**(`SendAddonMessage`,结构化协议) |

mod-playerbots 对 addon 消息明确不当命令处理、也不出现在聊天里
(`Playerbots.cpp` 的聊天钩子排除 `LANG_ADDON`,`HandleCommand` 对 `CHAT_MSG_ADDON` 直接返回)。

### 对 LLM 网关 **[推断,没有实测]**

1. **聊天式插件的命令会进入网关。** `follow`、`co +tank` 这类命令会先经过 `bot.block_commands`(playerbots 命令名单)和 `bot.require_cjk`(中文开头)两道过滤,
   悄悄话和小队聊天都适用,通常不会交给模型。命令本身仍由 playerbots 原生执行,**本项目的 Lua 钩子从不拦截消息**。
   - 以英文开头的发言被 `require_cjk` 挡掉,只记一条 `filtered`;想用英文和 bot 聊天要把它设成 `false`,此时命令靠 `block_commands` 继续被挡。
2. **bot 对命令的回复会回流。** bot 的 `TellMaster` 悄悄话(比如 `co ?` 的结果)会再次触发聊天钩子;
   本项目对**机器人发送者的私聊不转发给模型**,并且原生 playerbot 的小队发言只记入历史、不触发模型,所以不会形成回复循环。
   这套判断依赖 mod-ale 钩子行为,**没有在真实服务器上验证过**,联调时请观察交互记录里有没有 bot 之间互相触发的记录。
3. **同一句话可能"双回复"**:playerbots 原生的闲聊预设台词和 LLM 回复可能同时出现。需要的话在 playerbots 配置里关闭原生闲聊
   (见 `docs/capabilities.md` 2.1 节)。
4. **说话(/say)频道的命令网关看不到。** 比如 Playerbot Manager 用 /say 发 `.playerbots bot add`,
   本项目只监听悄悄话、小队聊天和三种环境事件,不受影响。
5. **addon 消息类插件(Broker、Chatless)不进网关**,不会触发 LLM,也不会被聊天过滤逻辑看到。
6. 生态里同类做法可参考:mod-ollama-chat 的命令黑名单("以 playerbots 命令开头的消息不回答")。
   本项目目前没有命令黑名单,靠提示词 + 中文开头过滤。如果联调时发现模型会把命令当闲聊回复,可以加一个命令前缀黑名单。

## 3.5 聊天体验:让游戏里的聊天更像即时通讯软件 **[来源为搜索结果,未实测]**

默认聊天框把队伍、私聊、系统消息混在一起,和一群 bot 聊天时不太好用。下面是 3.3.5a(Interface 30300)上常见的聊天类插件,
都是**普通聊天通道**,和 gateway 没有冲突;安装方式同上(放进 `Interface\AddOns\`)。

| 插件 | 作用 | 适合 | 来源 |
|---|---|---|---|
| **WIM (WoW Instant Messenger) v3** | 把**私聊和队伍/公会等聊天各开成独立的标签窗口**,像 QQ/微信:每个 bot 一个窗口,可记录历史、时间戳、新消息提示 | 想要"点谁和谁聊"、队伍一页私聊各一页 | [GitHub](https://github.com/sylvanaar/wow-instant-messenger)、[WoWInterface](https://www.wowinterface.com/downloads/info5342-WIMWoWInstantMessenger.html)、[Warperia 3.3.5 版](https://warperia.com/addon-wotlk/wowinstantmessenger/) |
| **Prat 3.0** | 聊天框增强:时间戳、频道名简写、可复制文本、历史、过滤,30 多个可开关的模块 | 想保留原生聊天框,只是更好用 | [GitHub](https://github.com/sylvanaar/prat-3-0)、[WoWInterface](https://wowinterface.com/downloads/info10783-3.3.5+(415).html) |
| **Chatter** | 比 Prat 更轻的聊天增强 | 要轻量 | [Topservers 页](https://topservers.games/addons/chatter-wotlk-335a) |
| **ElvUI 自带聊天** | 如果已经在用 ElvUI,它自带聊天面板,不用再装 | 已用 ElvUI | 见第 1 节 |

建议:
- **想要"选某个 bot 私聊 / 在队伍里发话"的体验**:用 **WIM**。原生也能用 `/w 名字`、`/p`,但窗口化后不会在混乱的消息里翻找。
- **WIM 和 Prat/Chatter 一般不叠用**,选一个主用,避免两套都改聊天框。
- 注意前面第 1 节的提醒:聊天增强类插件如果给**你发出的话**加前缀(时间戳、频道标记),会让 `bot.require_cjk` 把它挡掉。
  这些插件通常只改**显示**不改发出的文字 **[未验证]**,联调时看交互记录里的原文确认。
- 这些插件只管显示和输入,**不能接麦克风,也不能和外部程序通信**,所以语音识别、朗读和"发给谁"的模式仍要靠 `wowvoice`(见 `docs/voice-design.md`)。
- 语音发出的话会由服务端 Lua 作为**真正的小队/私聊消息**回显到游戏聊天框(`docs/voice-design.md` §4.2),所以上面这些聊天插件会像对待手打的字一样处理它们 **[未验证]**。

## 4. 建议的使用方式

- **想要最省事:** 不装 bot 控制插件,直接打命令;聊天用中文,命令用英文。常用命令见
  [`docs/playerbots-commands.md`](playerbots-commands.md)。
- **用中文客户端、想要面板:** 首选 **UnBot(liyunfan1223 版)**:作者就是 mod-playerbots 的作者,明确面向中文客户端,
  装两个目录即可,不需要服务端额外安装任何东西。缺点是更新很少。
- **想要更全的面板:** MultiBot(聊天式),有 zhCN 语言文件,但作者只称测过英文和德文客户端。
- **不推荐在一键镜像里用 MultiBot-Chatless:** 它走 addon 消息,需要服务端另装 mod-multibot-bridge,一键镜像里**没有包含**。
  它的唯一优势是命令不进聊天框、不触发 gateway,而我们已经用 `bot.block_commands` 把命令挡在模型之外了。
- 用聊天式插件时,交互记录里会出现不少"过滤"事件(命令被拦住),正常。如果发现模型回复了命令文本,
  说明命令名单没覆盖到,用 `bot.extra_commands` 追加。

## 5. 没能确认的事项

- 中文客户端聊天的线上编码(GBK 还是 UTF-8);中文字体问题。
- MultiBot 原版在 zhCN 客户端上的实际运行效果。
- PlayerbotsPanel/Broker 的服务端支持是否已合入 mod-playerbots。
- 多开、高分辨率的具体方案;Chatless 的 bridge 协议细节。
- 本文第 3 节的网关行为都没有在真实服务器上测过。
