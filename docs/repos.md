# 仓库关系说明

Wow_LLM_AC_BOT 项目分散在三个 GitHub 仓库里，职责严格分层、按"改动频率"和"语言/生命周期"划分边界。理解这三者的关系，是理解整个项目结构的关键。

```
┌─────────────────────────────────────────────────────────────────────┐
│ BBDXF/AzerothCore-portable-builds  (fork of Kron4ek/...)              │
│ ─────────────────────────────────────────────────────────────────── │
│ 角色：构建基座 / CI 基础设施                                            │
│ 内容：build-server.sh、GitHub Actions workflow、mod-ale 版本锁定修复    │
│ 改动频率：几乎不变（只有新增/调整某个模块的编译步骤时才碰）                │
│ 产物：一个包含 worldserver/authserver 二进制 + 全部模块(含              │
│       mod-playerbots/mod-ale/mod-llm-bridge) 的完整可运行服务端        │
└─────────────────────────────────────────────────────────────────────┘
                              │ 把 mod-llm-bridge 作为普通模块
                              │ clone 进 modules/ 一起编译
                              ▼
┌─────────────────────────────────────────────────────────────────────┐
│ BBDXF/mod-llm-bridge                                                  │
│ ─────────────────────────────────────────────────────────────────── │
│ 角色：AC 侧的"机制"伴生模块（C++，随 worldserver 一起编译运行）          │
│ 内容：WebSocket 客户端 + JSON-RPC 2.0 编解码 + 四个通用 Lua 原语        │
│       (RpcEmit/RpcCall/RpcRegisterHandler/RpcRegisterNotification)    │
│       + 仅供 mod-llm-bridge 自身 CI 使用的测试脚本/假网关               │
│ 改动频率：低（阶段 2 后原则上定型，见 docs/design.md 第十节验收说明）    │
│ 不包含：任何具体的事件类型/方法名/业务逻辑——那些完全下放到 Lua           │
└─────────────────────────────────────────────────────────────────────┘
                              │ 常驻 WebSocket + JSON-RPC 2.0 连接
                              │ (worldserver 进程作为客户端发起连接)
                              ▼
┌─────────────────────────────────────────────────────────────────────┐
│ BBDXF/wow-llm-ac-bot  (本仓库)                                        │
│ ─────────────────────────────────────────────────────────────────── │
│ 角色：业务面主仓库 —— 设计文档 + 生产 Lua 脚本 + gateway + MCP Server   │
│       + LLM Agent，全部用 Go 编写                                     │
│ 内容：                                                                │
│   docs/            全局设计文档（本文档 + design.md，调研结论/方案/计划）│
│   lua_scripts/      生产用 Lua 脚本：用 mod-llm-bridge 的四原语定义     │
│                     具体协议（事件钩子、bot.say 等动作处理器），跑在     │
│                     AC 侧的 mod-ale 里，.reload ale 热更新              │
│   cmd/gateway/      Go 可执行入口                                     │
│   internal/bridge/  WebSocket+JSON-RPC 2.0 服务端，mod-llm-bridge 连它 │
│   internal/mcpserver/ MCP Server：bot_say / lookup_quest / ... 工具   │
│   internal/agent/   LLM Agent 编排（prompt、门控、工具调用循环）        │
│   deploy/           部署脚本与文档                                    │
│ 改动频率：高——这是项目持续迭代的主战场（阶段 3-5 全部在这里发生）        │
└─────────────────────────────────────────────────────────────────────┘
```

## 为什么这样分

1. **编译成本差异巨大，必须隔离**
   AzerothCore 完整编译约 1-1.5 小时(C++, 见 AzerothCore-portable-builds 的 CI)；mod-llm-bridge 作为它的一个模块，改动同样要触发这个完整编译。而 Go 的 gateway/Agent 代码编译是秒级的。把业务逻辑(经常改)放进会触发一小时编译的仓库里，会让每次业务迭代都要付出一小时的编译代价——这正是 docs/design.md 第五节 5.5"C++ 只固化机制"原则在仓库层面的体现。

