# 生产用 Lua 脚本

这里存放跑在 AC 侧 `mod-ale`(`lua_scripts/`)里的**生产**脚本——即真实业务逻辑所在之处,
用 `mod-llm-bridge` 暴露的四个通用原语(`RpcEmit`/`RpcCall`/`RpcRegisterHandler`/
`RpcRegisterNotification`)定义具体协议(事件、动作、查询字段)。

与 `mod-llm-bridge` 仓库自己的 `lua_scripts/llm_bridge_echo_test.lua` 的区别:
那个脚本只是 mod-llm-bridge 自身 CI 集成测试用的假协议回声测试,不代表真实业务;
这里的脚本才是真正部署进生产服务器、和本仓库 gateway 协议一一对应的代码。

部署方式:见 `../deploy/deploy.md`——脚本内容需要复制(或软链接)到 worldserver 运行
目录下的 `lua_scripts/` 子目录,然后 `.reload ale` 或重启 worldserver 生效。

目前为空:阶段 3 的协议细节(事件钩子、`bot.say` 等处理器)尚未实现,将在阶段 3
工作中填充。
