"""wowvoice command line.

    wowvoice.exe                      interactive chat console (default)
    wowvoice.exe party                list your current group members
    wowvoice.exe say "text"           say something in the party channel
    wowvoice.exe whisper BOT "text"   whisper one bot
    wowvoice.exe init                 write a default wowvoice.yaml here

Settings come from wowvoice.yaml; the options below override it.
"""
import argparse
import os
import sys

from . import __version__
from .config import CONFIG_NAME, ConfigError, app_dir, find_config, load
from .gateway import Gateway, GatewayError

HELP = """命令:
  直接输入文字      发给当前目标(队伍或某个 bot)
  /p                切换到队伍频道
  /w 名字或编号     私聊某个 bot(编号见 /who)
  /who              列出你当前队伍的成员
  /help             显示本帮助
  /quit             退出
"""


def _print(msg=""):
    print(msg, flush=True)


class Session:
    """State of the interactive console: where plain text goes."""

    def __init__(self, gw, player, channel="party", bot=""):
        self.gw = gw
        self.player = player
        self.channel = channel
        self.bot = bot
        self.members = []  # bots from the last /who, for numeric /w

    def target_label(self) -> str:
        return "队伍" if self.channel == "party" else f"私聊 {self.bot}"

    def handle(self, line: str):
        """Process one input line. Returns (output text or None, quit?)."""
        line = line.strip()
        if not line:
            return None, False
        if line.startswith("/"):
            cmd, _, arg = line[1:].partition(" ")
            arg = arg.strip()
            cmd = cmd.lower()
            if cmd in ("quit", "exit", "q"):
                return None, True
            if cmd in ("help", "h", "?"):
                return HELP, False
            if cmd in ("p", "party"):
                self.channel, self.bot = "party", ""
                return "目标:队伍", False
            if cmd in ("who", "list"):
                return self._who(), False
            if cmd in ("w", "whisper"):
                return self._whisper(arg), False
            return f"未知命令 /{cmd},输入 /help 查看", False
        try:
            results = self.gw.say(self.player, line, self.channel, self.bot)
        except GatewayError as e:
            return f"发送失败:{e}", False
        notified = sum(int(r.get("notified", 0)) for r in results if isinstance(r, dict))
        if self.channel == "party":
            return f"已发送({notified} 个 bot 收到)", False
        return "已发送", False

    def _who(self) -> str:
        try:
            info = self.gw.party(self.player)
        except GatewayError as e:
            return f"取队伍失败:{e}"
        if not info.get("inGroup"):
            return "你现在不在队伍里。先组队,或者用游戏里的 .playerbots 命令加 bot。"
        self.members = [m for m in info.get("members", []) if m.get("isBot")]
        rows = []
        for i, m in enumerate(self.members, 1):
            tag = "" if m.get("llmEnabled") else "(未启用 LLM)"
            rows.append(f"  {i}. {m.get('name', '?')} 等级{m.get('level', '?')}{tag}")
        humans = [m.get("name", "?") for m in info.get("members", []) if not m.get("isBot") and not m.get("isSelf")]
        out = ["队伍里的 bot:"] + (rows or ["  (没有)"])
        if humans:
            out.append("其他真人:" + "、".join(humans))
        return "\n".join(out)

    def _whisper(self, arg: str) -> str:
        if not arg:
            return "用法:/w 名字  或  /w 编号(先用 /who 看编号)"
        name = arg
        if arg.isdigit() and 1 <= int(arg) <= len(self.members):
            name = self.members[int(arg) - 1].get("name", arg)
        self.channel, self.bot = "whisper", name
        return f"目标:私聊 {name}"


def repl(gw, cfg) -> int:
    player = cfg["player"]
    channel = cfg["target"]["start"]
    bot = cfg["target"]["bot"]
    if channel == "whisper" and not bot:
        channel = "party"
    s = Session(gw, player, channel, bot)
    _print(f"wowvoice {__version__}  角色:{player}  网关:{gw.base_url}")
    _print(HELP)
    while True:
        try:
            line = input(f"[{s.target_label()}] > ")
        except (EOFError, KeyboardInterrupt):
            _print()
            return 0
        out, quit_ = s.handle(line)
        if out:
            _print(out)
        if quit_:
            return 0


