import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(__file__), ".."))
sys.path.insert(0, os.path.dirname(__file__))

from fakegw import PASSWORD, USER, FakeGateway  # noqa: E402
from wowvoice import cli  # noqa: E402
from wowvoice.config import ConfigError, load  # noqa: E402
from wowvoice.gateway import Gateway, GatewayError, split_text  # noqa: E402


class SplitTextTest(unittest.TestCase):
    def test_short_text_untouched(self):
        self.assertEqual(split_text("  你好  "), ["你好"])

    def test_long_text_split_on_bytes_without_loss(self):
        text = "你好。" * 60
        parts = split_text(text)
        self.assertGreater(len(parts), 1)
        self.assertTrue(all(len(p.encode("utf-8")) <= 255 for p in parts))
        self.assertEqual("".join(parts), text)

    def test_no_punctuation_still_splits(self):
        parts = split_text("字" * 200)
        self.assertTrue(all(len(p.encode("utf-8")) <= 255 for p in parts))
        self.assertEqual("".join(parts), "字" * 200)


class ConfigTest(unittest.TestCase):
    def _write(self, text):
        f = tempfile.NamedTemporaryFile("w", suffix=".yaml", delete=False, encoding="utf-8")
        f.write(text)
        f.close()
        self.addCleanup(os.unlink, f.name)
        return f.name

    def test_defaults_without_file(self):
        cfg = load(None)
        self.assertEqual(cfg["gateway"]["url"], "http://127.0.0.1:8788")
        self.assertEqual(cfg["target"]["start"], "party")

    def test_file_overrides_and_partial(self):
        cfg = load(self._write("gateway:\n  url: http://10.0.0.5:8788\nplayer: 小德之神\n"))
        self.assertEqual(cfg["gateway"]["url"], "http://10.0.0.5:8788")
        self.assertEqual(cfg["gateway"]["user"], "admin")  # untouched default
        self.assertEqual(cfg["player"], "小德之神")

    def test_blank_values_keep_empty(self):
        cfg = load(self._write('player: ""\ntarget:\n  bot:\n'))
        self.assertEqual(cfg["player"], "")
        self.assertEqual(cfg["target"]["bot"], "")

    def test_unknown_key_is_an_error(self):
        with self.assertRaises(ConfigError):
            load(self._write("gatewy:\n  url: x\n"))

    def test_bad_start_is_an_error(self):
        with self.assertRaises(ConfigError):
            load(self._write("target:\n  start: shout\n"))

    def test_invalid_yaml_is_an_error(self):
        with self.assertRaises(ConfigError):
            load(self._write("gateway: [unclosed\n"))

    def test_shipped_wowvoice_yaml_is_valid(self):
        shipped = os.path.join(os.path.dirname(__file__), "..", "wowvoice.yaml")
        cfg = load(shipped)
        self.assertEqual(cfg["player"], "")
        self.assertEqual(cfg["gateway"]["password"], "wowllm")


class GatewayTest(unittest.TestCase):
    def test_say_party_and_auth(self):
        with FakeGateway() as fake:
            gw = Gateway(fake.url, USER, PASSWORD)
            res = gw.say("Andy", "大家集合")
            self.assertEqual(res[0]["notified"], 2)
            method, path, body = fake.requests[-1]
            self.assertEqual((method, path), ("POST", "/api/chat/say"))
            self.assertEqual(body, {"player": "Andy", "channel": "party", "text": "大家集合"})

    def test_whisper_carries_bot(self):
        with FakeGateway() as fake:
            Gateway(fake.url, USER, PASSWORD).say("Andy", "你好", "whisper", "Lyra")
            self.assertEqual(fake.requests[-1][2]["bot"], "Lyra")

    def test_long_text_is_sent_as_several_lines(self):
        with FakeGateway() as fake:
            Gateway(fake.url, USER, PASSWORD).say("Andy", "你好。" * 60)
            self.assertEqual(len(fake.requests), 3)

    def test_wrong_password(self):
        with FakeGateway() as fake:
            with self.assertRaises(GatewayError) as cm:
                Gateway(fake.url, USER, "nope").party("Andy")
            self.assertIn("401", str(cm.exception))

    def test_game_error_text_is_surfaced(self):
        with FakeGateway() as fake:
            fake.say_error = "player 'Andy' is not in a group"
            with self.assertRaises(GatewayError) as cm:
                Gateway(fake.url, USER, PASSWORD).say("Andy", "hi")
            self.assertIn("not in a group", str(cm.exception))

    def test_unreachable(self):
        with self.assertRaises(GatewayError):
            Gateway("http://127.0.0.1:1", USER, PASSWORD, timeout=2).party("Andy")


class SessionTest(unittest.TestCase):
    def test_modes_and_sending(self):
        with FakeGateway() as fake:
            s = cli.Session(Gateway(fake.url, USER, PASSWORD), "Andy")
            out, quit_ = s.handle("大家集合")
            self.assertFalse(quit_)
            self.assertIn("2 个 bot", out)
            self.assertEqual(fake.requests[-1][2]["channel"], "party")

            out, _ = s.handle("/who")
            self.assertIn("1. Lyra", out)
            self.assertIn("未启用 LLM", out)

            out, _ = s.handle("/w 1")
            self.assertEqual(out, "目标:私聊 Lyra")
            s.handle("你好")
            body = fake.requests[-1][2]
            self.assertEqual((body["channel"], body["bot"]), ("whisper", "Lyra"))

            out, _ = s.handle("/p")
            self.assertEqual(out, "目标:队伍")
            s.handle("再见")
            self.assertEqual(fake.requests[-1][2]["channel"], "party")

    def test_commands_and_errors(self):
        with FakeGateway() as fake:
            fake.say_error = "echo to the game chat failed"
            s = cli.Session(Gateway(fake.url, USER, PASSWORD), "Andy")
            self.assertEqual(s.handle("/quit"), (None, True))
            self.assertEqual(s.handle("   "), (None, False))
            self.assertIn("未知命令", s.handle("/zzz")[0])
            self.assertIn("用法", s.handle("/w")[0])
            self.assertIn("发送失败", s.handle("hello")[0])


if __name__ == "__main__":
    unittest.main()
