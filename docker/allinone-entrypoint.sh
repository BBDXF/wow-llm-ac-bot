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

# set_conf KEY VALUE: rewrite "Playerbots.KEY = ..." in the playerbots config.
set_conf() { sed -i -E "s|^Playerbots\.$1 = .*|Playerbots.$1 = $2|" etc/modules/playerbots.conf; }

# The dashboard's bot-rename page writes UPDATE statements here and asks
# worldserver to stop through the console FIFO; see the main loop below.
export WOW_RENAME_SQL=/config/rename-bots.sql
export WOW_RESTART_MARKER=/config/restart-server
export WOW_AC_CONSOLE=/tmp/ac-console
# The gateway keeps the random bots' level brackets centred on the real players
# (60% within +-10 levels of their average, 10% below, 30% above) by rewriting
# this file and sending "reload config". WOW_BOT_LEVELS=off disables it.
export WOW_PLAYERBOTS_CONF=/opt/acore/etc/modules/playerbots.conf
# Gameplay settings saved from the dashboard (validated KEY=VALUE lines); they
# override the environment variables below. Applied at every server start.
export WOW_GAMEPARAMS=/config/gameparams.env
if [ -f "$WOW_GAMEPARAMS" ]; then set -a; . "$WOW_GAMEPARAMS"; set +a; fi

# Random bots populate the world (stock config: 500; 60 keeps a small LAN server
# light). Rewritten on every start.
RANDOM_BOTS="${WOW_RANDOM_BOTS:-60}"
sed -i -E "s|^Playerbots\.MinRandomBots = .*|Playerbots.MinRandomBots = ${RANDOM_BOTS}|; s|^Playerbots\.MaxRandomBots = .*|Playerbots.MaxRandomBots = ${RANDOM_BOTS}|" etc/modules/playerbots.conf

# playerbots' own chatter (preset replies to whispers/party/say, dungeon and
# trade suggestions, greetings, world/trade-channel broadcasts) stays ON by
# default: the world keeps chatting. Bots answered by the LLM are muted
# individually by the Lua script via the "llm-nochat" strategy (needs the
# patched base image; without it those bots may double-reply, roughly 1 in 5
# whispers, and always when named). WOW_NATIVE_CHAT=0 switches the global
# chatter off instead. Command handling (follow, co +x, ...) is unaffected.
# Rewritten on every start.
if [ "${WOW_NATIVE_CHAT:-1}" != "0" ]; then
  NATIVE_CHAT="on"
  # explicit, so a restart after WOW_NATIVE_CHAT=0 restores the stock values
  for k in RandomBotTalk EnableBroadcasts RandomBotSuggestDungeons; do set_conf "$k" 1; done
  set_conf EnableGreet 0
else
  NATIVE_CHAT="off"
  for k in RandomBotTalk EnableBroadcasts RandomBotSuggestDungeons EnableGreet; do set_conf "$k" 0; done
fi
# Mentioning an item in chat opens a trade window with the bot (playerbots default; made explicit).
set_conf EnableAutoTradeOnItemMention "${WOW_AUTO_TRADE:-1}"

