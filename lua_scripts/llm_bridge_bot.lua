--[[
    Production Lua script for the Wow_LLM_AC_BOT stage-3 closed loop.

    Unlike mod-llm-bridge's own lua_scripts/llm_bridge_echo_test.lua (which
    only exists to exercise the wire format with canned replies in CI),
    THIS file defines the actual protocol used by this repo's gateway
    (cmd/gateway, internal/agent) and calls real mod-playerbots Lua APIs.

    Protocol (must match internal/agent/agent.go and internal/mcpserver/tools.go):
      AC -> gateway  RpcEmit("bot.event.chat", {botGuid, from, text})
                     -- a player whispered an LLM-enabled bot
      gateway -> AC  RpcRegisterNotification("bot.say", {botGuid, text})
                     -- the agent decided to reply; whisper it back
      gateway -> AC  RpcRegisterHandler("bot.query.profile", {botGuid})
                     -- returns {class, race, name, isTank, isHealer, isDps}
      gateway -> AC  RpcRegisterHandler("bot.list_active", {})
                     -- returns [{botGuid, name, class, race}, ...]

    Scope (docs/design.md section 10, stage 3): manual enable/disable via a
    "!llm on" / "!llm off" whisper to the bot, single shared persona
    (no per-bot prompt customization yet -- that's stage 4), only reacts to
    direct whispers (no ambient events yet -- also stage 4).

    IMPORTANT -- needs on-server verification before relying on it:
    the exact mod-ale Lua API calls below (GetPlayerbotsMgr, GetPlayerbotAI,
    PlayerbotAI:Whisper, Player:IsTank/IsHealer/IsDps/GetClass/GetRace) were
    confirmed against mod-ale's C++ source
    (src/LuaEngine/methods/Playerbots/*.h, src/LuaEngine/LuaFunctions.cpp)
    but have NOT been exercised against a live, running worldserver with a
    real player and a real playerbot (no WoW client is available in this
    project's CI -- see docs/repos.md "CI 职责划分"). Treat first real
    deployment as the actual acceptance test for this file, and watch
    Server.log / worldserver_stdout.log closely the first time a real
    player whispers a bot with this script loaded.
]]

-- botGuid (GUID low part, via Player:GetGUIDLow()) -> true, for bots a
-- player has opted into LLM interaction with. This table is the entirety
-- of the "LLM enabled registry" from docs/design.md section 6.2 gap 1 for
-- stage 3 (manual toggle only; stage 4 adds automatic group-based
-- enable/disable).
local llmEnabledBots = {}

-- botGuid -> cached Player object for the bot, refreshed on every whisper
-- so bot.say/bot.query.profile handlers (which run slightly later, after
-- a round trip to the gateway) don't need to reconstruct an ObjectGuid
-- from scratch. Always re-validate with isBotStillValid() before use --
-- mirrors mod-ale's own LuaPlayerBotAI::GetBotOrNull safety check.
local botPlayerByGuid = {}

-- botGuid -> name of the player who should receive the bot's reply
-- (PlayerbotAI:Whisper takes a receiver *name*, not a Player object).
local lastWhisperFrom = {}

local function isBotStillValid(bot)
    return bot ~= nil and bot:IsInWorld() and not bot:IsDuringRemoveFromWorld()
end

local function botProfile(bot)
    return {
        name = bot:GetName(),
        class = bot:GetClass(),
        race = bot:GetRace(),
        isTank = bot:IsTank(),
        isHealer = bot:IsHealer(),
        isDps = bot:IsDps(),
    }
end

-- PLAYER_EVENT_ON_WHISPER = 19, signature:
-- (event, player, msg, Type, lang, receiver)
-- `player` is the human who whispered; `receiver` is the target Player
-- object -- which, for a playerbot, is itself a real Player object (bots
-- are Player instances in this architecture, not Creatures), so we never
-- need a separate "is this a bot" GUID lookup here.
RegisterPlayerEvent(19, function(event, player, msg, Type, lang, receiver)
    if not receiver then
        return
    end

    local botGuid = receiver:GetGUIDLow()

    -- Manual enable/disable, stage 3 scope. Stage 4 replaces this with
    -- automatic group-join/leave detection (docs/design.md section 10).
    local lowerMsg = string.lower(msg)
    if lowerMsg == "!llm on" then
        llmEnabledBots[botGuid] = true
        botPlayerByGuid[botGuid] = receiver
        receiver:SendBroadcastMessage("[LLM] enabled for this bot.")
        return
    elseif lowerMsg == "!llm off" then
        llmEnabledBots[botGuid] = nil
        return
    end

    if not llmEnabledBots[botGuid] then
        return
    end

    botPlayerByGuid[botGuid] = receiver
    lastWhisperFrom[botGuid] = player:GetName()

    RpcEmit("bot.event.chat", { botGuid = botGuid, from = player:GetName(), text = msg })
end)

RpcRegisterNotification("bot.say", function(args)
    local botGuid = args.botGuid
    local bot = botPlayerByGuid[botGuid]
    if not isBotStillValid(bot) then
        print("[LlmBridgeBot] bot.say for guid=" .. tostring(botGuid) .. " dropped: bot not available")
        return
    end

    local receiverName = lastWhisperFrom[botGuid]
    if not receiverName then
        print("[LlmBridgeBot] bot.say for guid=" .. tostring(botGuid) .. " dropped: no known whisper target")
        return
    end

    local mgr = GetPlayerbotsMgr()
    local botAI = mgr:GetPlayerbotAI(bot)
    if not botAI then
        print("[LlmBridgeBot] bot.say for guid=" .. tostring(botGuid) .. " dropped: no PlayerbotAI")
        return
    end

    botAI:Whisper(args.text, receiverName)
end)

RpcRegisterHandler("bot.query.profile", function(args)
    local bot = botPlayerByGuid[args.botGuid]
    if not isBotStillValid(bot) then
        error("bot " .. tostring(args.botGuid) .. " not available")
    end
    return botProfile(bot)
end)

RpcRegisterHandler("bot.list_active", function(args)
    local result = {}
    for botGuid, enabled in pairs(llmEnabledBots) do
        if enabled then
            local bot = botPlayerByGuid[botGuid]
            if isBotStillValid(bot) then
                local profile = botProfile(bot)
                profile.botGuid = botGuid
                table.insert(result, profile)
            end
        end
    end
    return result
end)
