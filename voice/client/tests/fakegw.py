"""A tiny fake of the gateway's /api/chat/* endpoints, for tests and the CI exe smoke test."""
import base64
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse

USER, PASSWORD = "admin", "secret"


class FakeGateway:
    def __init__(self):
        self.requests = []  # (method, path, body)
        self.say_error = None  # set to a string to make /say answer 502
        gw = self

        class H(BaseHTTPRequestHandler):
            def log_message(self, *a):
                pass

            def _auth(self):
                want = "Basic " + base64.b64encode(f"{USER}:{PASSWORD}".encode()).decode()
                if self.headers.get("Authorization") != want:
                    self._send(401, "unauthorized")
                    return False
                return True

            def _send(self, code, body, ctype="text/plain; charset=utf-8"):
                data = body if isinstance(body, bytes) else body.encode("utf-8")
                self.send_response(code)
                self.send_header("Content-Type", ctype)
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

            def do_POST(self):
                if not self._auth():
                    return
                n = int(self.headers.get("Content-Length", 0))
                body = json.loads(self.rfile.read(n).decode("utf-8")) if n else {}
                gw.requests.append(("POST", self.path, body))
                if self.path == "/api/chat/say":
                    if gw.say_error:
                        self._send(502, gw.say_error)
                    else:
                        self._send(200, json.dumps({"ok": True, "echoed": 1, "notified": 2}), "application/json")
                else:
                    self._send(404, "not found")

            def do_GET(self):
                if not self._auth():
                    return
                u = urlparse(self.path)
                gw.requests.append(("GET", self.path, parse_qs(u.query)))
                if u.path == "/api/chat/party":
                    self._send(200, json.dumps({
                        "player": "Andy", "inGroup": True,
                        "members": [
                            {"name": "Andy", "isBot": False, "isSelf": True},
                            {"name": "Lyra", "isBot": True, "llmEnabled": True, "level": 80, "botGuid": 101},
                            {"name": "Brak", "isBot": True, "llmEnabled": False, "level": 79, "botGuid": 102},
                        ]}), "application/json")
                else:
                    self._send(404, "not found")

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), H)
        self.url = f"http://127.0.0.1:{self.server.server_address[1]}"
        self._t = threading.Thread(target=self.server.serve_forever, daemon=True)

    def __enter__(self):
        self._t.start()
        return self

    def __exit__(self, *a):
        self.server.shutdown()
        self.server.server_close()
