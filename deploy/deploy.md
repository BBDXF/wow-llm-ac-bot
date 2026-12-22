# 部署指南

## 前提

- 一台能运行 `wow-llm-gateway` 二进制的 Linux 主机(x86_64)。
- 该主机需要能够:
  1. 被运行 `mod-llm-bridge` 的 worldserver 进程以 WebSocket 方式连接到(即
     `LlmBridge.GatewayHost`/`GatewayPort`/`GatewayPath` 配置指向这里)。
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
gateway: bridge listening on :8787/ale-bridge, mcp listening on :8788/mcp
```

不带 `--config` 直接运行也可以,会使用内置默认值(等价于
`config.example.yaml` 去掉 database.dsn 和真实 api key)。

## 一键镜像(AzerothCore + gateway,推荐给想直接玩的人)

```bash
export WOW_LLM_API_KEY=sk-...
export WOW_LLM_BASE_URL=https://api.openai.com/v1   # 任何 OpenAI 兼容端点
export WOW_LLM_MODEL=gpt-4o-mini
export REALM_ADDRESS=192.168.1.10                    # 游戏客户端连接用的 IP
docker compose up -d        # 使用仓库根目录的 docker-compose.yml
```

- 镜像 `ghcr.io/bbdxf/wow-llm-ac-bot`:基于我们自己的 AC 镜像
  (`ghcr.io/bbdxf/azerothcore-portable`,由 AzerothCore-portable-builds 仓库构建发布),
  叠加 gateway、`llm_bridge_bot.lua`、已启用 `LlmBridge` 的配置和统一入口。一个容器里同时跑
  MySQL、authserver、worldserver 和 gateway。
- Web 界面 `http://<主机>:8789`,默认账号 `admin`、密码 `wowllm`(启动日志会打印;用
  `WOW_LLM_WEBUI_PASSWORD` 覆盖)。在界面里改配置后 `docker compose restart`。
- 持久化:`config` 卷放 `config.yaml`,`database` 卷放游戏数据库——**必须用命名卷**,Docker 才会用镜像里
  已初始化好的数据库给空卷做初始化。
- 不要发布 3308 端口(容器内 MySQL 的 root 没有密码)。
- 停止较慢:关服要让约 100 个随机 bot 下线并落库,compose 里 `stop_grace_period: 150s`;手动
  `docker stop` 请加 `-t 150`。CI 实测(启动 20 秒就停)优雅关服成功,退出码 0,但耗时 134 秒。
- 离线导入:`docker pull ghcr.io/bbdxf/wow-llm-ac-bot:latest && docker save ... | gzip > stack.tar.gz`,
  目标机 `docker load < stack.tar.gz`(镜像体积较大,含游戏地图数据)。
- 已在 CI 验证:镜像能启动、worldserver 完成初始化、AC 的 mod-llm-bridge 连上 gateway、Lua 脚本
  无加载错误、Web 界面默认凭据可登录且未带凭据返回 401。**未验证:** 真实游戏客户端连接、真实 LLM、
  数据库卷重启后保留数据。

## Docker(仅 gateway,不含 AzerothCore 本身)

```bash
docker build -t wow-llm-gateway .
docker run -d --name wow-llm-gateway \
  -p 8787:8787 -p 8788:8788 -p 8789:8789 \
  -e WOW_LLM_API_KEY=sk-... \
  -v $(pwd)/config.yaml:/config.yaml:ro \
  wow-llm-gateway -config /config.yaml
```

只打包本仓库的 gateway 二进制(`Dockerfile`,多阶段构建,最终镜像基于
`distroless/static`,体积很小)。**不包含** AzerothCore/worldserver/地图数据——
那部分继续按 `docs/repos.md` 里说的,跟随 `AzerothCore-portable-builds`
仓库的产物单独部署、单独运行(该仓库目前只有一个按月触发、30 天过期的 CI
build artifact,还没有发布 Docker 镜像;"整个服务端也打包进一个离线镜像"
是后续单独排期的工作,不在这次范围内)。

> 本机沙箱环境没有 Docker,这个 Dockerfile 未经实际 `docker build` 验证,
> 只做了代码审查层面的检查(多阶段构建逻辑、`go.mod` 要求的 Go 版本与
> `golang:1.25-alpine` 基础镜像匹配)。首次使用请确认能跑通。

## 统一启动脚本

```bash
cp config.example.yaml config.yaml   # 第一次运行必须先有这个文件
export WOW_LLM_API_KEY=sk-...
./scripts/start.sh
```

