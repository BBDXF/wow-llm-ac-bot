# Wow_LLM_AC_BOT

**给 3.3.5a(巫妖王之怒)单人 / 小队私服准备的"有人气的世界"。**
AzerothCore + mod-playerbots 一键镜像,外加一个 LLM 网关:让机器人像真人一样聊天、回应、做事。

目标很具体:你一个人(或几个朋友)开服,打开游戏时,世界里有等级和你相近的人在跑图、组队、聊天、
拍卖行里有东西可买,你对队友说句"别跟了,自己去练级",它就真的去了。

## 一键体验

```bash
export WOW_LLM_API_KEY=sk-...                        # LLM 密钥(任何 OpenAI 兼容接口)
export WOW_LLM_BASE_URL=https://api.openai.com/v1
export WOW_LLM_MODEL=gpt-4o-mini
export REALM_ADDRESS=192.168.1.10                    # 游戏客户端连接用的 IP
docker compose up -d
```

- 一个容器:AzerothCore + mod-playerbots + MySQL + 网关 + Lua 脚本。
- 首次启动自动建账号 `player1`–`player3` 和 `gm`(GM 3 级),密码 `wowllm`。
- 控制台:`http://<主机>:8789`,默认 `admin` / `wowllm`。
- 数据库和配置必须用命名卷;关服约 2 分钟。细节见 [`deploy/deploy.md`](deploy/deploy.md)。
- 镜像 `ghcr.io/bbdxf/wow-llm-ac-bot` 只在打 `v*` 版本 tag 后发布;带 `-` 的预发布 tag 不更新 `:latest`,要显式指定标签。

## 这个定制版本的特色

**1. bot 会说话,而且知道什么时候该闭嘴**
- 悄悄话、队伍发言交给 LLM 判断;模型选择"回复"或"沉默"(强制工具调用 + 输出校验,不是自由文本)。
- 击杀、拾取、换地图时偶尔自发说一句(默认概率 0.1,每个 bot 冷却 60 秒)。
- 按职业、种族、性别生成稳定的说话风格,简体中文、网游口语;回复前能读自己的等级、装备、队友信息,不知道的不编。
- 需要时会查资料:联网搜索、读网页、查任务/物品数据库(免 key)。
- 玩家的命令(`follow`、`co +tank` 等)仍由 playerbots 原生执行,不进模型。

**2. 按对话切换 bot 的行为**
玩家说"跟着我 / 在这等着 / 自己去练级",模型会调用 `bot_act`,在跟随、待命、自己做任务练级之间切换,并回一句话。
命令是固定的,模型不能自己写命令。

**3. 等级以真人为中心**
随机 bot 默认 60 个。每次服务器启动后,按真人平均等级分配:60% 在平均等级上下 10 级,10% 更低,30% 更高。
控制台有按钮可以随时重新分配。不改服务端代码。

**4. 拍卖行有东西**
首次启动自动建一个专用账号和角色,拍卖行机器人默认开启:往三个拍卖行挂物品,也收购玩家挂的物品。

**5. 在网页里调"游戏手感"**
约 50 项参数分组可调,保存后重启服务器生效:经验、声望、荣誉倍率,按品质的掉率、金币,怪物血量/伤害/刷新、
尸体保留,副本与死亡规则,拍卖行,bot 数量与活跃度,线程数等。另有延后重启(5 秒到 1 小时,可取消)、
改随机 bot 的名字(加职业前缀、换中文网名)、常用 GM 命令速查。

**6. 对服务端侵入最小**
游戏逻辑全在网关(Go)和一个 Lua 脚本里;基础镜像只额外打了一个极小的 playerbots 补丁(`llm-nochat`
静音策略,避免 LLM bot 和预设台词双回复)。

## 控制台

默认开启、需要登录;界面固定为窗口大小,只有中间内容区滚动,浅色/深色主题可切换。