# Optional gameplay knobs. Each is applied only when its variable is set (so
# the stock value stays otherwise); values must be plain numbers. Rewritten on
# every start. See deploy/deploy.md.
is_num() { case "$1" in ''|*[!0-9.]*) return 1;; esac; }
set_ah() { sed -i -E "s|^AuctionHouseBot\.$1[[:space:]]*=.*|AuctionHouseBot.$1 = $2|" etc/modules/mod_ahbot.conf; }
set_world() { sed -i -E "s|^$1[[:space:]]*=.*|$1 = $2|" etc/worldserver.conf; }
# knob VAR playerbots|world KEY...  (world: several keys may share one variable)
knob() {
  local var="$1" file="$2" v; shift 2
  v="${!var:-}"; [ -n "$v" ] || return 0
  is_num "$v" || { echo "[allinone] ignoring $var='$v' (not a number)" >&2; return 0; }
  for k in "$@"; do
    case "$file" in
      world) set_world "$k" "$v" ;;
      ahbot) set_ah "$k" "$v" ;;
      *) set_conf "$k" "$v" ;;
    esac
  done
  echo "[allinone] $var=$v applied to $*"
}
knob WOW_RATE_XP world Rate.XP.Kill Rate.XP.Quest Rate.XP.Quest.DF Rate.XP.Explore
knob WOW_RATE_REP world Rate.Reputation.Gain
knob WOW_RATE_HONOR world Rate.Honor
knob WOW_RATE_TALENT world Rate.Talent
knob WOW_REST_INGAME world Rate.Rest.InGame
knob WOW_REST_OFFLINE world Rate.Rest.Offline.InTavernOrCity Rate.Rest.Offline.InWilderness
knob WOW_START_LEVEL world StartPlayerLevel
knob WOW_START_MONEY world StartPlayerMoney
knob WOW_RATE_MONEY world Rate.Drop.Money
knob WOW_RATE_REWARD_MONEY world Rate.RewardBonusMoney
knob WOW_DROP_POOR world Rate.Drop.Item.Poor
knob WOW_DROP_NORMAL world Rate.Drop.Item.Normal
knob WOW_DROP_UNCOMMON world Rate.Drop.Item.Uncommon
knob WOW_DROP_RARE world Rate.Drop.Item.Rare
knob WOW_DROP_EPIC world Rate.Drop.Item.Epic
knob WOW_DROP_LEGENDARY world Rate.Drop.Item.Legendary
knob WOW_DROP_REFERENCED world Rate.Drop.Item.Referenced
knob WOW_DROP_REFERENCED_AMOUNT world Rate.Drop.Item.ReferencedAmount
knob WOW_RATE_MINING world Rate.Mining.DropAmount
knob WOW_RATE_HERB world Rate.Herbalism.DropAmount
knob WOW_CREATURE_HP world Rate.Creature.Normal.HP Rate.Creature.Elite.Elite.HP Rate.Creature.Elite.RARE.HP Rate.Creature.Elite.RAREELITE.HP Rate.Creature.Elite.WORLDBOSS.HP
knob WOW_CREATURE_DAMAGE world Rate.Creature.Normal.Damage Rate.Creature.Elite.Elite.Damage Rate.Creature.Elite.RARE.Damage Rate.Creature.Elite.RAREELITE.Damage Rate.Creature.Elite.WORLDBOSS.Damage
knob WOW_CREATURE_SPELLDMG world Rate.Creature.Normal.SpellDamage Rate.Creature.Elite.Elite.SpellDamage Rate.Creature.Elite.RARE.SpellDamage Rate.Creature.Elite.RAREELITE.SpellDamage Rate.Creature.Elite.WORLDBOSS.SpellDamage
knob WOW_CREATURE_AGGRO world Rate.Creature.Aggro
knob WOW_RESPAWN_CREATURE world Respawn.DynamicRateCreature
knob WOW_RESPAWN_OBJECT world Respawn.DynamicRateGameObject
knob WOW_CORPSE_DECAY world Corpse.Decay.NORMAL
knob WOW_CORPSE_DECAY_LOOTED world Rate.Corpse.Decay.Looted
knob WOW_INSTANCE_IGNORE_LEVEL world Instance.IgnoreLevel
knob WOW_INSTANCE_IGNORE_RAID world Instance.IgnoreRaid
knob WOW_INSTANCE_RESET_RATE world Rate.InstanceResetTime
knob WOW_DEATH_DURABILITY world DurabilityLoss.OnDeath
# Auction-house bot (mod-ah-bot-plus): on by default. Its character is created
# once by the first-start job below; its guid is remembered in /config so later
# starts already have it in the config. Needs the module's config file.
export WOW_AHBOT_GUID_FILE=/config/ahbot-guid
if [ -f etc/modules/mod_ahbot.conf ]; then
  ahb_bool() {  # VAR KEY [default 1]: 0/1 -> false/true
    local v="${!1:-${3:-1}}"
    case "$v" in 0) set_ah "$2" false ;; 1) set_ah "$2" true ;; *) echo "[allinone] ignoring $1='$v'" >&2 ;; esac
  }
  ahb_bool WOW_AHBOT_SELLER EnableSeller
  ahb_bool WOW_AHBOT_BUYER Buyer.Enabled
  ahb_bool WOW_AHBOT_BID_PLAYERS Buyer.BidAgainstPlayers 0
  WOW_AHBOT_MAX_ITEMS="${WOW_AHBOT_MAX_ITEMS:-3000}"
  knob WOW_AHBOT_MAX_ITEMS ahbot Alliance.MinItems Alliance.MaxItems Horde.MinItems Horde.MaxItems Neutral.MinItems Neutral.MaxItems
  knob WOW_AHBOT_ITEMS_PER_CYCLE ahbot ItemsPerCycle
  knob WOW_AHBOT_CYCLE_MINUTES ahbot MinutesBetweenSellCycle
  knob WOW_AHBOT_MAX_BUYOUT ahbot MaxBuyoutPriceInCopper
  knob WOW_AHBOT_BUY_CANDIDATES ahbot Buyer.BuyCandidatesPerBuyCycle
  knob WOW_AHBOT_BUY_PRICE ahbot Buyer.AcceptablePriceModifier
  knob WOW_AHBOT_PRICE_MULT ahbot PriceMultiplier.Category.Consumable PriceMultiplier.Category.Container PriceMultiplier.Category.Weapon PriceMultiplier.Category.Gem PriceMultiplier.Category.Armor PriceMultiplier.Category.Reagent PriceMultiplier.Category.Projectile PriceMultiplier.Category.TradeGood PriceMultiplier.Category.Generic PriceMultiplier.Category.Recipe PriceMultiplier.Category.Quiver PriceMultiplier.Category.Quest PriceMultiplier.Category.Key PriceMultiplier.Category.Misc PriceMultiplier.Category.Glyph
  if [ -s "$WOW_AHBOT_GUID_FILE" ] && is_num "$(cat "$WOW_AHBOT_GUID_FILE")"; then
    set_ah GUIDs "$(cat "$WOW_AHBOT_GUID_FILE")"
  fi
