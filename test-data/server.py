"""Local browser fixtures for Domwisp. Run with python3 test-data/server.py."""

import base64
import hashlib
import json
import re
import secrets
import time
from email import policy
from email.parser import BytesParser
from http.cookies import SimpleCookie
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

INDEX = Path(__file__).with_name("index.html")
COOKIES = "/login-with-cookies"
STORAGE = "/login-with-to-local-storage"
TITLES = {COOKIES: "Cookie login", STORAGE: "localStorage login"}
COOKIE_TOKEN = secrets.token_urlsafe(24)
STORAGE_TOKEN = secrets.token_urlsafe(24)
REPLIES = {
    "events": (
        "Your browser opens one HTTP connection and keeps it open. "
        "Each time the server has something to share, it sends a small text event.\n\n"
        "Here, EventSource receives one word at a time. The page adds each word to this reply "
        "until the server sends a final event called “done”."
    ),
    "haiku": "Small words cross the wire\nOne by one the screen lights up\nThen the line goes still",
    "joke": "Why did the browser bring a tent?\n\nIt heard the server was going to keep the connection open all night.",
}

LOGIN = """
<form method="post">
  <label>Username <input name="username" autocomplete="username" required></label>
  <label>Password <input name="password" type="password" autocomplete="current-password" required></label>
  <button type="submit">Log in</button>
</form>
"""
LOGGED_IN = """
<p>Logged in as admin</p>
<form method="post"><button name="logout" value="1">Log out</button></form>
"""
RESTORE = """
<script>
const token = localStorage.getItem('domwisp-token')
if (token) {
  fetch(location.href, {headers: {Authorization: 'Bearer ' + token}}).then(response => {
    if (response.ok) document.querySelector('main').innerHTML = %s
    else localStorage.removeItem('domwisp-token')
  })
}
</script>
""" % json.dumps(LOGGED_IN)