- **交互记录**:一次交互(收到 → 过滤/冷却 → 模型 → 查询 → 回复/沉默/行为 → 投递)合成一组,默认收起。
- **Gateway 日志**、**在线角色**(在线玩家、启用 LLM 的 bot、随机 bot 改名)、**常用指令**。
- **设置**:基础配置、bot 等级分布、游戏参数、拍卖行机器人、延后重启、完整配置(只读,密钥打码)。
- 右上角「关于」:仓库链接与使用说明。

设计说明见 [`docs/webui-design.md`](docs/webui-design.md)。

> 以下截图的数据是演示用的假数据(预览环境未连接游戏服务器)。

![交互记录(浅色)](docs/images/conversations-light.png)
![交互记录(深色)](docs/images/conversations-dark.png)
![bot 等级分布](docs/images/settings-levels.png)
![拍卖行机器人](docs/images/settings-ahbot.png)
![关于](docs/images/about.png)

## 不用 Docker 运行

```bash
cp config.example.yaml config.yaml
export WOW_LLM_API_KEY=sk-...
./scripts/start.sh
```

然后在 AzerothCore 侧启用 `mod-llm-bridge` 并放入 `lua_scripts/llm_bridge_bot.lua`,见 [`deploy/deploy.md`](deploy/deploy.md)。
这种部署没有上面的等级分布、游戏参数、拍卖行、延后重启(它们依赖一键镜像里的启动脚本)。

## MCP

网关同时是一个 MCP Server(默认只听 `127.0.0.1:8788`,**无认证**),工具只定义一份,内置 agent 在进程内调用同一份:
`web_search`、`http_get`、`lookup_quest`、`lookup_item`、`bot_query_profile`、`list_active_bots`、`bot_say`;
`bot_exec_command` / `bot_inspect` 经 SOAP,默认不注册。完整清单与验证状态见 [`docs/capabilities.md`](docs/capabilities.md)。

## 文档

| 文档 | 内容 |
|---|---|
| [`deploy/deploy.md`](deploy/deploy.md) | 部署、环境变量、验收、已知限制 |
| [`docs/capabilities.md`](docs/capabilities.md) | 能做/不能做什么,每项的验证状态 |
| [`config.example.yaml`](config.example.yaml) | 全部配置项,带注释 |
| [`docs/playerbots-commands.md`](docs/playerbots-commands.md) | playerbots 常用命令:`nc` / `co` 策略、让 bot 自己练级 |
| [`docs/client-and-addons.md`](docs/client-and-addons.md) | 客户端、中文客户端注意点、插件包 |
| [`docs/webui-design.md`](docs/webui-design.md) | 控制台设计 |
| [`docs/customization-research.md`](docs/customization-research.md) | 3.3.5a 私服定制的参考资料与可行性分析 |
| [`docs/repos.md`](docs/repos.md) | 三个仓库如何分工 |
| [`docs/design.md`](docs/design.md) | 早期设计论证(历史文档,以 capabilities 为准) |

## 仓库与镜像

- 本仓库:网关、控制台、Lua 脚本、一键镜像。
- [AzerothCore-portable-builds](https://github.com/BBDXF/AzerothCore-portable-builds):基础镜像 `ghcr.io/bbdxf/azerothcore-portable`。
- [mod-llm-bridge](https://github.com/BBDXF/mod-llm-bridge):AzerothCore 端桥接模块。

## 状态与使用声明

- 网关的 Go 代码有单元和集成测试(CI 自动跑);**Lua 钩子、playerbots 交互、等级分布、拍卖行、延后重启、改名等
  依赖真实服务器的部分,主要靠离线测试对照源码,没有在真实服务器上全面验证**,遇到问题请提 Issue。
- **本项目自己的代码仅供学习与研究使用,禁止商用。** 依赖的 AzerothCore、mod-playerbots 等上游项目保留各自的许可证。
- 欢迎贡献代码、提 Issue 和改进意见。

## 开发

```bash
go build ./... && go vet ./... && go test ./...
```

Go CI 每次 push 自动运行;一键镜像只在 `v*` tag 上构建,并跑启动冒烟测试。
