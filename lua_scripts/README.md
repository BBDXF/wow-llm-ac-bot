# 生产用 Lua 脚本

这里存放跑在 AC 侧 `mod-ale`(`lua_scripts/`)里的**生产**脚本——即真实业务逻辑所在之处,
用 `mod-llm-bridge` 暴露的四个通用原语(`RpcEmit`/`RpcCall`/`RpcRegisterHandler`/
`RpcRegisterNotification`)定义具体协议(事件、动作、查询字段)。

与 `mod-llm-bridge` 仓库自己的 `lua_scripts/llm_bridge_echo_test.lua` 的区别:
那个脚本只是 mod-llm-bridge 自身 CI 集成测试用的假协议回声测试,不代表真实业务;
这里的脚本才是真正部署进生产服务器、和本仓库 gateway 协议一一对应的代码。

部署方式:见 `../deploy/deploy.md`——脚本内容需要复制(或软链接)到 worldserver 运行
目录下的 `lua_scripts/` 子目录,然后 `.reload ale` 或重启 worldserver 生效。

## `llm_bridge_bot.lua`(阶段 3)

- 玩家对某个 bot 悄悄话发 `!llm on` / `!llm off` 手动开启/关闭该 bot 的 LLM 交互
  (自动"组队开启/脱离关闭"是阶段 4 的工作)。
- 已开启的 bot,收到悄悄话会 `RpcEmit("bot.event.chat", ...)` 推给 gateway。
- 注册 `bot.say`/`bot.query.profile`/`bot.list_active`,供 gateway 的
  agent/MCP 工具(见本仓库 `internal/agent`、`internal/mcpserver`)调用。
- 文件头部的注释里标注了"需要上线验证"的具体 API 调用——这些是对照 mod-ale
  C++ 源码(而不是实跑)确认的,第一次真实部署时需要重点观察日志。
