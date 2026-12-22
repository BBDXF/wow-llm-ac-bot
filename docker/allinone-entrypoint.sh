#!/usr/bin/env bash
# Runs the gateway (restarted if it exits) next to AzerothCore, and shuts both
# down cleanly on `docker stop`.
set -u
cd /opt/acore

CFG=/config/config.yaml
[ -f "$CFG" ] || cp /opt/acore/gateway-config.default.yaml "$CFG"

# Fixed, LAN-friendly defaults (override with -e). The dashboard credentials
# are printed below.
export WOW_LLM_WEBUI_PASSWORD="${WOW_LLM_WEBUI_PASSWORD:-wowllm}"
# The bundled MySQL listens on 127.0.0.1:3308 with a passwordless root; only
# reachable inside the container. Gives lookup_quest/lookup_item their data.
export WOW_LLM_DB_DSN="${WOW_LLM_DB_DSN:-root@tcp(127.0.0.1:3308)/acore_world}"

echo "================ wow-llm-ac-bot ================"
echo "Web dashboard : http://<host>:8789   user: admin   password: ${WOW_LLM_WEBUI_PASSWORD}"
echo "Game realm    : set REALM_ADDRESS to the IP clients use (default 127.0.0.1)"
if [ -z "${WOW_LLM_API_KEY:-}" ]; then
  echo "WARNING: WOW_LLM_API_KEY is not set -- bots cannot call the model until it is."
fi
echo "Config file   : $CFG (edit via dashboard, then 'docker restart')"
echo "================================================"

(
  while true; do
    ./gateway -config "$CFG"
    echo "[allinone] gateway exited ($?), restarting in 3s" >&2
    sleep 3
  done
) &
supervisor=$!

./docker-entrypoint.sh &
ac=$!

# docker stop -> SIGTERM. Ask worldserver to shut down gracefully; start-server.sh
# then stops authserver and mysqld itself and exits, which ends `wait` below.
stop() { pkill -TERM -f "/bin/worldserver" 2>/dev/null; }
trap stop TERM INT

while kill -0 "$ac" 2>/dev/null; do
  wait "$ac"
done
kill "$supervisor" 2>/dev/null
exit 0
