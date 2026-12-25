"""CI smoke test: run the built wowvoice.exe against a fake gateway.

    python tests/smoke_exe.py path\\to\\wowvoice.exe
"""
import os
import subprocess
import sys
import tempfile

sys.path.insert(0, os.path.dirname(__file__))
from fakegw import PASSWORD, USER, FakeGateway  # noqa: E402


def run(exe, args, cwd, stdin=None):
    p = subprocess.run([exe] + args, cwd=cwd, input=stdin, capture_output=True, text=True, encoding="utf-8", timeout=60)
    print(f"$ wowvoice {' '.join(args)}\n{p.stdout}{p.stderr}[exit {p.returncode}]")
    return p


def main():
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")  # CI console is cp1252
    exe = os.path.abspath(sys.argv[1])
    work = tempfile.mkdtemp()
    failures = []

    def check(cond, msg):
        print(("ok:   " if cond else "FAIL: ") + msg)
        if not cond:
            failures.append(msg)

    p = run(exe, ["--version"], work)
    check(p.returncode == 0 and "wowvoice" in p.stdout, "--version works")

    # no player configured -> clear error, non-zero
    p = run(exe, ["party"], work)
    check(p.returncode == 2 and "player" in p.stderr, "missing player is reported")

    with FakeGateway() as fake:
        base = ["--url", fake.url, "--user", USER, "--password", PASSWORD, "--player", "Andy"]
        p = run(exe, base + ["party"], work)
        check(p.returncode == 0 and "Lyra" in p.stdout, "party lists members")
        p = run(exe, base + ["say", "大家集合"], work)
        check(p.returncode == 0 and fake.requests[-1][2]["text"] == "大家集合", "say sends Chinese text intact")
        p = run(exe, base + ["whisper", "Lyra", "你好"], work)
        check(p.returncode == 0 and fake.requests[-1][2]["bot"] == "Lyra", "whisper carries the bot")

        # config file next to the working directory is picked up
        with open(os.path.join(work, "wowvoice.yaml"), "w", encoding="utf-8") as f:
            f.write(f"gateway:\n  url: {fake.url}\n  user: {USER}\n  password: {PASSWORD}\nplayer: Andy\n")
        p = run(exe, ["say", "来自配置文件"], work)
        check(p.returncode == 0 and fake.requests[-1][2]["player"] == "Andy", "wowvoice.yaml is read")

        # interactive console
        p = run(exe, [], work, stdin="/who\n/w 1\n私聊测试\n/p\n队伍测试\n/quit\n")
        check(p.returncode == 0 and "1. Lyra" in p.stdout, "interactive console starts and lists bots")
        bodies = [r[2] for r in fake.requests if r[0] == "POST"][-2:]
        check(bodies[0].get("channel") == "whisper" and bodies[1].get("channel") == "party", "console switches whisper/party")

    # init writes a config
    empty = tempfile.mkdtemp()
    p = run(exe, ["init"], empty)
    check(p.returncode == 0 and os.path.isfile(os.path.join(os.path.dirname(exe), "wowvoice.yaml")), "init writes wowvoice.yaml next to the exe")

    if failures:
        print(f"{len(failures)} check(s) FAILED")
        return 1
    print("all checks passed")
    return 0


if __name__ == "__main__":
    sys.exit(main())
