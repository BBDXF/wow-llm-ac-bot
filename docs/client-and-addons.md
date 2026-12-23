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

## 2. playerbots 配套插件(装在 `Interface/AddOns/`)

官方 wiki 的推荐列表:[Playerbot Addons and Sub-Modules](https://github.com/mod-playerbots/mod-playerbots/wiki/Playerbot-Addons-and-Sub%E2%80%90Modules)。
"状态"取自 GitHub 仓库最近推送时间(2026-12 查询)。

| 插件 | 功能 | 中文客户端 | 状态 |
|---|---|---|---|
| [**MultiBot**](https://github.com/Macx-Lio/MultiBot)(Macx-Lio) | 命令面板:召唤/组队/策略/背包/阵型等 | 含 zhCN 语言文件 **[源码确认]**;README 只称实测过 enUS/deDE | 2025-07 |
| [**MultiBot-Chatless**](https://github.com/Wishmaster117/MultiBot-Chatless)(Wishmaster117) | 同样的面板,改走结构化 addon 消息,需要服务端 [mod-multibot-bridge](https://github.com/Wishmaster117/mod-multibot-bridge) | 8 种语言含 zhCN | 2026-12 活跃 |
| [**Playerbot Manager**](https://github.com/Lichborne-AC/PlayerbotManager)(Lichborne-AC) | 装备/装等/天赋/策略/团队配置管理 | 未说明 | 2026-09 |
| [**UnBot**](https://github.com/noisiver/unbot-addon) | 命令栏、策略、装备控制 | README:"目前仅对中文客户端有较好支持" | 仓库已归档(2024-07) |
| [PlayerbotsPanel / Broker](https://github.com/azcguy/PlayerbotsPanel) | 原生风格管理面板,自定义 addon 协议 | 未说明 | 自述 EARLY ALPHA,2024-06 后无更新 |
| [wow-addon-playerbots](https://github.com/whipowill/wow-addon-playerbots) | 命令手册 | 未说明 | 2023-05 |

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

## 4. 建议的使用方式

- **想要最省事**:不装插件,直接打命令;聊天用中文,命令用英文。
- **想要面板**:选 MultiBot(聊天式)或 MultiBot-Chatless(addon 消息式,不会往聊天框里刷命令,也不会触发网关)。
  使用 Chatless 需要服务端额外安装 mod-multibot-bridge,一键镜像里**没有包含**。
- 使用聊天式插件时,留意交互记录里是否出现大量"收到 → 沉默"的命令事件(正常,只是浪费一次模型调用);
  如果模型反而回复了命令文本,说明提示词需要加强或需要加命令黑名单。

## 5. 没能确认的事项

- 中文客户端聊天的线上编码(GBK 还是 UTF-8);中文字体问题。
- MultiBot 原版在 zhCN 客户端上的实际运行效果。
- PlayerbotsPanel/Broker 的服务端支持是否已合入 mod-playerbots。
- 多开、高分辨率的具体方案;Chatless 的 bridge 协议细节。
- 本文第 3 节的网关行为都没有在真实服务器上测过。