class LoginHandler(BaseHTTPRequestHandler):
    def page(self, content, status=200):
        title = TITLES[self.route]
        body = f"""<!doctype html><html lang="en">
<meta charset="utf-8"><title>{title}</title>
<style>
  body {{font: 1rem system-ui; max-width: 22rem; margin: 12vh auto; padding: 1rem}}
  input, button {{display: block; font: inherit; padding: .5rem; margin: .4rem 0 1rem}}
</style>
<h1>{title}</h1><main>{content}</main></html>""".encode()
        self.send_body(body, status)

    def send_body(self, body, status=200, content_type="text/html", cache="no-store"):
        self.send_response(status)
        self.send_header("Content-Type", f"{content_type}; charset=utf-8")
        self.send_header("Cache-Control", cache)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    @property
    def route(self):
        return urlsplit(self.path).path

    def do_GET(self):
        if self.route == "/":
            self.send_body(INDEX.read_bytes())
        elif self.route == "/index.js":
            self.send_body(INDEX.with_suffix(".js").read_bytes(), content_type="text/javascript")
        elif self.route in ("/modules/first.js", "/modules/second.js"):
            if self.route == "/modules/first.js":
                time.sleep(0.15)
            self.send_body((INDEX.parent / self.route[1:]).read_bytes(),
                           content_type="text/javascript", cache="private, no-cache")
        elif self.route in ("/modules/counter.js", "/modules/step.js"):
            self.send_body((INDEX.parent / self.route[1:]).read_bytes(), content_type="text/javascript")
        elif self.route == "/modules/large.js":
            source = (INDEX.parent / "modules/large.js").read_bytes()
            self.send_body(source.ljust(5 << 19), content_type="text/javascript")
        elif self.route == "/index.css":
            self.send_body(INDEX.with_suffix(".css").read_bytes(), content_type="text/css")
        elif self.route == "/socket":
            self.echo_socket()
        elif self.route in ("/events", "/reply"):
            self.stream_reply()
        elif self.route == "/feed":
            query = parse_qs(urlsplit(self.path).query)
            if query.get("delay") == ["1"]:
                time.sleep(0.5)
            page = query.get("page", ["1"])[0]
            if not page.isdecimal() or len(page) > 6:
                return self.send_error(400)
            body = json.dumps({"item": f"Feed item {int(page)}"})
            try:
                self.send_body(body.encode(), content_type="application/json")
            except (BrokenPipeError, ConnectionResetError):
                pass
        elif self.route == COOKIES:
            cookies = SimpleCookie(self.headers.get("Cookie", ""))
            sid = cookies.get("domwisp_sid")
            self.page(LOGGED_IN if sid and sid.value == COOKIE_TOKEN else LOGIN)
        elif self.route == STORAGE:
            if "Authorization" in self.headers:
                valid = self.headers["Authorization"] == "Bearer " + STORAGE_TOKEN
                self.send_response(204 if valid else 401)
                self.send_header("Cache-Control", "no-store")
                self.end_headers()
            else:
                self.page(LOGIN + RESTORE)
        else:
            self.send_error(404)

    def stream_reply(self):
        events = self.route == "/events"
        topic = parse_qs(urlsplit(self.path).query).get("topic", ["events"])[0]
        last = self.headers.get("Last-Event-ID", "0")
        if topic not in REPLIES or not last.isdecimal() or len(last) > 6:
            return self.send_error(400)
        resume_after = int(last)
        self.send_response(200)
        content_type = "text/event-stream" if events else "text/plain"
        self.send_header("Content-Type", f"{content_type}; charset=utf-8")
        self.send_header("Cache-Control", "no-cache")
        self.end_headers()
        try:
            for number, word in enumerate(re.findall(r"\S+\s*", REPLIES[topic]), 1):
                if number <= resume_after:
                    continue
                if events:
                    data = json.dumps(word, ensure_ascii=False)
                    word = f"id: {number}\ndata: {data}\n\n"
                self.wfile.write(word.encode())
                self.wfile.flush()
                time.sleep(0.08)
            if events:
                self.wfile.write(b"event: done\ndata: complete\n\n")
                self.wfile.flush()
        except ConnectionError:
            pass

    def echo_socket(self):
        key = self.headers.get("Sec-WebSocket-Key")
        if not key or self.headers.get("Upgrade", "").lower() != "websocket":
            return self.send_error(400)
        magic = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
        digest = hashlib.sha1((key + magic).encode()).digest()
        self.protocol_version = "HTTP/1.1"
        self.close_connection = True
        self.send_response(101)
        self.send_header("Upgrade", "websocket")
        self.send_header("Connection", "Upgrade")
        self.send_header("Sec-WebSocket-Accept", base64.b64encode(digest).decode())
        self.end_headers()

        # The playground uses single, masked frames with small payloads.
        self.connection.settimeout(30)
        try:
            while len(header := self.rfile.read(2)) == 2:
                opcode, size = header
                if opcode not in (0x81, 0x82, 0x88, 0x89) or not size & 0x80:
                    return
                size &= 0x7f
                if size == 127:
                    return
                extra = self.rfile.read(2) if size == 126 else b""
                length = int.from_bytes(extra, "big") if extra else size
                mask = self.rfile.read(4)
                data = self.rfile.read(length)
                if len(mask) != 4 or len(data) != length:
                    return
                payload = bytes(b ^ mask[i % 4] for i, b in enumerate(data))
                reply = 0x8a if opcode == 0x89 else opcode
                self.wfile.write(bytes([reply, size]) + extra + payload)
                if opcode == 0x88:
                    return
        except (ConnectionError, TimeoutError):
            pass

    def do_POST(self):
        if self.route not in TITLES and self.route != "/multipart":
            return self.send_error(404)
        length = self.headers.get("Content-Length", "")
        limit = 12 * 1024 * 1024 if self.route == "/multipart" else 4096
        if not length.isdecimal() or len(length) > 8 or int(length) > limit:
            return self.send_error(413)
        body = self.rfile.read(int(length))
        if self.route == "/multipart":
            if self.headers.get_content_type() != "multipart/form-data":
                return self.send_error(415)
            header = f"Content-Type: {self.headers['Content-Type']}\r\n\r\n"
            message = BytesParser(policy=policy.default).parsebytes(header.encode() + body)
            if not message.is_multipart():
                return self.send_error(400)
            fields = []
            for part in message.iter_parts():
                name = part.get_param("name", header="content-disposition")
                value = part.get_payload(decode=True) or b""
                filename = part.get_filename()
                text = f"{filename} ({len(value)} bytes)" if filename else value.decode("utf-8", "replace")
                fields.append(f"{name}={text}")
            return self.send_body(", ".join(fields).encode(), content_type="text/plain")
        form = parse_qs(body.decode("utf-8", "replace"))
        logout = form.get("logout") == ["1"]
        if not logout and (form.get("username") != ["admin"] or form.get("password") != ["admin"]):
            return self.page("<p>Invalid username or password</p>" + LOGIN, 401)

        if self.route == COOKIES:
            value = "" if logout else COOKIE_TOKEN
            age = 0 if logout else 3600
            secure = "; Secure" if self.headers.get("X-Forwarded-Proto") == "https" else ""
            self.send_response(303)
            self.send_header("Location", COOKIES)
            self.send_header("Set-Cookie", f"domwisp_sid={value}; Path={COOKIES}; Max-Age={age}; HttpOnly; SameSite=Lax{secure}")
            self.end_headers()
        else:
            action = ("localStorage.removeItem('domwisp-token')" if logout else
                      f"localStorage.setItem('domwisp-token', '{STORAGE_TOKEN}')")
            self.page(f"<script>{action}; location.replace('{STORAGE}')</script>")


if __name__ == "__main__":
    with ThreadingHTTPServer(("127.0.0.1", 9090), LoginHandler) as server:
        print("Listening on http://localhost:9090", flush=True)
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass
