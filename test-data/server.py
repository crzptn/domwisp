"""Local browser fixtures for Domwisp. Run with python3 test-data/server.py."""

import json
import secrets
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

    def send_body(self, body, status=200, content_type="text/html"):
        self.send_response(status)
        self.send_header("Content-Type", f"{content_type}; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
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

    def do_POST(self):
        if self.route not in TITLES:
            return self.send_error(404)
        length = self.headers.get("Content-Length", "")
        if not length.isdecimal() or len(length) > 4 or int(length) > 4096:
            return self.send_error(400)
        form = parse_qs(self.rfile.read(int(length)).decode("utf-8", "replace"))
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