fi
knob WOW_MAP_THREADS world MapUpdate.Threads
knob WOW_WARDEN world Warden.Enabled
knob WOW_BOT_XP_RATE playerbots RandomBotXPRate
knob WOW_BOT_INVITE_PLAYER playerbots RandomBotInvitePlayer
knob WOW_BOT_GUILDS playerbots RandomBotGuildCount
knob WOW_BOT_AUTO_BG playerbots RandomBotAutoJoinBG
knob WOW_BOT_ACTIVE_ALONE playerbots BotActiveAlone

echo "================ wow-llm-ac-bot ================"
echo "Web dashboard : http://<host>:8789   user: admin   password: ${WOW_LLM_WEBUI_PASSWORD}"
echo "Game accounts : ${PLAYER_ACCOUNTS} (password: ${ACCOUNT_PASSWORD}); GM: ${GM_ACCOUNT} (password: ${GM_PASSWORD})"
echo "Random bots   : ${RANDOM_BOTS} (set WOW_RANDOM_BOTS to change)"
echo "Native bot chatter: ${NATIVE_CHAT} (WOW_NATIVE_CHAT=0 turns it off; llm-nochat strategy in this image: $(grep -q llm-nochat ./bin/worldserver 2>/dev/null && echo yes || echo no)); auto-trade on item mention: ${WOW_AUTO_TRADE:-1}"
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

mysql_q() {
  ./libs/ld-linux-x86-64.so.2 --library-path ./libs ./mysql/bin/mysql --no-defaults \
    --socket=/tmp/mysql_acore.sock -u root -N -B -e "$1" 2>/dev/null
}

# After every worldserver start, once MySQL answers, centre the random bots'
# levels on the real players (the gateway rewrites the brackets and sends
# "reload config"). Not periodic: the dashboard has a button for doing it again.
apply_levels() {
  [ "${WOW_BOT_LEVELS:-on}" = "off" ] && return 0
  (
    for _ in $(seq 1 600); do
      sleep 1
      [ -S /tmp/mysql_acore.sock ] && [ -n "$(mysql_q 'SELECT 1')" ] && break
    done
    ./gateway levels
  ) &
}

# Create the auction-house bot's account and character once, BEFORE
# worldserver starts (only while /config/ahbot-guid is not set yet).
# AzerothCore's characters.guid is not AUTO_INCREMENT: worldserver seeds its
# character-guid generator from max(characters.guid)+1 at startup, and normal
# character creation takes the next value from that generator. Inserting the
# Ahbot character while worldserver is stopped keeps it on the ordinary guid
# sequence; pinning a high guid (was 2000000) made every later new character
# start above it. The gateway subcommand creates the AHBOT account with AC's
# SRP6 verifier and the character with the normal next guid.
init_ahbot_if_needed() {
  [ -f etc/modules/mod_ahbot.conf ] || return 0
  [ "${WOW_AHBOT_SELLER:-1}" = 0 ] && [ "${WOW_AHBOT_BUYER:-1}" = 0 ] && return 0
  if [ -s "$WOW_AHBOT_GUID_FILE" ] && is_num "$(cat "$WOW_AHBOT_GUID_FILE" 2>/dev/null)"; then return 0; fi
  echo "[init] creating auction house bot account and character"
  ./start-server.sh mysqld_only &>/tmp/mysqld-ahbot-init.log &
  local pid=$! guid
  for _ in $(seq 1 120); do [ -S /tmp/mysql_acore.sock ] && break; sleep 1; done
  sleep 2
  guid=""
  for _ in $(seq 1 30); do
    guid="$(./gateway init-ahbot 2>>/tmp/mysqld-ahbot-init.log | tail -1)"
    case "$guid" in ''|*[!0-9]*|0) ;; *) break ;; esac
    sleep 1
  done
  if [ -n "$guid" ] && [ "$guid" != 0 ]; then
    echo "$guid" > "$WOW_AHBOT_GUID_FILE"
    set_ah GUIDs "$guid"
    echo "[init] auction house bot character $guid created"
  else
    echo "[init] WARNING: auction house bot init failed (see /tmp/mysqld-ahbot-init.log)" >&2
  fi
  kill "$(pgrep -f 'mysql/bin/mysqld' | head -1)" 2>/dev/null
  wait "$pid" 2>/dev/null
  for _ in $(seq 1 60); do
    [ -S /tmp/mysql_acore.sock ] || pgrep -f mysql/bin/mysqld >/dev/null || break
    sleep 1
  done
}
init_ahbot_if_needed

