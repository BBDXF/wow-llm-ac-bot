# 部署指南

> 当前阶段:gateway 仍是功能骨架(阶段 3 实施中),本文档先给出部署框架,
> 具体配置项会随阶段 3 的实现逐步补充。

## 前提

- 一台能运行 `wow-llm-gateway` 二进制的 Linux 主机(x86_64)。
- 该主机需要能够:
  1. 被运行 `mod-llm-bridge` 的 worldserver 进程以 WebSocket 方式连接到(即
     `LlmBridge.GatewayUrl` 配置指向这里)。
  2. 只读访问 AzerothCore 的 `acore_world` 数据库(用于 `lookup_quest/item/loot`
     等 MCP 全局工具)。
  3. 访问所选 LLM provider 的 API(出站 HTTPS)。

## 获取二进制

CI(`.github/workflows/ci.yml`)目前只做 `go build`/`go vet`/`go test` 验证,
还没有产出发布 artifact。在阶段 3 完成基本功能后,会补一个发布 workflow 产出
跨平台二进制;在那之前,按以下方式在部署主机上自行构建:

```bash
git clone https://github.com/BBDXF/wow-llm-ac-bot.git
cd wow-llm-ac-bot
go build -o wow-llm-gateway ./cmd/gateway
```

## 运行

```bash
./wow-llm-gateway --config /etc/wow-llm-gateway/config.yaml
```

(配置文件格式待阶段 3 实现时确定,会在本文档同步更新。)

## systemd 部署(建议方式)

参考 `deploy/systemd/wow-llm-gateway.service`,安装步骤:

```bash
sudo cp wow-llm-gateway /usr/local/bin/wow-llm-gateway
sudo mkdir -p /etc/wow-llm-gateway
sudo cp config.yaml /etc/wow-llm-gateway/config.yaml   # 阶段3后提供示例
sudo cp deploy/systemd/wow-llm-gateway.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now wow-llm-gateway
```

查看日志:

```bash
journalctl -u wow-llm-gateway -f
```

## 与 AC 侧对接

在 worldserver 的 `etc/modules/mod_llm_bridge.conf` 里,确认:

```
LlmBridge.Enabled = 1
LlmBridge.GatewayUrl = ws://<本机地址>:<端口>/bridge
```

把生产用 Lua 脚本(本仓库 `lua_scripts/` 下)复制到 worldserver 运行目录的
`lua_scripts/` 子目录,`.reload ale` 或重启 worldserver 使其生效。