def build_parser():
    ap = argparse.ArgumentParser(prog="wowvoice", description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--version", action="version", version=f"wowvoice {__version__}")
    ap.add_argument("--config", default="", help=f"path to {CONFIG_NAME}")
    ap.add_argument("--url", default="", help="gateway console URL")
    ap.add_argument("--user", default="")
    ap.add_argument("--password", default="")
    ap.add_argument("--player", default="", help="your character name")
    sub = ap.add_subparsers(dest="cmd")
    sub.add_parser("party", help="list your current group members")
    sub.add_parser("init", help=f"write a default {CONFIG_NAME} next to the program")
    s = sub.add_parser("say", help="say something in the party channel")
    s.add_argument("text")
    w = sub.add_parser("whisper", help="whisper one bot")
    w.add_argument("bot")
    w.add_argument("text")
    return ap


def write_default_config() -> int:
    from .config import DEFAULTS  # noqa: F401  (documents that defaults live there)

    dest = os.path.join(app_dir(), CONFIG_NAME)
    if os.path.exists(dest):
        _print(f"{dest} 已存在,没有覆盖。")
        return 0
    src = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", CONFIG_NAME)
    template = None
    for cand in (src, os.path.join(getattr(sys, "_MEIPASS", ""), CONFIG_NAME)):
        if os.path.isfile(cand):
            with open(cand, "r", encoding="utf-8") as f:
                template = f.read()
            break
    if template is None:
        template = "gateway:\n  url: http://127.0.0.1:8788\n  user: admin\n  password: wowllm\nplayer: \"\"\ntarget:\n  start: party\n  bot: \"\"\n"
    with open(dest, "w", encoding="utf-8") as f:
        f.write(template)
    _print(f"已生成 {dest},请填写 player(你的角色名)。")
    return 0


def _pause_if_double_clicked(code: int) -> int:
    # A console window opened by double-clicking closes at exit; keep the message readable.
    if getattr(sys, "frozen", False) and len(sys.argv) == 1 and code != 0:
        try:
            input("按回车键退出…")
        except (EOFError, KeyboardInterrupt):
            pass
    return code


def main(argv=None) -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace")
        except (AttributeError, ValueError):
            pass
    try:
        if not sys.stdin.isatty():  # piped input (tests, scripts): don't rely on the ANSI code page
            sys.stdin.reconfigure(encoding="utf-8", errors="replace")
    except (AttributeError, ValueError):
        pass
    args = build_parser().parse_args(argv)

    if args.cmd == "init":
        return write_default_config()

    try:
        cfg = load(find_config(args.config))
    except ConfigError as e:
        print(f"配置错误:{e}", file=sys.stderr)
        return _pause_if_double_clicked(2)
    if args.url:
        cfg["gateway"]["url"] = args.url
    if args.user:
        cfg["gateway"]["user"] = args.user
    if args.password:
        cfg["gateway"]["password"] = args.password
    if args.player:
        cfg["player"] = args.player
    if not cfg["player"]:
        print(f"请先在 {CONFIG_NAME} 里填写 player(你的角色名),或用 --player 指定。", file=sys.stderr)
        return _pause_if_double_clicked(2)

    gw = Gateway(cfg["gateway"]["url"], cfg["gateway"]["user"], cfg["gateway"]["password"])
    try:
        if args.cmd is None:
            return repl(gw, cfg)
        import json
        if args.cmd == "party":
            out = gw.party(cfg["player"])
        elif args.cmd == "say":
            out = gw.say(cfg["player"], args.text, "party")
        else:
            out = gw.say(cfg["player"], args.text, "whisper", args.bot)
        print(json.dumps(out, ensure_ascii=False, indent=2))
        return 0
    except GatewayError as e:
        print(f"error: {e}", file=sys.stderr)
        return _pause_if_double_clicked(1)


if __name__ == "__main__":
    sys.exit(main())
