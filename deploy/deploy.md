# 部署指南

## 前提

- 一台能运行 `wow-llm-gateway` 二进制的 Linux 主机(x86_64)。
- 该主机需要能够:
  1. 被运行 `mod-llm-bridge` 的 worldserver 进程以 WebSocket 方式连接到(即
     `LlmBridge.GatewayUrl` 配置指向这里)。
  2. 只读访问 AzerothCore 的 `acore_world` 数据库(用于 `lookup_quest`/
     `lookup_item` 这两个 MCP 全局工具;不配置也能运行,只是这两个工具会被禁用)。
  3. 访问所选 LLM provider 的 API(出站 HTTPS;默认配置指向 OpenAI 的
     Chat Completions API,任何 OpenAI 兼容端点都可以替换,包括自建的
     vLLM/Ollama OpenAI 兼容模式)。

## 获取二进制

```bash
git clone https://github.com/BBDXF/wow-llm-ac-bot.git
cd wow-llm-ac-bot
go build -o wow-llm-gateway ./cmd/gateway
```

(CI 目前只做 `go build`/`go vet`/`go test` 验证,还没有产出跨平台发布
artifact;需要的话可以后续加一个 release workflow。)

## 配置

```bash
cp config.example.yaml config.yaml
# 按需编辑 config.yaml:bridge/mcp 监听地址、llm.model 等
export WOW_LLM_API_KEY=sk-...                                   # LLM API key,不要写进 config.yaml
export WOW_LLM_DB_DSN="readonly:pass@tcp(127.0.0.1:3306)/acore_world"  # 可选,不配置则禁用数据库相关工具
```

配置文件完整字段说明见 `config.example.yaml` 内的注释。

## 运行

```bash
./wow-llm-gateway --config config.yaml
```

启动后会打印类似:

```
gateway: bridge listening on :8787/bridge, mcp listening on :8788/mcp
```

不带 `--config` 直接运行也可以,会使用内置默认值(等价于
`config.example.yaml` 去掉 database.dsn 和真实 api key)。

## systemd 部署(推荐方式)

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin wow-llm-gateway
sudo cp wow-llm-gateway /usr/local/bin/wow-llm-gateway
sudo mkdir -p /etc/wow-llm-gateway
sudo cp config.yaml /etc/wow-llm-gateway/config.yaml
sudo cp deploy/systemd/wow-llm-gateway.service /etc/systemd/system/
```

把 API key/DB DSN 写进一个只有 root 可读的环境文件,而不是 systemd unit
本身,并在 unit 里通过 `EnvironmentFile=` 引用(`deploy/systemd/wow-llm-gateway.service`
已经这样写好了,只需要创建这个文件):

```bash
sudo tee /etc/wow-llm-gateway/env >/dev/null <<'EOF'
WOW_LLM_API_KEY=sk-...
WOW_LLM_DB_DSN=readonly:pass@tcp(127.0.0.1:3306)/acore_world
EOF
sudo chmod 600 /etc/wow-llm-gateway/env
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now wow-llm-gateway
journalctl -u wow-llm-gateway -f
```

## 与 AC 侧对接

1. 在 worldserver 的 `etc/modules/mod_llm_bridge.conf` 里:

   ```
   LlmBridge.Enabled = 1
   LlmBridge.GatewayUrl = ws://<本机地址>:8787/bridge
   ```

2. 把本仓库 `lua_scripts/llm_bridge_bot.lua` 复制到 worldserver 运行目录的
   `lua_scripts/` 子目录。

3. `.reload ale`(或重启 worldserver)使其生效。

4. 验收:游戏内给一个 bot 发悄悄话 `!llm on`,bot 会回一句系统提示;之后再
   悄悄话跟它说点什么,如果 gateway/LLM 配置正确,bot 应该会用 LLM 生成的
   文本回复(或者判断不需要回应而保持沉默——这是 docs/design.md 第八节设计
   的正常行为,不是故障)。悄悄话发 `!llm off` 关闭。

## 已知限制(阶段 3 范围)

- 只在"被直接悄悄话"时触发,没有 ambient 事件(击杀/拾取等),见阶段 4。
- 所有 bot 共享同一套静态 prompt,没有按人设定制,见阶段 4。
- 启用/禁用是手动指令,不是"组队自动开启",见阶段 4。
- 没有联网搜索、交易场景处理、multi-agent 角色化,见阶段 5(明确推迟)。
