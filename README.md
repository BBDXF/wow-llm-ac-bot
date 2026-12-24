# wow-llm-ac-bot

让 AzerothCore + mod-playerbots 里的 bot 在保持原生 AI(战斗/任务/拾取)的同时,
多一层由 LLM 驱动的社交能力:真人可以用自然语言和同队的 bot 聊天,bot 偶尔也会
对身边发生的事(击杀、拾取、换地图)自发说一句。

bot 的回复不是模型的自由文本,而是**强制工具调用**(`bot_say` 或 `no_action`)
加上输出校验,说不说话由提示词和模型自己决定。

## 一键体验(Docker)

```bash
export WOW_LLM_API_KEY=sk-...                        # LLM 密钥(OpenAI 兼容接口)
export WOW_LLM_BASE_URL=https://api.openai.com/v1    # 可换成任何 OpenAI 兼容端点
export WOW_LLM_MODEL=gpt-4o-mini
export REALM_ADDRESS=192.168.1.10                    # 游戏客户端连接用的 IP
docker compose up -d
```

- 一个容器里包含 AzerothCore + mod-playerbots + MySQL + gateway + Lua 脚本。
- 首次启动自动建账号:`player1`–`player3` 和 `gm`(GM 3 级),密码 `wowllm`;随机 bot 默认 60 个,等级以真人平均等级为中心分布。
- 玩家自己组队,bot 入队后自动启用 LLM;退队自动关闭。
- Web 控制台:`http://<主机>:8789`,默认 `admin` / `wowllm`。
- 镜像 `ghcr.io/bbdxf/wow-llm-ac-bot` **只在打 `v*` 版本 tag 后发布**;带 `-` 的预发布
  tag(如 `v0.2.0-pre2`)不会更新 `:latest`,需要显式指定标签。
- 数据库和配置必须用命名卷;关服较慢(约 2 分钟),详见 [`deploy/deploy.md`](deploy/deploy.md)。

## 它能做什么

| | |
|---|---|
| **小队聊天** | 以中文开头的发言交给每个已启用的 bot,是否回复由提示词和模型决定(他人闲聊保持沉默);没有概率或冷却 |
| **悄悄话** | 总是交给模型判断;默认只处理以中文开头的发言(`bot.require_cjk`,悄悄话和小队都适用);playerbots 命令(`follow`、`co +tank` 等)不交给模型(`bot.block_commands`);机器人发来的私聊不转发 |
| **环境评论** | 击杀/拾取/换区域后按概率(默认 0.1)、每 bot 冷却(默认 60s)自发说一句,走普通 /say |
| **查资料** | 私聊和点名的小队提问时,模型可在最多 N 轮(默认 3)内调用工具:联网搜索、读网页、查任务/物品数据库 |
| **人设** | 按职业/种族/性别/名字生成稳定的说话风格,始终用简体中文、网游玩家口语 |
| **自查** | bot 回复前可读自己的等级、装备、背包、队友信息,不知道的不编 |
| **防护** | 并发限流 + 优先级队列、上下文长度守卫、回复长度/格式清洗、Lua 钩子绝不拦截原生消息 |

> 玩家对 bot 的命令(follow、attack 等)仍由 playerbots 原生执行,本项目不拦截;
> 原生 playerbot 的小队发言只记入历史,不触发模型。

## Web 控制台

默认开启,需要登录。页面:

- **交互记录**:一行一条事件,同一个 bot 的一次交互(收到 → 过滤/冷却 → 模型 → 查询 → 回复/沉默 → 投递)合成一组,
  能看到谁说的、回给谁、模型收到的消息摘要、游戏内投递结果和错误。
- **Gateway 日志**:gateway 运行日志,实时滚动。
- **在线角色**:汇总 + 在线玩家列表(需要 `database.dsn`)+ 启用 LLM 的 bot 列表。
- **设置**:少数热字段(冷却、环境概率、模型名、额外提示词)+ 完整配置只读展示(密钥打码)。改配置后需重启。

## MCP Server

gateway 同时是一个 MCP Server(默认只监听 `127.0.0.1:8788`,**无认证**)。工具只在这里定义一份,
内置 agent 在进程内调用同一份注册表(`bot.agent_tools` 选择哪些给模型用)。