2. **mod-llm-bridge 的"协议中立"设计决定了它不该承载业务**
   mod-llm-bridge 只提供四个通用 RPC 原语,不知道任何具体的 method 名字或字段结构。具体协议(事件叫什么、bot_say 的参数长什么样)是 Lua 脚本定义的,而这些 Lua 脚本属于"会跟着 gateway 协议一起迭代"的部分,理应和 gateway/Agent 代码放在同一个仓库、同一次提交里修改,保证两边协议定义不会在提交历史里脱节。这就是为什么**生产用 lua_scripts 放在本仓库,而不是 mod-llm-bridge 仓库**——mod-llm-bridge 仓库里的 `lua_scripts/` 只保留它自己 CI 集成测试需要的 echo 测试脚本。

3. **AzerothCore-portable-builds 保持"纯基座"便于将来复用/同步上游**
   这个 fork 之所以不直接塞 mod-llm-bridge 源码进去,而是在 CI workflow 里 clone 单独的 mod-llm-bridge 仓库作为一个模块,是为了保留"随时可以同步上游 Kron4ek 更新"的能力——基座仓库里混入越多自定义业务代码,将来 merge 上游改动的冲突就越大。

## 协议变更时，各仓库各自的改动范围

| 变更类型 | AzerothCore-portable-builds | mod-llm-bridge | wow-llm-ac-bot |
|---|---|---|---|
| 新增一种事件/一个 MCP 工具/调整 prompt | 不动 | 不动 | 改 `lua_scripts/` + `internal/` |
| 新增一个 AC 核心配置项(如地图数据源) | 改 `build-server.sh` | 不动 | 不动 |
| mod-llm-bridge 需要覆盖更底层的 C++ 钩子 | 不动(除非要调整编译步骤) | 改 C++ 源码 | 可能同步改协议文档 |
| 换传输协议本身(如 WebSocket 换 gRPC) | 不动 | 改 C++ 源码 | 改 `internal/bridge/` |
| 升级 Kron4ek 上游基座版本 | 改此仓库(merge upstream) | 不动 | 不动 |

## CI 职责划分

- **AzerothCore-portable-builds**:`gh workflow run` 触发完整 AC 编译 + mod-llm-bridge 集成测试(假网关),验证"C++ 机制层"端到端可用。耗时约 1-1.5 小时。
- **mod-llm-bridge**:(当前)没有独立 CI,依赖 AzerothCore-portable-builds 的 workflow 拉取它并编译测试;后续如需要可以加轻量 lint/格式检查。
- **wow-llm-ac-bot**(本仓库):独立、快速的 Go CI(`go build`/`go vet`/`go test`),秒级到分钟级,不依赖、不触发 AC 编译。这是业务面能够高频迭代的关键保障。

## 最终交付形态(已实现,见 `docker/Dockerfile.allinone`)

本仓库的最终产物是**一键启动镜像**:以我们自己维护的 AzerothCore 镜像
(由 `AzerothCore-portable-builds` 仓库发布,内含 worldserver/authserver、
mod-playerbots、mod-ale、mod-llm-bridge)为基础镜像做**二次包装**:

```
ARG AC_IMAGE=ghcr.io/bbdxf/azerothcore-portable:<tag>
FROM ${AC_IMAGE}
  + COPY gateway 二进制
  + COPY lua_scripts/llm_bridge_bot.lua  → worldserver 的 lua_scripts/
  + COPY config 模板 + 启动入口(同时拉起 MySQL/authserver/worldserver/gateway)
```

(原计划,现已按此实现;CI 见 `.github/workflows/allinone.yml`)依赖顺序:`AzerothCore-portable-builds` 的 CI 发布基础镜像 `ghcr.io/bbdxf/azerothcore-portable`,本仓库再引用它构建最终镜像 `ghcr.io/bbdxf/wow-llm-ac-bot`(可 `docker save` 离线导出)。最终镜像**只在打 `v*` 版本 tag 后**由 CI 构建发布(普通提交只跑 Go CI)。本仓库不再单独发布 gateway-only 镜像。