`scripts/start.sh` 会:检查 `config.yaml` 是否存在、检查已开启的功能
(SOAP/web_search/webui)对应的密钥环境变量是否设置(缺失只警告,不强制退出)、
如果 `bin/gateway` 还没编译就自动 `go build`,然后启动。`WOW_LLM_CONFIG`/
`WOW_LLM_BIN` 两个环境变量可以覆盖默认的配置文件路径/二进制路径。

## systemd 部署(推荐的生产方式)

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
   LlmBridge.GatewayHost = "<本机地址>"
   LlmBridge.GatewayPort = 8787
   LlmBridge.GatewayPath = "/ale-bridge"
   ```

2. 把本仓库 `lua_scripts/llm_bridge_bot.lua` 复制到 worldserver 运行目录的
   `lua_scripts/` 子目录。

3. `.reload ale`(或重启 worldserver)使其生效。

4. 验收(阶段 3,手动悄悄话):游戏内给一个 bot 发悄悄话 `!llm on`,bot 会回
   一句系统提示;之后再悄悄话跟它说点什么,如果 gateway/LLM 配置正确,bot
   应该会用 LLM 生成的文本回复(或者判断不需要回应而保持沉默——这是
   docs/design.md 第八节设计的正常行为,不是故障)。悄悄话发 `!llm off` 关闭。

5. 验收(阶段 4,组队自动启用):把一个 bot 拉进自己的队伍,它应自动获得
   LLM 交互能力(无需 `!llm on`);退出队伍后自动关闭。击杀/拾取/换区域后,
   偶尔(按 `ambient_reply_probability` 配置的概率)会看到 bot 主动说一句话。

6. 验收(阶段 5,可选功能,需对应配置项打开才会注册对应工具):
   - `soap.enabled: true` 时,MCP 工具列表应出现 `bot_exec_command`/`bot_inspect`
     (需要 AC 侧 `SOAP.Enabled = 1` 且账号有 GM 权限)。
   - 配置了 `WOW_LLM_TAVILY_API_KEY` 时,MCP 工具列表应出现 `web_search`。
   - 真人尝试对一个"非队友"的 LLM bot 发起交易,应被自动拒绝(本地规则,
     不经过 LLM,见 `lua_scripts/llm_bridge_bot.lua` 的 "Trade" 小节)。

## Web 管理界面(默认开启)

浏览器打开 `http://<本机地址>:8789`(HTTP Basic Auth,账号默认 `admin`)。
通过 `scripts/start.sh` 启动时默认账号 `admin`、密码 `wowllm`(**固定默认值,
启动时会打印出来**,仅适合局域网;可用 `WOW_LLM_WEBUI_PASSWORD` 覆盖)。直接
运行二进制且未设置该环境变量时,会随机生成一次性
密码并打印到日志(`journalctl -u wow-llm-gateway | grep webui` /
`docker logs <容器>`),重启后会变,想固定请设置该环境变量。不想要界面可在
`config.yaml` 里 `webui.enabled: false`。

可以看到:

- 最近的聊天/ambient 事件和 bot 的决策(`bot_say`/`no_action`),内存环形
  缓冲区,**不落盘**,重启后清空;
- 当前启用 LLM 交互的 bot 列表;
- 一个表单,编辑 `reply_min_cooldown_seconds` / `ambient_reply_probability` /
  `llm.model`。保存会把整份配置写回 `config.yaml`(**手写注释会丢失**),
  **并且需要重启 gateway 才生效**,页面会提示:
  `systemctl restart wow-llm-gateway` 或 `docker restart <容器名>`。
  其余配置项(监听地址、DSN、SOAP 等)同样只能改文件后重启。

## 已知限制

- SOAP 的 XML envelope/namespace(`internal/soap`)是按 AzerothCore/TrinityCore/
  MaNGOS 一脉相承的约定实现的,未对照真实 worldserver 验证过,首次使用请
  留意 `bot_exec_command`/`bot_inspect` 的报错信息,必要时调整 envelope。
- 交易场景只做了"是否允许发起交易"这一级的本地规则决策(同队允许、否则拒绝),
  不经过 LLM(同步钩子,见 docs/design.md 第六节 gap 4 的说明);交易窗口内
  具体物品选择的深度交互仍是明确推迟项,不在当前范围。
- ASR/TTS、外置语音聊天软件:完全在这套设计范围之外,见 docs/design.md
  第十节阶段 5。
- multi-agent 角色化编排:架构上已经支持(所有消息都带 `botGuid` 路由,
  persona 通过 `bot_query_profile` 动态生成),不需要额外代码;如果你想要
  "不同角色用不同底层模型"这种更强的隔离,目前还没有现成配置项,需要时
  可以在 `internal/config`/`internal/agent` 里加一个按角色选模型的映射。
