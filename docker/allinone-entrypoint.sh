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

# Accounts created on first start (skipped if they already exist). AzerothCore
# account names/passwords: letters and digits, password <= 16 chars.
PLAYER_ACCOUNTS="${WOW_PLAYER_ACCOUNTS:-player1,player2,player3}"
ACCOUNT_PASSWORD="${WOW_ACCOUNT_PASSWORD:-wowllm}"
GM_ACCOUNT="${WOW_GM_ACCOUNT:-gm}"
GM_PASSWORD="${WOW_GM_PASSWORD:-wowllm}"

# Random bots populate the world; keep the default small so problems are easy
# to debug (the stock config uses 100). Rewritten on every start.
RANDOM_BOTS="${WOW_RANDOM_BOTS:-40}"
sed -i -E "s|^Playerbots\.MinRandomBots = .*|Playerbots.MinRandomBots = ${RANDOM_BOTS}|; s|^Playerbots\.MaxRandomBots = .*|Playerbots.MaxRandomBots = ${RANDOM_BOTS}|" etc/modules/playerbots.conf

# playerbots' own chatter (preset replies to whispers/party/say, dungeon and
# trade suggestions, greetings, world/trade-channel broadcasts) would answer
# the same lines as the LLM.
#   * If this image's playerbots has the "llm-nochat" strategy (patched base
#     image), the Lua script mutes just the LLM-enabled bots, so the rest of
#     the world keeps chatting: native chatter stays ON by default.
#   * Otherwise the only switch is global, so it is turned OFF by default.
# WOW_NATIVE_CHAT=1 / 0 overrides either way. Command handling (follow, co +x,
# ...) is unaffected. Rewritten on every start.
if [ -z "${WOW_NATIVE_CHAT:-}" ]; then
  if grep -q "llm-nochat" ./bin/worldserver 2>/dev/null; then WOW_NATIVE_CHAT=1; else WOW_NATIVE_CHAT=0; fi
fi
set_conf() { # key value
  if grep -qE "^Playerbots\\.$1 *=" etc/modules/playerbots.conf; then
    sed -i -E "s|^Playerbots\\.$1 *=.*|Playerbots.$1 = $2|" etc/modules/playerbots.conf
  else
    echo "Playerbots.$1 = $2" >> etc/modules/playerbots.conf
  fi
}
if [ "${WOW_NATIVE_CHAT:-0}" = "1" ]; then
  NATIVE_CHAT="on"
else
  NATIVE_CHAT="off"
  for k in RandomBotTalk EnableBroadcasts RandomBotSuggestDungeons EnableGreet; do set_conf "$k" 0; done
fi
# Mentioning an item in chat opens a trade window with the bot (playerbots default; made explicit).
set_conf EnableAutoTradeOnItemMention "${WOW_AUTO_TRADE:-1}"

echo "================ wow-llm-ac-bot ================"
echo "Web dashboard : http://<host>:8789   user: admin   password: ${WOW_LLM_WEBUI_PASSWORD}"
echo "Game accounts : ${PLAYER_ACCOUNTS} (password: ${ACCOUNT_PASSWORD}); GM: ${GM_ACCOUNT} (password: ${GM_PASSWORD})"
echo "Random bots   : ${RANDOM_BOTS} (set WOW_RANDOM_BOTS to change)"
echo "Native bot chatter: ${NATIVE_CHAT} (WOW_NATIVE_CHAT=1/0 to override; llm-nochat strategy in playerbots: $(grep -q llm-nochat ./bin/worldserver 2>/dev/null && echo yes || echo no)); auto-trade on item mention: ${WOW_AUTO_TRADE:-1}"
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

# worldserver's console reads stdin and treats EOF as "shut down", so feed it
# from a FIFO we hold open ourselves; account setup writes commands to it.
CONSOLE=/tmp/ac-console
rm -f "$CONSOLE"; mkfifo "$CONSOLE"
exec 3<>"$CONSOLE"

./docker-entrypoint.sh < "$CONSOLE" &
ac=$!

mysql_q() {
  ./libs/ld-linux-x86-64.so.2 --library-path ./libs ./mysql/bin/mysql --no-defaults \
    --socket=/tmp/mysql_acore.sock -u root -N -B -e "$1" 2>/dev/null
}

# Create missing accounts through AzerothCore's own console commands (no
# hand-rolled password hashing). Runs in the background once MySQL is up.
ensure_account() {  # name password [gmlevel]
  local name="$1" pass="$2" level="${3:-}"
  if [[ ! "$name" =~ ^[A-Za-z0-9]{1,16}$ || ! "$pass" =~ ^[A-Za-z0-9]{1,16}$ ]]; then
    echo "[init] skipping account '$name': name/password must be 1-16 letters or digits" >&2
    return
  fi
  local upper="${name^^}"
  if [ "$(mysql_q "SELECT COUNT(*) FROM acore_auth.account WHERE username='${upper}'")" = "0" ]; then
    echo "account create ${name} ${pass}" >&3
    if [ -n "$level" ]; then
      # `account create` writes to the DB asynchronously; setting the level
      # before the row exists makes AzerothCore record it for account id 0
      # (observed in CI), so wait until the account is really there.
      for _ in $(seq 1 30); do
        [ "$(mysql_q "SELECT COUNT(*) FROM acore_auth.account WHERE username='${upper}'")" != "0" ] && break
        sleep 1
      done
      echo "account set gmlevel ${name} ${level} -1" >&3
    fi
    echo "[init] requested account ${name}${level:+ (GM level $level)}"
  fi
}

(
  for _ in $(seq 1 600); do
    sleep 1
    [ -S /tmp/mysql_acore.sock ] && [ -n "$(mysql_q "SELECT COUNT(*) FROM acore_auth.account")" ] && break
  done
  IFS=',' read -ra players <<< "$PLAYER_ACCOUNTS"
  for acct in "${players[@]}"; do ensure_account "${acct// /}" "$ACCOUNT_PASSWORD"; done
  ensure_account "$GM_ACCOUNT" "$GM_PASSWORD" 3
) &

# Keep the game logs from growing without bound (e.g. a looping playerbots
# warning once wrote 15k lines/min): every 5 minutes, empty any *.log over
# WOW_LOG_MAX_MB (default 50). Kept deliberately crude: the live process keeps
# appending to the same file.
(
  max_mb="${WOW_LOG_MAX_MB:-50}"
  while true; do
    sleep 300
    for f in ./*.log; do
      [ -f "$f" ] || continue
      if [ "$(( $(stat -c %s "$f") / 1048576 ))" -ge "$max_mb" ]; then
        : > "$f"
        echo "[allinone] truncated $f (over ${max_mb} MB)"
      fi
    done
  done
) &

# docker stop -> SIGTERM. Ask worldserver to shut down gracefully; start-server.sh
# then stops authserver and mysqld itself and exits, which ends `wait` below.
stop() { pkill -TERM -f "/bin/worldserver" 2>/dev/null; }
trap stop TERM INT

while kill -0 "$ac" 2>/dev/null; do
  wait "$ac"
done
kill "$supervisor" 2>/dev/null
exit 0
