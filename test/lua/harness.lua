-- Offline harness for lua_scripts/llm_bridge_bot.lua: mocks the mod-ale /
-- mod-playerbots / mod-llm-bridge globals, loads the real script, and drives
-- its hooks and RPC handlers. It cannot prove the real API behaves this way
-- (see the "needs on-server verification" note in the script), but it catches
-- syntax errors, nil derefs, wrong control flow and protocol drift -- the
-- class of bug that otherwise only shows up as "the bot is silent in game".
--
-- Run: lua test/lua/harness.lua   (from the repo root)

local failures = 0
local realPrint = print
local function check(cond, msg)
    if not cond then
        failures = failures + 1
        realPrint("FAIL: " .. msg)
    else
        realPrint("ok:   " .. msg)
    end
end

-- ---- mock world --------------------------------------------------------
local emitted = {}          -- RpcEmit calls
local playerHooks, groupHooks = {}, {}
local notifications, handlers = {}, {}
local printed = {}
print = function(...) local t = {...}; for i, v in ipairs(t) do t[i] = tostring(v) end; printed[#printed + 1] = table.concat(t, " ") end

function RpcEmit(method, params) emitted[#emitted + 1] = { method = method, params = params } end
function RpcRegisterNotification(method, fn) notifications[method] = fn end
function RpcRegisterHandler(method, fn) handlers[method] = fn end
function RegisterPlayerEvent(id, fn) playerHooks[id] = fn end
function RegisterGroupEvent(id, fn) groupHooks[id] = fn end

local playersByGuid = {}
local echoes = {}           -- Unit:SendChatMessageToPlayer calls
function GetPlayerByName(name)
    for _, p in pairs(playersByGuid) do if p._name == name then return p end end
end
local function newPlayer(guid, name, opts)
    opts = opts or {}
    local p = { _guid = guid, _name = name, _bot = opts.bot, sent = {} }
    function p:GetGUIDLow() return self._guid end
    function p:GetGUID() return self._guid end
    function p:GetName() return self._name end
    function p:IsInWorld() return true end
    -- like real mod-ale: IsDuringRemoveFromWorld is NOT exposed to Lua
    function p:GetClass() return opts.class or 5 end
    function p:GetRace() return opts.race or 1 end
    function p:GetGender() return opts.gender or 1 end
    function p:GetLevel() return 80 end
    function p:IsTank() return false end
    function p:IsHealer() return true end
    function p:IsDps() return false end
    function p:GetHealth() return 100 end
    function p:GetMaxHealth() return 200 end
    function p:GetCoinage() return 123 * 10000 end
    function p:GetZoneId() return 1 end
    function p:GetEquippedItemBySlot(slot)
        if slot == 15 then return { GetName = function() return "Staff" end, GetCount = function() return 1 end, GetQuality = function() return 4 end, GetItemLevel = function() return 200 end } end
    end
    function p:GetItemByPos(bag, slot)
        if bag == 255 and slot == 23 then return { GetName = function() return "Water" end, GetCount = function() return 20 end, GetQuality = function() return 1 end, GetItemLevel = function() return 1 end } end
    end
    function p:SendBroadcastMessage() end
    -- Unit:SendChatMessageToPlayer(type, lang, msg, target): record who "said" what to whom
    function p:SendChatMessageToPlayer(t, lang, msg, target)
        if self.echoFails then error("boom") end
        echoes[#echoes + 1] = { type = t, lang = lang, text = msg, from = self._name, to = target._name }
    end
    playersByGuid[guid] = p
    return p
end

local ai = { sayCalls = {}, partyCalls = {}, whisperCalls = {}, inGroup = true, whisperOk = true, strategies = {} }
local function botAIFor() return {
    HasStrategy = function(_, name, state) return ai.strategies[name] == true end,
    ChangeStrategy = function(_, spec, state)
        local sign, name = spec:sub(1, 1), spec:sub(2)
        ai.strategies[name] = (sign == "+") or nil
    end,
    Say = function(_, text) ai.sayCalls[#ai.sayCalls + 1] = text; return true end,
    SayToParty = function(_, text) ai.partyCalls[#ai.partyCalls + 1] = text; return ai.inGroup end,
    Whisper = function(_, text, to) ai.whisperCalls[#ai.whisperCalls + 1] = { text, to }; return ai.whisperOk end,
} end

local human = newPlayer(1, "Andy")
local bot = newPlayer(101, "Lyra", { bot = true })
local botsByName = { [bot] = true }
function GetPlayerbotsMgr()
    return { GetPlayerbotAI = function(_, player) if player == bot then return botAIFor() end return nil end }
end
function GetPlayerByGUID(guid) return playersByGuid[guid] end

local group = {
    GetMembers = function() return { human, bot } end,
    GetLeaderGUID = function() return 1 end,
}
function group.GetMembers_() end
bot.GetGroup = function() return group end
human.GetGroup = function() return group end

-- ---- load the real script ---------------------------------------------
local chunk, err = loadfile("lua_scripts/llm_bridge_bot.lua")
if not chunk then print = realPrint; print("cannot load script: " .. tostring(err)); os.exit(1) end
local ok, loadErr = pcall(chunk)
check(ok, "script loads without error" .. (ok and "" or (": " .. tostring(loadErr))))

check(notifications["bot.say"] ~= nil, "bot.say notification registered")
check(handlers["bot.query.profile"] ~= nil, "bot.query.profile handler registered")
check(handlers["bot.query.state"] ~= nil, "bot.query.state handler registered (was once trapped inside the header comment)")
check(handlers["bot.list_active"] ~= nil, "bot.list_active handler registered")
check(playerHooks[19] and playerHooks[20] and groupHooks[1] and groupHooks[3], "whisper/group-chat/group-join/leave hooks registered")

local function lastEmit(method)
    for i = #emitted, 1, -1 do if emitted[i].method == method then return emitted[i].params end end
end

-- ---- scenario: before the bot is enabled -------------------------------
playerHooks[20](20, human, "hello team", 0, 0, group)
check(lastEmit("bot.event.party") == nil, "party chat is NOT forwarded while no bot is LLM-enabled")
local sawHint = false
for _, l in ipairs(printed) do if l:find("none: no bot in this group is LLM%-enabled") then sawHint = true end end
check(sawHint, "a log line explains why nothing was forwarded")

-- ---- bot joins the group -> auto-enabled -------------------------------
groupHooks[1](1, group, bot:GetGUIDLow())
check(lastEmit("bot.event.session_reset") ~= nil, "joining a group resets the bot's session")
check(ai.strategies["llm-nochat"] == true, "joining a group adds the llm-nochat strategy (native preset chat replies off)")
ai.strategies = {} -- playerbots ResetStrategies wipes strategies
-- a player's /say (hook 18) mutes the LLM bots in their group before playerbots reacts to it
playerHooks[18](18, human, "hello world", 0, 0)
check(ai.strategies["llm-nochat"] == true, "a player's /say re-asserts the strategy for LLM bots in their group")
ai.strategies = {}

playerHooks[20](20, human, "Lyra are you there?", 0, 0, group)
local ev = lastEmit("bot.event.party")
check(ev ~= nil and ev.botGuid == 101 and ev.from == "Andy" and ev.addressed == true, "party chat forwarded with addressed=true when the bot is named")
check(ai.strategies["llm-nochat"] == true, "the strategy is re-asserted after a reset, the next time the bot is seen")
playerHooks[20](20, human, "anyone for a dungeon?", 0, 0, group)
check(lastEmit("bot.event.party").addressed == false, "addressed=false when not named")

-- whisper -> chat event
playerHooks[19](19, human, "hi there", 0, 0, bot)
ev = lastEmit("bot.event.chat")
check(ev ~= nil and ev.botGuid == 101 and ev.text == "hi there", "whisper forwarded as bot.event.chat")

-- a whisper whose SENDER is a playerbot (playerbots status/reply text) is not forwarded
local before = #emitted
playerHooks[19](19, bot, "I am ready", 0, 0, bot)
check(#emitted == before, "whispers sent BY a playerbot are never forwarded to the gateway")

-- a native (non-LLM) playerbot speaking in party is forwarded as history only
local other = newPlayer(102, "Brak", { bot = true })
group.GetMembers = function() return { human, bot, other } end
local oldGetAI = GetPlayerbotsMgr
GetPlayerbotsMgr = function() return { GetPlayerbotAI = function(_, p) if p == bot or p == other then return botAIFor() end end } end
playerHooks[20](20, other, "following you", 0, 0, group)
ev = lastEmit("bot.event.party")
check(ev and ev.fromBot == true and ev.addressed == false and ev.botGuid == 101, "native bot party line forwarded as fromBot history, never addressed")
before = #emitted
playerHooks[20](20, bot, "my own reply", 0, 0, group)
check(#emitted == before, "an LLM bot's own party line is not echoed back (gateway records it itself)")
GetPlayerbotsMgr = oldGetAI
group.GetMembers = function() return { human, bot } end

-- ---- bot.say delivery ---------------------------------------------------
notifications["bot.say"]({ botGuid = 101, text = "on my way", channel = "party" })
check(ai.partyCalls[1] == "on my way", "bot.say channel=party calls SayToParty")
local res = lastEmit("bot.say_result")
check(res and res.ok == true and res.channel == "party", "successful party delivery is reported ok")

notifications["bot.say"]({ botGuid = 101, text = "nice kill", channel = "say" })
check(ai.sayCalls[1] == "nice kill" and #ai.whisperCalls == 0, "bot.say channel=say uses ordinary Say, never a whisper")

notifications["bot.say"]({ botGuid = 101, text = "hello back", channel = "whisper" })
check(ai.whisperCalls[1] and ai.whisperCalls[1][2] == "Andy", "bot.say channel=whisper whispers the last whisperer")
check(lastEmit("bot.say_result").ok == true, "successful whisper delivery is reported ok")

ai.inGroup = false
notifications["bot.say"]({ botGuid = 101, text = "x", channel = "party" })
res = lastEmit("bot.say_result")
check(res.ok == false and res.detail:find("not in a group"), "SayToParty=false is reported with a reason")
ai.inGroup = true

ai.whisperOk = false
notifications["bot.say"]({ botGuid = 101, text = "x", channel = "whisper" })
check(lastEmit("bot.say_result").ok == false and lastEmit("bot.say_result").detail:find("not found online"), "Whisper=false is reported with a reason")

notifications["bot.say"]({ botGuid = 999, text = "x", channel = "party" })
check(lastEmit("bot.say_result").ok == false and lastEmit("bot.say_result").detail:find("not in the script's cache"), "unknown bot guid is reported, not silently dropped")

-- a thrown API error must still produce a report
local savedMgr = GetPlayerbotsMgr
GetPlayerbotsMgr = function() error("boom") end
notifications["bot.say"]({ botGuid = 101, text = "x", channel = "party" })
check(lastEmit("bot.say_result").ok == false, "an API error during delivery is caught and reported, not thrown")
GetPlayerbotsMgr = savedMgr

-- ---- RPC handlers -------------------------------------------------------
local prof = handlers["bot.query.profile"]({ botGuid = 101 })
check(prof.name == "Lyra" and prof.gender == 1 and prof.level == 80, "profile includes name/gender/level")
local st = handlers["bot.query.state"]({ botGuid = 101 })
check(st.level == 80 and st.gold == 123 and #st.equipped == 1 and #st.bags == 1, "state includes level/gold/equipped/bags")
check(#st.members == 1 and st.members[1].name == "Andy", "state lists party members except the bot itself")
local active = handlers["bot.list_active"]({})
check(#active == 1 and active[1].botGuid == 101, "list_active returns the enabled bot")

-- ---- player.say / player.party (voice client) ----------------------------
check(handlers["player.say"] ~= nil and handlers["player.party"] ~= nil, "player.say / player.party handlers registered")

local before = #emitted
local r = handlers["player.say"]({ player = "Andy", text = "Lyra come here", channel = "party" })
check(r.ok == true and r.echoed == 1 and r.notified == 1, "party player.say echoes to the human and notifies the LLM bot")
check(#echoes == 1 and echoes[1].type == 2 and echoes[1].from == "Andy" and echoes[1].to == "Andy" and echoes[1].text == "Lyra come here",
    "party echo is a CHAT_MSG_PARTY line from the speaker to every human member (the bot is not a client)")
ev = lastEmit("bot.event.party")
check(ev and ev.from == "Andy" and ev.text == "Lyra come here" and ev.addressed == true, "party player.say dispatches the same bot.event.party as typed chat")

echoes = {}
r = handlers["player.say"]({ player = "Andy", text = "hello privately", channel = "whisper", bot = "Lyra" })
check(r.ok == true and #echoes == 1 and echoes[1].type == 9 and echoes[1].from == "Lyra" and echoes[1].to == "Andy",
    "whisper echo is a WHISPER_INFORM line (sender = the bot, shown to the speaker)")
ev = lastEmit("bot.event.chat")
check(ev and ev.botGuid == 101 and ev.from == "Andy" and ev.text == "hello privately", "whisper player.say dispatches bot.event.chat")

-- echo failure => nothing is dispatched
human.echoFails = true
before = #emitted
local okCall, errMsg = pcall(handlers["player.say"], { player = "Andy", text = "should not reach bots", channel = "party" })
check(not okCall and tostring(errMsg):find("echo to the game chat failed"), "a failed echo aborts player.say with an error")
check(#emitted == before, "nothing is dispatched to the bots when the echo failed")
human.echoFails = nil

-- validation errors
okCall, errMsg = pcall(handlers["player.say"], { player = "Nobody", text = "x", channel = "party" })
check(not okCall and tostring(errMsg):find("not online"), "unknown player is an error")
okCall, errMsg = pcall(handlers["player.say"], { player = "Lyra", text = "x", channel = "party" })
check(not okCall and tostring(errMsg):find("is a bot"), "a bot cannot be impersonated")
okCall, errMsg = pcall(handlers["player.say"], { player = "Andy", text = "", channel = "party" })
check(not okCall and tostring(errMsg):find("text is required"), "empty text is an error")
okCall, errMsg = pcall(handlers["player.say"], { player = "Andy", text = "x", channel = "yell" })
check(not okCall and tostring(errMsg):find("channel must be"), "unknown channel is an error")
local mgrBefore = GetPlayerbotsMgr
GetPlayerbotsMgr = function() return { GetPlayerbotAI = function(_, p) if p == bot or p == other then return botAIFor() end end } end
okCall, errMsg = pcall(handlers["player.say"], { player = "Andy", text = "x", channel = "whisper", bot = "Brak" })
GetPlayerbotsMgr = mgrBefore
check(not okCall and tostring(errMsg):find("not LLM%-enabled"), "whispering a non-LLM bot is an error")
local soloHuman = newPlayer(2, "Solo")
soloHuman.GetGroup = function() return nil end
okCall, errMsg = pcall(handlers["player.say"], { player = "Solo", text = "x", channel = "party" })
check(not okCall and tostring(errMsg):find("not in a group"), "party player.say without a group is an error")

local pr = handlers["player.party"]({ player = "Andy" })
check(pr.inGroup == true and #pr.members == 2, "player.party lists every group member")
local sawBot, sawSelf = false, false
for _, m in ipairs(pr.members) do
    if m.name == "Lyra" and m.isBot and m.llmEnabled and m.botGuid == 101 and m.gender == 1 then sawBot = true end
    if m.name == "Andy" and m.isSelf and not m.isBot and m.botGuid == nil then sawSelf = true end
end
check(sawBot and sawSelf, "player.party marks bots (guid, llmEnabled, gender) and the caller (isSelf)")
check(handlers["player.party"]({ player = "Solo" }).inGroup == false, "player.party reports inGroup=false when not grouped")

-- ---- leaving the group --------------------------------------------------
groupHooks[3](3, group, bot:GetGUIDLow())
check(ai.strategies["llm-nochat"] == nil, "leaving the group removes the llm-nochat strategy")
playerHooks[20](20, human, "still there?", 0, 0, group)
local before = #emitted
check(lastEmit("bot.event.party").text ~= "still there?", "after leaving the group the bot no longer receives party chat")

print = realPrint
if failures > 0 then
    print(string.format("\n%d check(s) FAILED", failures))
    os.exit(1)
end
print("\nall checks passed")
