# wow-llm-ac-bot

Wow_LLM_AC_BOT 项目的业务面主仓库:设计文档、生产用 Lua 脚本、Go 编写的
gateway(WebSocket/JSON-RPC 桥接服务端)+ MCP Server + LLM Agent。

这个项目让 AzerothCore + mod-playerbots 里的部分 bot 在保持原生 AI(战斗/
任务/拾取)的同时,叠加一层由 LLM 驱动的社交/决策能力——真人可以和这些 bot
用自然语言交流,bot 的回应经过结构化工具调用 + 多层校验,而不是直接信任模型
的自由文本输出。

## 这个项目分三个仓库

- **[BBDXF/AzerothCore-portable-builds](https://github.com/BBDXF/AzerothCore-portable-builds)** — 构建基座 / CI
- **[BBDXF/mod-llm-bridge](https://github.com/BBDXF/mod-llm-bridge)** — AC 侧 C++ 伴生模块(机制层)
- **本仓库** — 业务面:设计文档 + 生产 Lua 脚本 + gateway + MCP Server + LLM Agent

三者如何配合、改动归属哪个仓库,详见 [`docs/repos.md`](docs/repos.md)。

## 完整设计文档

[`docs/design.md`](docs/design.md) 是全部调研结论、架构决策和分阶段执行计划
(十节,含已完成的阶段 0-5)。

## 当前支持的功能清单

[`docs/capabilities.md`](docs/capabilities.md)——不想看设计推导过程,只想知道
"现在到底能做什么、不能做什么"看这份就够了,按状态(已验证/待验证/明确不
支持)分类列出全部 MCP 工具、事件门控、启用方式等。

## 目录结构

```
docs/            设计文档(design.md 全局方案 + repos.md 仓库关系)
lua_scripts/     生产用 Lua 脚本(.reload ale 热更新,与本仓库协议一一对应)
cmd/gateway/     Go 可执行入口
internal/bridge/     WebSocket + JSON-RPC 2.0 服务端(mod-llm-bridge 连接到这里)
internal/mcpserver/  MCP Server:bot_say / lookup_quest / ... 工具实现
internal/agent/      LLM Agent 编排(门控、prompt、工具调用循环)
deploy/          部署脚本与文档
```

## 当前状态

阶段 0-2(AC 侧基座 + 机制层验证)已在 AC 侧仓库完成；本仓库承载的阶段 3-5
(MCP Server + LLM Agent + 扩大范围/事件门控 + 联网搜索/SOAP/交易)代码已
全部完成并通过自动化闭环测试,细节见 `docs/design.md` 第十节。真实 LLM/
真实游戏客户端联调是部署后的下一步，见 `deploy/deploy.md`"已知限制"小节。

## 目录结构

```
docs/                设计文档(design.md 全局方案 + repos.md 仓库关系)
lua_scripts/         生产用 Lua 脚本(.reload ale 热更新,与本仓库协议一一对应)
cmd/gateway/         Go 可执行入口,wire 所有组件
internal/jsonrpc/    JSON-RPC 2.0 编解码(与 mod-llm-bridge 的线缆格式一致)
internal/bridge/     WebSocket + JSON-RPC 服务端(mod-llm-bridge 连接到这里)
internal/llm/        LLM 客户端(OpenAI 兼容 Chat Completions,强制 tool_choice)
internal/agent/      LLM Agent 编排(门控、人设模板化、prompt、工具调用循环)
internal/mcpserver/  MCP Server:bot_say / lookup_quest / bot_exec_command 等工具 + 输出校验
internal/worlddb/    acore_world 只读查询(lookup_quest/lookup_item)
internal/soap/       AzerothCore SOAP 客户端(bot_exec_command/bot_inspect,阶段5)
internal/webfetch/   bot agent 的 web_search / http_get(免 key,国内引擎,GBK 解码,正文抽取)
internal/eventlog/   内存环形缓冲区,记录最近的聊天/ambient事件+决策(供webui展示)
internal/webui/      仪表盘 + 配置表单(Basic Auth,默认开启,改配置后需重启)
internal/config/     YAML 配置加载 + 环境变量覆盖(密钥不落盘)+ Store(写回 config.yaml)
internal/integration/ 端到端闭环测试(假 LLM + 真 WebSocket,验证完整协议栈)
scripts/start.sh     统一启动脚本(检查配置/密钥、按需编译、启动)
deploy/              部署脚本与文档
config.example.yaml  配置文件模板
```

## 开发

```bash
go build ./...
go vet ./...
go test ./...
```

CI(`.github/workflows/ci.yml`)在每次 push/PR 时自动跑以上三条命令,秒级完成,
不涉及、不触发 AC 的 C++ 编译。

## 部署

见 [`deploy/deploy.md`](deploy/deploy.md)。
