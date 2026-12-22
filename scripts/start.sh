#!/usr/bin/env bash
# scripts/start.sh -- single entry point to build (if needed) and run the
# gateway, with upfront checks for the things that most commonly trip up a
# first run (missing config file, missing secrets). This does NOT manage
# AzerothCore/worldserver itself -- that's a separate process from a
# separate repo (see docs/repos.md); this only starts the Go gateway
# process documented in this repo's README/deploy/deploy.md.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

CONFIG_PATH="${WOW_LLM_CONFIG:-config.yaml}"
BIN_PATH="${WOW_LLM_BIN:-./bin/gateway}"

log() { echo "[start.sh] $*" >&2; }

if [[ ! -f "$CONFIG_PATH" ]]; then
  log "未找到配置文件 $CONFIG_PATH。"
  log "请先复制模板: cp config.example.yaml $CONFIG_PATH，然后按需修改。"
  log "也可以通过 WOW_LLM_CONFIG=/path/to/config.yaml 指定别的路径。"
  exit 1
fi

# Pull out the handful of settings start.sh needs to sanity-check, without
# adding a YAML-parsing dependency to a shell script: grep is good enough
# for "is this feature turned on", the Go program itself does real parsing
# and validation.
is_enabled() { grep -qE "^\s*${1}:\s*true\s*$" "$CONFIG_PATH"; }

# Fixed default credentials for the web dashboard. This service is meant for
# a trusted LAN, so a well-known default beats a random one-off password that
# nobody can find; override by exporting the variables before running.
export WOW_LLM_WEBUI_PASSWORD="${WOW_LLM_WEBUI_PASSWORD:-wowllm}"
WEBUI_USER="$(grep -E '^\s*username:' "$CONFIG_PATH" | head -1 | sed -E 's/.*username:\s*"?([^"]*)"?.*/\1/')"
WEBUI_USER="${WEBUI_USER:-admin}"

MISSING=0
check_secret() {
  local var="$1" why="$2"
  if [[ -z "${!var:-}" ]]; then
    log "警告: 环境变量 $var 未设置 ($why)"
    MISSING=1
  fi
}

check_secret WOW_LLM_API_KEY "LLM API key，没有它 bot 无法调用模型"
if is_enabled "soap.enabled"; then
  check_secret WOW_LLM_SOAP_PASSWORD "config.yaml 里 soap.enabled: true，需要 SOAP 账号密码"
fi
if grep -qE '^\s*api_key_env:\s*"WOW_LLM_TAVILY_API_KEY"' "$CONFIG_PATH" && [[ -z "${WOW_LLM_TAVILY_API_KEY:-}" ]]; then
  log "提示: 未设置 WOW_LLM_TAVILY_API_KEY，web_search 工具将不会注册(这是允许的，非致命)。"
fi

if [[ "$MISSING" -eq 1 ]]; then
  log "以上变量缺失会导致对应功能不可用或启动失败；仍要继续请按 Ctrl+C 取消，或先导出变量后重跑本脚本。"
fi

if [[ ! -x "$BIN_PATH" ]]; then
  log "未找到可执行文件 $BIN_PATH，正在编译 (go build ./cmd/gateway)…"
  mkdir -p "$(dirname "$BIN_PATH")"
  go build -o "$BIN_PATH" ./cmd/gateway
fi

WEBUI_PORT="$(grep -E '^\s*listen:\s*":[0-9]+"' "$CONFIG_PATH" | tail -1 | sed -E 's/.*:([0-9]+)".*/\1/')"
log "================ 启动信息 ================"
log "Web 管理界面: http://<本机IP>:${WEBUI_PORT:-8789}"
log "  账号: ${WEBUI_USER}"
log "  密码: ${WOW_LLM_WEBUI_PASSWORD}  (默认值,可通过 WOW_LLM_WEBUI_PASSWORD 覆盖;仅建议局域网使用)"
log "AC 侧连接 (LlmBridge.GatewayHost/GatewayPort/GatewayPath): <本机IP> / 8787 / /ale-bridge"
log "MCP 端点: http://<本机IP>:8788/mcp"
log "在 Web 界面修改配置后,需重启本脚本(Ctrl+C 后重新运行)才生效"
log "=========================================="
log "启动: $BIN_PATH -config $CONFIG_PATH"
exec "$BIN_PATH" -config "$CONFIG_PATH"
