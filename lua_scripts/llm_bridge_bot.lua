--[[
    Production Lua script for the Wow_LLM_AC_BOT closed loop (stages 3-5).

    Unlike mod-llm-bridge's own lua_scripts/llm_bridge_echo_test.lua (which
    only exists to exercise the wire format with canned replies in CI),
    THIS file defines the actual protocol used by this repo's gateway
    (cmd/gateway, internal/agent, internal/mcpserver) and calls real
    mod-playerbots Lua APIs.

    Protocol (must match internal/agent/agent.go and internal/mcpserver/tools.go):
      AC -> gateway  RpcEmit("bot.event.chat", {botGuid, from, text})
                     -- a player whispered an LLM-enabled bot (always evaluated)
      AC -> gateway  RpcEmit("bot.event.ambient", {botGuid, kind, detail})
                     -- kill/loot/zone-change (stage 4); gateway probability-gates
                     -- these BEFORE calling the LLM, see internal/agent
      AC -> gateway  RpcEmit("bot.event.trade_decision", {botGuid, otherName, allowed})
                     -- observability only (stage 5) -- the actual allow/deny
                     -- decision is made synchronously in Lua, see "Trade" section
      AC -> gateway  RpcEmit("bot.event.party", {botGuid, from, text, addressed, groupId})
                     -- a human spoke in party chat; one event per LLM-enabled bot in
                     -- that group. `addressed` = message mentions the bot's name.
                     -- The gateway forwards every line to the model; the prompt decides.
      AC -> gateway  RpcEmit("bot.say_result", {botGuid, channel, ok, detail})
                     -- outcome of every bot.say delivery attempt, shown on the dashboard
      AC -> gateway  RpcEmit("bot.event.session_reset", {botGuid})
                     -- bot joined/left a group: gateway drops its party-chat transcript
      gateway -> AC  RpcRegisterNotification("bot.say", {botGuid, text, channel})
                     -- the agent decided to reply; channel is "whisper" (default,
                     -- back to the last whisperer), "party", or "say" (ambient)
      gateway -> AC  RpcRegisterHandler("bot.query.profile", {botGuid})
                     -- returns {class, race, name, isTank, isHealer, isDps}
      gateway -> AC  RpcRegisterHandler("bot.query.state", {botGuid})
                     -- returns {level, health, maxHealth, gold, zoneId, equipped[], bags[], members[]}
      gateway -> AC  RpcRegisterHandler("bot.list_active", {})
                     -- returns [{botGuid, name, class, race}, ...]

    IMPORTANT -- needs on-server verification before relying on it:
    the exact mod-ale Lua API calls below (GetPlayerbotsMgr, GetPlayerbotAI,
    PlayerbotAI:Whisper, Player:IsTank/IsHealer/IsDps/GetClass/GetRace,
    RegisterGroupEvent/RegisterPlayerEvent hook signatures and event numbers)
    were confirmed against mod-ale's actual C++ source
    (src/LuaEngine/Hooks.h, src/LuaEngine/methods/Playerbots/*.h,
    src/LuaEngine/LuaFunctions.cpp) but have NOT been exercised against a
    live, running worldserver with real players and real playerbots (no WoW
    client is available in this project's CI -- see docs/repos.md "CI 职责
    划分"). The ambient-event parameter shapes (killed creature / looted
    item objects) are read defensively (pcall) for exactly this reason: if
    the live server's objects don't expose the method we guessed, we drop
    that one detail field instead of erroring the whole hook out. Treat
    first real deployment as the actual acceptance test for this file.
]]

-- botGuid (GUID low part, via Player:GetGUIDLow()) -> true, for bots a
-- player has opted into LLM interaction with (docs/design.md section 6.2
-- gap 1). Populated automatically via group membership (see "Auto
-- enable/disable" below); "!llm on/off" whispers remain as a manual
-- override/fallback.
local llmEnabledBots = {}

-- botGuid(low) -> the bot's full ObjectGuid. We must NOT cache Player objects:
-- mod-ale invalidates them when the hook callback that produced them returns,
-- and handlers run later (after a gateway round trip) -> "IsInWorld on bad
-- self". Re-resolve with resolveBot() inside every handler instead.
local botGuids = {}

-- botGuid -> name of the player who should receive the bot's reply
-- (PlayerbotAI:Whisper takes a receiver *name*, not a Player object).
local lastWhisperFrom = {}

-- botGuid -> os.time() of the last ambient event actually forwarded, used
-- only to avoid flooding RpcEmit itself when a bot is, e.g., looting
-- rapidly; the real "should the bot actually reply" rate limiting is the
-- gateway's job (internal/agent, per-bot cooldown) -- this is a much
-- cheaper, coarser pre-filter purely to reduce wire chatter.
local lastAmbientEmit = {}
local AMBIENT_EMIT_MIN_INTERVAL_SECONDS = 2

-- Every read is pcall-guarded: a missing method must drop one field, not
-- fail the whole reply.
local function safe(fn, default)
    local ok, v = pcall(fn)
    if ok and v ~= nil then
        return v
    end
    return default
end

local function itemInfo(item)
    return {
        name = safe(function() return item:GetName() end, "?"),
        count = safe(function() return item:GetCount() end, 1),
        quality = safe(function() return item:GetQuality() end, 1),
        itemLevel = safe(function() return item:GetItemLevel() end, 0),
    }
end

-- Look the bot up by GUID right now; nil if offline / not in world.
local function resolveBot(botGuid)
    local guid = botGuids[botGuid]
    if guid == nil then
        return nil
    end
    local ok, bot = pcall(GetPlayerByGUID, guid)
    if not ok or bot == nil then
        return nil
    end
    local okIn, inWorld = pcall(function() return bot:IsInWorld() end)
    if not okIn or not inWorld then
        return nil
    end
    return bot
end

local function isPlayerbot(player)
    if not player then
        return false
    end
    local ok, botAI = pcall(function() return GetPlayerbotsMgr():GetPlayerbotAI(player) end)
    return ok and botAI ~= nil
end

local function botProfile(bot)
    return {
        name = safe(function() return bot:GetName() end, "?"),
        class = safe(function() return bot:GetClass() end, 0),
        race = safe(function() return bot:GetRace() end, 0),
        gender = safe(function() return bot:GetGender() end, 0),
        level = safe(function() return bot:GetLevel() end, 0),
        isTank = safe(function() return bot:IsTank() end, false),
        isHealer = safe(function() return bot:IsHealer() end, false),
        isDps = safe(function() return bot:IsDps() end, false),
    }
end

-- Marker strategy "llm-nochat" (added to playerbots by a patch in the base image,
-- see docs/capabilities.md): while a bot has it, playerbots does not give its own
-- preset chat replies, because the LLM answers instead. Commands are unaffected.
-- ResetStrategies (login, group changes, battlegrounds) wipes strategies, so this
-- is re-asserted from the chat hooks below: native replies are only ever a
-- reaction to a chat line, and our hook for that line runs BEFORE the bot
-- handles it, so there is no polling timer. On an image without the patch the
-- strategy does not exist and every call is a harmless no-op.
local NOCHAT_STRATEGY = "llm-nochat"
local STATE_NON_COMBAT = 1

local function setNativeChat(bot, muted)
    pcall(function()
        local ai = GetPlayerbotsMgr():GetPlayerbotAI(bot)
        if ai == nil then
            return
        end
        local has = ai:HasStrategy(NOCHAT_STRATEGY, STATE_NON_COMBAT)
        if muted and not has then
            ai:ChangeStrategy("+" .. NOCHAT_STRATEGY, STATE_NON_COMBAT)
        elseif not muted and has then
            ai:ChangeStrategy("-" .. NOCHAT_STRATEGY, STATE_NON_COMBAT)
        end
    end)
end

local function enableBot(bot)
    local botGuid = bot:GetGUIDLow()
    -- A (re)joining bot starts with a clean party-chat transcript.
    RpcEmit("bot.event.session_reset", { botGuid = botGuid })
    llmEnabledBots[botGuid] = true
    botGuids[botGuid] = bot:GetGUID()
    setNativeChat(bot, true)
end

local function disableBot(botGuid)
    local bot = resolveBot(botGuid)
    if bot then
        setNativeChat(bot, false)
    end
    llmEnabledBots[botGuid] = nil
    RpcEmit("bot.event.session_reset", { botGuid = botGuid })
end

--------------------------------------------------------------------------
-- Direct chat (stage 3): always evaluated by the agent, no probability
-- gating -- a player speaking directly to the bot always deserves a
-- (possibly silent) decision, per docs/design.md section 8.2.1.
--------------------------------------------------------------------------

-- Forward a human's whisper to an LLM-enabled bot (hook 19 and the
-- player.say RPC share this, so typing and voice behave identically).
-- Returns true when the line was forwarded.
local function dispatchWhisper(player, receiver, msg)
    local botGuid = receiver:GetGUIDLow()
    if not llmEnabledBots[botGuid] then
        return false
    end

    botGuids[botGuid] = receiver:GetGUID()
    lastWhisperFrom[botGuid] = player:GetName()
    setNativeChat(receiver, true)

    print(string.format("[LlmBridgeBot] whisper from %s to LLM bot %s -> gateway", player:GetName(), receiver:GetName()))
    RpcEmit("bot.event.chat", { botGuid = botGuid, from = player:GetName(), text = msg })
    return true
end

-- PLAYER_EVENT_ON_WHISPER = 19, signature:
-- (event, player, msg, Type, lang, receiver)
-- `player` is the human who whispered; `receiver` is the target Player
-- object -- which, for a playerbot, is itself a real Player object (bots
-- are Player instances in this architecture, not Creatures), so we never
-- need a separate "is this a bot" GUID lookup here.
RegisterPlayerEvent(19, function(event, player, msg, Type, lang, receiver)
    if not receiver or not player then
        return
    end

    -- Playerbots (and our own bot.say) whisper through Player::Whisper, which
    -- also fires this hook with the BOT as sender. Only real players'
    -- whispers are conversation; bot-originated whispers (status reports,
    -- replies, bot<->bot chatter) must never reach the LLM. (ALE already drops
    -- addon-channel traffic before this hook.)
    if isPlayerbot(player) then
        return
    end

    local botGuid = receiver:GetGUIDLow()

    -- Manual enable/disable: kept as a fallback for solo testing even
    -- though stage 4 makes group membership the normal trigger.
    local lowerMsg = string.lower(msg)
    if lowerMsg == "!llm on" then
        enableBot(receiver)
        receiver:SendBroadcastMessage("[LLM] enabled for this bot.")
        return
    elseif lowerMsg == "!llm off" then
        disableBot(botGuid)
        return
    end

    dispatchWhisper(player, receiver, msg)
end)

-- PLAYER_EVENT_ON_CHAT = 18 (say / yell), signature: (event, player, msg, Type, lang).
-- The gateway does not need these lines, but playerbots would answer a player's
-- /say with a preset line from the player's own bots (those in the player's group),
-- so mute the LLM bots in that group first. Never blocks the message.
RegisterPlayerEvent(18, function(event, player, msg, Type, lang)
    if not player or isPlayerbot(player) then
        return
    end
    local group = player:GetGroup()
    if not group then
        return
    end
    for _, member in ipairs(group:GetMembers()) do
        if llmEnabledBots[member:GetGUIDLow()] then
            setNativeChat(member, true)
        end
    end
end)

-- Every delivery attempt is both printed to the worldserver log AND reported
-- back to the gateway ("bot.say_result"), which shows it on the dashboard.
-- Without this, a reply that the gateway produced but the game silently failed
-- to show is impossible to tell apart from "the LLM said nothing".
local function reportDelivery(botGuid, channel, ok, detail)
    print(string.format("[LlmBridgeBot] bot.say guid=%s channel=%s -> %s: %s",
        tostring(botGuid), tostring(channel), ok and "OK" or "FAILED", tostring(detail)))
    RpcEmit("bot.say_result", { botGuid = botGuid, channel = channel, ok = ok, detail = detail })
end

local function deliverSay(botGuid, channel, text)
    if botGuids[botGuid] == nil then
        return false, "bot guid " .. tostring(botGuid) .. " is not in the script's cache (the bot was never enabled/seen by this script)"
    end
    local bot = resolveBot(botGuid)
    if not bot then
        return false, "bot is not online / not in world (logged out or being removed)"
    end
    local okAI, botAI = pcall(function() return GetPlayerbotsMgr():GetPlayerbotAI(bot) end)
    if not okAI or not botAI then
        return false, "GetPlayerbotAI returned nil: this player is not a playerbot"
    end

    if channel == "party" then
        if botAI:SayToParty(text) then
            return true, "SayToParty ok (as " .. bot:GetName() .. ")"
        end
        return false, "SayToParty returned false: bot " .. bot:GetName() .. " is not in a group"
    end

    if channel == "say" then
        -- Ordinary /say: used for ambient remarks (kill/loot/zone), never a whisper.
        if botAI:Say(text) then
            return true, "Say ok (as " .. bot:GetName() .. ")"
        end
        return false, "Say returned false (bot " .. bot:GetName() .. " could not speak)"
    end

    local receiverName = lastWhisperFrom[botGuid]
    if not receiverName then
        return false, "no known whisper target for this bot (nobody whispered it since the script loaded)"
    end
    if botAI:Whisper(text, receiverName) then
        return true, "Whisper ok (" .. bot:GetName() .. " -> " .. receiverName .. ")"
    end
    return false, "Whisper returned false: player '" .. receiverName .. "' not found online"
end

RpcRegisterNotification("bot.say", function(args)
    local botGuid = args.botGuid
    local channel = args.channel or "whisper"
    print(string.format("[LlmBridgeBot] bot.say received: guid=%s channel=%s text=%q",
        tostring(botGuid), tostring(channel), tostring(args.text)))

    local okCall, ok, detail = pcall(deliverSay, botGuid, channel, args.text)
    if not okCall then
        -- A Lua/API error (e.g. a method that does not exist on this build).
        reportDelivery(botGuid, channel, false, "Lua error: " .. tostring(ok))
        return
    end
    reportDelivery(botGuid, channel, ok, detail)
end)

RpcRegisterHandler("bot.query.profile", function(args)
    local bot = resolveBot(args.botGuid)
    if not bot then
        error("bot " .. tostring(args.botGuid) .. " not available")
    end
    return botProfile(bot)
end)

-- bot.query.state: the bot's own review of its condition, gear, bags and
-- party, fetched by the gateway at the start of a session so the model speaks
-- from facts instead of inventing inventory.
RpcRegisterHandler("bot.query.state", function(args)
    local bot = resolveBot(args.botGuid)
    if not bot then
        error("bot " .. tostring(args.botGuid) .. " not available")
    end

    local state = {
        level = safe(function() return bot:GetLevel() end, 0),
        health = safe(function() return bot:GetHealth() end, 0),
        maxHealth = safe(function() return bot:GetMaxHealth() end, 0),
        gold = math.floor(safe(function() return bot:GetCoinage() end, 0) / 10000),
        zoneId = safe(function() return bot:GetZoneId() end, 0),
        equipped = {},
        bags = {},
        members = {},
    }

    -- Equipment slots 0..18 (head .. ranged/relic).
    for slot = 0, 18 do
        local item = safe(function() return bot:GetEquippedItemBySlot(slot) end, nil)
        if item then
            table.insert(state.equipped, itemInfo(item))
        end
    end

    -- Backpack: bag 255, slots 23..38. Capped so the prompt stays small.
    for slot = 23, 38 do
        if #state.bags >= 24 then break end
        local item = safe(function() return bot:GetItemByPos(255, slot) end, nil)
        if item then
            table.insert(state.bags, itemInfo(item))
        end
    end

    local group = safe(function() return bot:GetGroup() end, nil)
    if group then
        for _, member in ipairs(safe(function() return group:GetMembers() end, {})) do
            if member ~= bot and #state.members < 40 then
                local role = ""
                if safe(function() return member:IsTank() end, false) then
                    role = "tank"
                elseif safe(function() return member:IsHealer() end, false) then
                    role = "healer"
                elseif safe(function() return member:IsDps() end, false) then
                    role = "dps"
                end
                table.insert(state.members, {
                    name = safe(function() return member:GetName() end, "?"),
                    class = safe(function() return member:GetClass() end, 0),
                    race = safe(function() return member:GetRace() end, 0),
                    level = safe(function() return member:GetLevel() end, 0),
                    role = role,
                })
            end
        end
    end

    return state
end)

RpcRegisterHandler("bot.list_active", function(args)
    local result = {}
    for botGuid, enabled in pairs(llmEnabledBots) do
        if enabled then
            local bot = resolveBot(botGuid)
            if bot then
                local profile = botProfile(bot)
                profile.botGuid = botGuid
                table.insert(result, profile)
            end
        end
    end
    return result
end)

--------------------------------------------------------------------------
-- Party chat: a human speaks in the group; every LLM-enabled bot in that
-- group gets an event with `addressed` (name mentioned). No filtering here
-- or in the gateway: the model sees every line and the system prompt's
-- recommended behavior decides whether it answers (silence is allowed).
--------------------------------------------------------------------------

-- Forward a party line to every LLM-enabled bot in the speaker's group.
-- Shared by hook 20 (a human typed it) and the player.say RPC (a human
-- spoke it through the voice client). Returns the number of bots notified.
local function dispatchPartyChat(player, msg, group)
    -- A playerbot's party line is forwarded as HISTORY ONLY (fromBot=true):
    -- the gateway records it in the LLM bots' transcripts but never asks the
    -- model to answer it, so there is no bot<->bot reply loop. Our own LLM
    -- bots' lines are skipped: the gateway already records what it sent.
    local fromBot = isPlayerbot(player)
    if fromBot and llmEnabledBots[player:GetGUIDLow()] then
        return 0
    end

    local lowerMsg = string.lower(msg)
    local groupId = group:GetLeaderGUID() and tostring(group:GetLeaderGUID()) or "0"

    local notified = 0
    for _, member in ipairs(group:GetMembers()) do
        local botGuid = member:GetGUIDLow()
        if llmEnabledBots[botGuid] and member ~= player then
            botGuids[botGuid] = member:GetGUID()
            setNativeChat(member, true)
            local name = string.lower(member:GetName())
            local addressed = string.find(lowerMsg, name, 1, true) ~= nil
            RpcEmit("bot.event.party", {
                botGuid = botGuid,
                from = player:GetName(),
                text = msg,
                addressed = (not fromBot) and addressed,
                fromBot = fromBot,
                groupId = groupId,
            })
            notified = notified + 1
        end
    end
    print(string.format("[LlmBridgeBot] party chat from %s: forwarded to the gateway for %d LLM-enabled bot(s)%s",
        player:GetName(), notified,
        notified == 0 and " (none: no bot in this group is LLM-enabled -- a bot is enabled when it JOINS a group after this script loaded, or via whisper '!llm on')" or ""))
    return notified
end

-- PLAYER_EVENT_ON_GROUP_CHAT = 20, signature:
-- (event, player, msg, Type, lang, group)
RegisterPlayerEvent(20, function(event, player, msg, Type, lang, group)
    if not group or not player then
        return
    end
    dispatchPartyChat(player, msg, group)
end)

--------------------------------------------------------------------------
-- Auto enable/disable via group membership (stage 4, docs/design.md
-- section 10 stage 4 bullet 1, replacing the stage-3 manual-only toggle).
--------------------------------------------------------------------------

-- GROUP_EVENT_ON_MEMBER_ADD = 1, signature: (event, group, guid)
RegisterGroupEvent(1, function(event, group, guid)
    local player = GetPlayerByGUID(guid)
    if not isPlayerbot(player) then
        return
    end
    enableBot(player)
    print("[LlmBridgeBot] bot " .. player:GetName() .. " auto-enabled (joined group)")
end)

-- GROUP_EVENT_ON_MEMBER_REMOVE = 3, signature:
-- (event, group, guid, method, kicker, reason)
RegisterGroupEvent(3, function(event, group, guid, method, kicker, reason)
    local player = GetPlayerByGUID(guid)
    if not player then
        return
    end
    if not llmEnabledBots[player:GetGUIDLow()] then
        return
    end
    disableBot(player:GetGUIDLow())
    print("[LlmBridgeBot] bot " .. player:GetName() .. " auto-disabled (left group)")
end)

--------------------------------------------------------------------------
-- Ambient events (stage 4, docs/design.md section 10 stage 4 bullet 2):
-- kill / loot / zone change. Unlike direct chat, these are NOT always
-- worth a model call -- the gateway applies probability gating on
-- "bot.event.ambient" before ever invoking the LLM (internal/agent), so
-- Lua's only job here is "capture the event cheaply and forward it",
-- exactly the "C++/Lua only fixes mechanism, gateway owns judgement"
-- principle from docs/design.md section 5.5, just one layer up the stack.
--------------------------------------------------------------------------

local function emitAmbient(bot, kind, detail)
    if not llmEnabledBots[bot:GetGUIDLow()] then
        return
    end
    local botGuid = bot:GetGUIDLow()
    local now = os.time()
    if lastAmbientEmit[botGuid] and (now - lastAmbientEmit[botGuid]) < AMBIENT_EMIT_MIN_INTERVAL_SECONDS then
        return
    end
    lastAmbientEmit[botGuid] = now
    botGuids[botGuid] = bot:GetGUID()
    setNativeChat(bot, true)
    RpcEmit("bot.event.ambient", { botGuid = botGuid, kind = kind, detail = detail or "" })
end

-- PLAYER_EVENT_ON_KILL_CREATURE = 7, signature: (event, killer, killed)
RegisterPlayerEvent(7, function(event, killer, killed)
    if not killer then
        return
    end
    local ok, name = pcall(function() return killed:GetName() end)
    emitAmbient(killer, "kill", ok and name or "")
end)

-- PLAYER_EVENT_ON_LOOT_ITEM = 32, signature: (event, player, item, count)
RegisterPlayerEvent(32, function(event, player, item, count)
    if not player then
        return
    end
    local ok, entry = pcall(function() return item:GetEntry() end)
    emitAmbient(player, "loot", ok and tostring(entry) or "")
end)

-- PLAYER_EVENT_ON_UPDATE_ZONE = 27, signature: (event, player, newZone, newArea)
RegisterPlayerEvent(27, function(event, player, newZone, newArea)
    if not player then
        return
    end
    emitAmbient(player, "zone_change", tostring(newZone))
end)

--------------------------------------------------------------------------
-- Trade (stage 5, docs/design.md section 6.2 gap 4 / section 10 stage 5
-- bullet 3): PLAYER_EVENT_ON_CAN_INIT_TRADE is a SYNCHRONOUS hook -- it
-- must return a boolean in the same tick, which rules out an LLM round
-- trip through the gateway (that would block the world thread for however
-- long the HTTP call to the LLM provider takes, violating the core
-- constraint from docs/design.md section 1). This is the deliberate
-- resolution of that gap: decide with a cheap local rule, and only use
-- RpcEmit (fire-and-forget, not awaited) to tell the gateway what happened
-- for observability/logging -- never to ask it what to do.
--------------------------------------------------------------------------

-- PLAYER_EVENT_ON_CAN_INIT_TRADE = 48, signature: (event, player, target)
-- "player" is initiating a trade with "target". Simple rule: only allow
-- if the bot and the initiator are in the same group -- strangers are
-- refused outright. Tune this rule in Lua as needed; it intentionally
-- never touches the network.
RegisterPlayerEvent(48, function(event, player, target)
    if not isPlayerbot(target) then
        -- Not a trade targeting one of our bots; don't interfere.
        return
    end

    local allowed = player:GetGroup() ~= nil and target:GetGroup() ~= nil
        and player:GetGroup() == target:GetGroup()

    RpcEmit("bot.event.trade_decision", {
        botGuid = target:GetGUIDLow(),
        otherName = player:GetName(),
        allowed = allowed,
    })

    if not allowed then
        return false
    end
end)

--------------------------------------------------------------------------
-- Voice / external chat client (docs/voice-design.md section 4 and 12.3).
--
-- player.say: a HUMAN said something outside the game client (voice
--   recognition, a companion app). It must behave exactly like the human
--   typing it, so two things happen, in this order:
--   1. ECHO: the line is shown in the game's own chat frame as a real chat
--      message (party: CHAT_MSG_PARTY to every human group member incl. the
--      speaker; whisper: CHAT_MSG_WHISPER_INFORM to the speaker), via
--      Unit:SendChatMessageToPlayer. Chat addons (WIM, Prat, ElvUI) therefore
--      treat it like typed text. If the echo fails, NOTHING is dispatched
--      ("visible in game" and "heard by the bots" never diverge).
--   2. DISPATCH: the same shared functions the chat hooks use.
--   These synthetic packets do not re-fire the chat hooks, so no duplicates.
--
-- player.party: the human's current group members, so a client can offer
--   "whisper this bot" targets (bot.list_active is server-wide, not per group).
--
-- Needs on-server verification: message type numbers (AzerothCore ChatMsg:
-- PARTY=2, WHISPER_INFORM=9) and sender/receiver argument order.
--------------------------------------------------------------------------

local CHAT_MSG_PARTY = 2
local CHAT_MSG_WHISPER_INFORM = 9
local LANG_UNIVERSAL = 0

-- Look a human up by name; error() (-> JSON-RPC error) when absent / a bot.
local function resolveHuman(name)
    if type(name) ~= "string" or name == "" then
        error("player name is required")
    end
    local ok, player = pcall(GetPlayerByName, name)
    if not ok or player == nil then
        error("player '" .. name .. "' is not online")
    end
    if isPlayerbot(player) then
        error("'" .. name .. "' is a bot, not a human player")
    end
    return player
end

RpcRegisterHandler("player.say", function(args)
    local text = args.text
    if type(text) ~= "string" or text == "" then
        error("text is required")
    end
    local channel = args.channel or "party"
    local player = resolveHuman(args.player)

    if channel == "party" then
        local group = player:GetGroup()
        if not group then
            error("player '" .. player:GetName() .. "' is not in a group (join a party or whisper a bot)")
        end
        local echoed, lastErr = 0, nil
        for _, member in ipairs(group:GetMembers()) do
            if not isPlayerbot(member) then
                local ok, err = pcall(function()
                    player:SendChatMessageToPlayer(CHAT_MSG_PARTY, LANG_UNIVERSAL, text, member)
                end)
                if ok then
                    echoed = echoed + 1
                else
                    lastErr = err
                end
            end
        end
        if echoed == 0 then
            error("echo to the game chat failed, nothing dispatched: " .. tostring(lastErr))
        end
        local notified = dispatchPartyChat(player, text, group)
        return { ok = true, channel = "party", echoed = echoed, notified = notified }
    end

    if channel == "whisper" then
        local botName = args.bot
        if type(botName) ~= "string" or botName == "" then
            error("bot name is required for channel=whisper")
        end
        local okB, bot = pcall(GetPlayerByName, botName)
        if not okB or bot == nil or not isPlayerbot(bot) then
            error("bot '" .. botName .. "' is not online")
        end
        if not llmEnabledBots[bot:GetGUIDLow()] then
            error("bot '" .. botName .. "' is not LLM-enabled (it has to be in a group)")
        end
        -- Same shape as the core's Player::Whisper: the INFORM packet's sender
        -- is the whisper TARGET, so the client shows "To [bot]: text".
        local ok, err = pcall(function()
            bot:SendChatMessageToPlayer(CHAT_MSG_WHISPER_INFORM, LANG_UNIVERSAL, text, player)
        end)
        if not ok then
            error("echo to the game chat failed, nothing dispatched: " .. tostring(err))
        end
        dispatchWhisper(player, bot, text)
        return { ok = true, channel = "whisper", echoed = 1, notified = 1 }
    end

    error("channel must be 'party' or 'whisper'")
end)

RpcRegisterHandler("player.party", function(args)
    local player = resolveHuman(args.player)
    local group = player:GetGroup()
    local members = {}
    if group then
        for _, member in ipairs(group:GetMembers()) do
            local profile = botProfile(member)
            local guid = member:GetGUIDLow()
            profile.guid = guid
            profile.isBot = isPlayerbot(member)
            profile.isSelf = (member == player)
            profile.llmEnabled = llmEnabledBots[guid] == true
            if profile.isBot then
                profile.botGuid = guid
            end
            members[#members + 1] = profile
        end
    end
    return { player = player:GetName(), inGroup = group ~= nil, members = members }
end)
