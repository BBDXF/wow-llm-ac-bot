"""Command line for exercising the gateway chat endpoints without any model.

    python -m wowvoice.cli --url URL --user U --password P party   --player NAME
    python -m wowvoice.cli --url URL --user U --password P say     --player NAME "text"
    python -m wowvoice.cli --url URL --user U --password P whisper --player NAME --bot BOT "text"
"""
import argparse
import json
import sys

from .gateway import Gateway, GatewayError


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--url", required=True, help="gateway web console address, e.g. http://127.0.0.1:8788")
    ap.add_argument("--user", default="admin")
    ap.add_argument("--password", required=True)
    sub = ap.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("party", help="list your current group members")
    p.add_argument("--player", required=True)

    s = sub.add_parser("say", help="say something in the party channel as you")
    s.add_argument("--player", required=True)
    s.add_argument("text")

    w = sub.add_parser("whisper", help="whisper one bot as you")
    w.add_argument("--player", required=True)
    w.add_argument("--bot", required=True)
    w.add_argument("text")

    args = ap.parse_args(argv)
    gw = Gateway(args.url, args.user, args.password)
    try:
        if args.cmd == "party":
            out = gw.party(args.player)
        elif args.cmd == "say":
            out = gw.say(args.player, args.text, "party")
        else:
            out = gw.say(args.player, args.text, "whisper", args.bot)
    except GatewayError as e:
        print(f"error: {e}", file=sys.stderr)
        return 1
    print(json.dumps(out, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