| 工具 | 说明 |
|---|---|
| `web_search` / `http_get` | 免 key 联网搜索(360 + Bing 中国,中文 GBK 解码)与网页正文抽取 |
| `lookup_quest` / `lookup_item` | 查任务/物品文本,需要 `database.dsn` |
| `bot_query_profile` / `list_active_bots` / `bot_say` | bot 资料、已启用 bot 列表、让 bot 说话 |
| `bot_exec_command` / `bot_inspect` | 经 SOAP,**默认不注册**,需 `mcp.allow_soap` + `soap.enabled` |

完整清单与状态见 [`docs/capabilities.md`](docs/capabilities.md)。

## 不用 Docker 运行

```bash
cp config.example.yaml config.yaml
export WOW_LLM_API_KEY=sk-...
./scripts/start.sh
```

然后在 AC 侧启用 `mod-llm-bridge` 并放入 `lua_scripts/llm_bridge_bot.lua`,见 [`deploy/deploy.md`](deploy/deploy.md)。

## 文档

| 文档 | 内容 |
|---|---|
| [`deploy/deploy.md`](deploy/deploy.md) | 部署、验收、Web 控制台、已知限制 |
| [`docs/capabilities.md`](docs/capabilities.md) | 现在能做/不能做什么,每项的验证状态 |
| [`config.example.yaml`](config.example.yaml) | 全部配置项,带注释 |
| [`docs/playerbots-commands.md`](docs/playerbots-commands.md) | playerbots 常用命令汇总:`nc` / `co` 策略、让 bot 自己练级做任务 |
| [`docs/client-and-addons.md`](docs/client-and-addons.md) | 3.3.5a 客户端、中文客户端注意点、大脚/ElvUI 等插件包、playerbots 配套插件及其对本项目的影响 |
| [`docs/webui-design.md`](docs/webui-design.md) | 控制台的布局、设置页结构、游戏参数、配色与对比度、接口一览 |
| [`docs/repos.md`](docs/repos.md) | 三个仓库如何分工 |
| [`docs/design.md`](docs/design.md) | 早期调研与设计论证(历史文档,以 capabilities 为准) |

三个仓库:[AzerothCore-portable-builds](https://github.com/BBDXF/AzerothCore-portable-builds)(构建基座/CI)、
[mod-llm-bridge](https://github.com/BBDXF/mod-llm-bridge)(AC 侧 C++ 模块)、本仓库(gateway/MCP/Agent/Lua/镜像)。

## 目录结构

```
cmd/gateway/          可执行入口,接线所有组件
cmd/simulate/         模拟 AC 端连到本地 gateway 的脚本化测试
internal/bridge/      WebSocket + JSON-RPC 服务端(mod-llm-bridge 连接到这里)
internal/jsonrpc/     JSON-RPC 2.0 编解码
internal/llm/         OpenAI 兼容客户端(强制 tool_choice、限流、重试)
internal/agent/       决策编排:门控、提示词、人设、研究循环、冷却
internal/mcpserver/   MCP Server 与工具注册表(内置 agent 也走这里)
internal/webfetch/    web_search / http_get 实现
internal/worlddb/     acore_world 只读查询 + 在线玩家
internal/soap/        SOAP 客户端(默认不启用)
internal/eventlog/    内存事件与日志缓冲(仅供 Web 控制台,不落盘)
internal/webui/       Web 控制台
internal/config/      YAML 配置 + 环境变量覆盖(密钥不落盘)
internal/integration/ 端到端测试(假 LLM + 真 WebSocket)
lua_scripts/          AC 侧 Lua 钩子(.reload ale 热更新)
test/lua/             Lua 离线测试(模拟 mod-ale 接口)
docker/               一键镜像的 Dockerfile 与入口脚本
deploy/               部署文档与 systemd 单元
```

## 开发

```bash
go build ./... && go vet ./... && go test ./...
```

Go CI 每次 push 自动运行以上命令,不涉及 AC 的 C++ 编译。一键镜像只在 `v*` tag 上构建,并跑启动冒烟测试。
真实游戏里的行为(Lua API、playerbots 交互)只经离线测试对照源码,未在真实服务器上全面验证。
