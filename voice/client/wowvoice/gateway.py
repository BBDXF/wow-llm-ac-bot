"""Minimal client for the gateway's in-game chat endpoints (stdlib only).

    POST /api/chat/say    {player, channel, bot, text}
    GET  /api/chat/party  ?player=NAME

Both need the console's HTTP Basic credentials. The gateway answers 502 with
the game server's reason (player offline, not in a group, echo failed, ...).
"""
import base64
import json
import urllib.error
import urllib.parse
import urllib.request

MAX_CHAT_BYTES = 255  # WoW drops longer lines; ~85 Chinese characters


class GatewayError(Exception):
    """The gateway refused or failed the request; str() is the reason."""


def split_text(text: str, limit: int = MAX_CHAT_BYTES):
    """Split text into pieces of at most `limit` UTF-8 bytes, preferring to
    break after sentence punctuation, never inside a character."""
    text = text.strip()
    pieces = []
    while text:
        if len(text.encode("utf-8")) <= limit:
            pieces.append(text)
            break
        cut, size, last_break = 0, 0, 0
        for i, ch in enumerate(text):
            size += len(ch.encode("utf-8"))
            if size > limit:
                break
            cut = i + 1
            if ch in "。!?!?;;,,、\n ":
                last_break = i + 1
        end = last_break if last_break >= cut // 2 and last_break > 0 else cut
        pieces.append(text[:end].strip())
        text = text[end:].strip()
    return [p for p in pieces if p]


class Gateway:
    def __init__(self, base_url: str, user: str, password: str, timeout: float = 10.0):
        self.base_url = base_url.rstrip("/")
        token = base64.b64encode(f"{user}:{password}".encode("utf-8")).decode("ascii")
        self._auth = "Basic " + token
        self.timeout = timeout

    def _request(self, method: str, path: str, body=None):
        data = None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8")
        req = urllib.request.Request(self.base_url + path, data=data, method=method)
        req.add_header("Authorization", self._auth)
        if data is not None:
            req.add_header("Content-Type", "application/json; charset=utf-8")
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                return json.loads(resp.read().decode("utf-8") or "{}")
        except urllib.error.HTTPError as e:
            raise GatewayError(f"HTTP {e.code}: {e.read().decode('utf-8', 'replace').strip()}") from None
        except urllib.error.URLError as e:
            raise GatewayError(f"cannot reach the gateway: {e.reason}") from None

    def party(self, player: str):
        """The player's current group members (bots and humans)."""
        return self._request("GET", "/api/chat/party?" + urllib.parse.urlencode({"player": player}))

    def say(self, player: str, text: str, channel: str = "party", bot: str = ""):
        """Speak as `player`. Long text is split into several lines; returns
        the list of per-line results."""
        results = []
        for piece in split_text(text):
            body = {"player": player, "channel": channel, "text": piece}
            if channel == "whisper":
                body["bot"] = bot
            results.append(self._request("POST", "/api/chat/say", body))
        return results