start_ac() { ./docker-entrypoint.sh < "$CONSOLE" & ac=$!; apply_levels; }
start_ac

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

# The auction-house bot needs its own account and one character that is NOT a
# playerbots bot (a bot character crashes the module). init_ahbot_if_needed
# above normally creates both before worldserver starts; this background job
# is the fallback for databases upgraded from older images (account/character
# already there) and just keeps /config/ahbot-guid + the module config in sync
# with the guid actually stored in the database.
ensure_ahbot() {
  [ -f etc/modules/mod_ahbot.conf ] || return 0
  [ "${WOW_AHBOT_SELLER:-1}" = 0 ] && [ "${WOW_AHBOT_BUYER:-1}" = 0 ] && return 0
  local pass acc guid
  pass="$(head -c 64 /dev/urandom | tr -dc 'A-Za-z0-9' | head -c 16)"
  [ "${#pass}" -ge 8 ] || pass="Ahb0tPass2026x"
  ensure_account ahbot "$pass"
  for _ in $(seq 1 60); do
    acc="$(mysql_q "SELECT id FROM acore_auth.account WHERE username='AHBOT'")"
    [ -n "$acc" ] && break
    sleep 2
  done
  [ -n "$acc" ] || { echo "[init] ahbot account missing, auction house bot not set up" >&2; return 0; }
  for _ in $(seq 1 30); do
    guid="$(mysql_q "SELECT guid FROM acore_characters.characters WHERE account=$acc AND guid > 0 ORDER BY guid LIMIT 1")"
    [ -n "$guid" ] && break
    sleep 2
  done
  [ -n "$guid" ] || { echo "[init] auction house bot character missing (pre-start init failed?)" >&2; return 0; }
  if [ "$(cat "$WOW_AHBOT_GUID_FILE" 2>/dev/null)" != "$guid" ]; then
    echo "$guid" > "$WOW_AHBOT_GUID_FILE"
    set_ah GUIDs "$guid"
    echo "ahbot reload" >&3
    echo "[init] auction house bot character $guid ready"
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
  ensure_ahbot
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
stopping=""
trap 'stopping=1; stop' TERM INT

wait_ac() {
  while kill -0 "$ac" 2>/dev/null; do wait "$ac"; done
}
# start-server.sh refuses to start while the previous mysqld still holds its socket.
wait_mysql_gone() {
  for _ in $(seq 1 120); do
    [ -S /tmp/mysql_acore.sock ] || pgrep -f mysql/bin/mysqld >/dev/null || return 0
    sleep 1
  done
}
while true; do
  wait_ac
  # Rename file present and nobody asked the container to stop: apply it while
  # only MySQL is running (worldserver caches character names at startup), then
  # start everything again.
  if [ -z "$stopping" ] && { [ -s "$WOW_RENAME_SQL" ] || [ -f "$WOW_RESTART_MARKER" ]; }; then
    rm -f "$WOW_RESTART_MARKER"
    wait_mysql_gone
    if [ -s "$WOW_RENAME_SQL" ]; then
    echo "[allinone] applying bot renames from $WOW_RENAME_SQL"
    ./start-server.sh mysqld_only &>/tmp/mysqld-rename.log &
    mysqld_pid=$!
    for _ in $(seq 1 120); do [ -S /tmp/mysql_acore.sock ] && break; sleep 1; done
    sleep 2
    if ./libs/ld-linux-x86-64.so.2 --library-path ./libs ./mysql/bin/mysql --no-defaults \
         --socket=/tmp/mysql_acore.sock -u root --default-character-set=utf8mb4 < "$WOW_RENAME_SQL"; then
      echo "[allinone] bot renames applied"
    else
      echo "[allinone] WARNING: applying bot renames failed (see output above)" >&2
    fi
    mv -f "$WOW_RENAME_SQL" "$WOW_RENAME_SQL.done"
    kill "$(pgrep -f 'mysql/bin/mysqld' | head -1)" 2>/dev/null
    wait "$mysqld_pid" 2>/dev/null
    wait_mysql_gone
    fi
    [ -z "$stopping" ] || break
    start_ac
    continue
  fi
  break
done
kill "$supervisor" 2>/dev/null
exit 0
