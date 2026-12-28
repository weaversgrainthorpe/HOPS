"""The made-up web server of the install.sh tests. It runs only inside their throwaway container.

    server.py <folder>    the folder has cert.pem and key.pem, and gets "requests" and "ready"

http://127.0.0.1:8099/<kind>/<file> gives the files of a release, in the way that <kind> says (see serve).
https://github.com (this same computer, by /etc/hosts) sends each request on, as GitHub does. The file "github" in the
folder has the kind that it gives; without it, that is "good".
"""

import hashlib
import http.server
import os
import re
import ssl
import sys
import threading
import time

folder = sys.argv[1]
RELEASE = "/weaversgrainthorpe/HOPS/releases/"

PROGRAM = """#!/bin/bash
# This stands in for the HOPS program. Each HOPS from 3.2.0 on has this in its help: hops install [options]
VERSION=%s
. /packaging/test/made-up-hops.sh
"""


def files(kind, version):
    program = (PROGRAM % version).encode()
    if kind == "old":  # as 2.2.1 and 3.1.0: any word starts it
        program = b"#!/bin/bash\ntouch /tmp/t/old-hops-was-run\n"
    if kind == "wrong-processor":
        program = b"\x7fELF hops install [options]"
    if kind == "big":
        program += b"#" * 3_000_000
    made = {name: program for name in ("hops-linux-amd64", "hops-linux-arm64", "hops-darwin-amd64", "hops-darwin-arm64")}
    lines = [hashlib.sha256(body).hexdigest() + "  " + name + "\n" for name, body in made.items()]
    if kind == "star":  # as sha256sum -b writes it
        lines = [line.replace("  ", " *") for line in lines]
    if kind == "no-entry":
        lines = [line for line in lines if "linux-amd64" not in line]
    if kind == "damaged":
        for name in ("hops-linux-amd64", "hops-darwin-arm64"):
            made[name] += b"# changed\n"
    made["SHA256SUMS"] = "".join(lines).encode()
    if kind == "sign-in-page":
        made = {name: b"<html>Sign in to this network</html>\n" for name in made}
    return made


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.0"
    secure = False

    def log_message(self, *args):
        pass

    def on_to(self, address):
        self.send_response(302)
        self.send_header("Location", address)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def error(self, code):
        body = b"an error page\n"
        self.send_response(code)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        with open(os.path.join(folder, "requests"), "a") as log:
            log.write(("https" if self.secure else "http") + " " + self.path + "\n")
        if self.secure and self.path.startswith(RELEASE):
            kind = "good"
            if os.path.exists(os.path.join(folder, "github")):
                with open(os.path.join(folder, "github")) as f:
                    kind = f.read().strip()
            m = re.fullmatch(r"(?:latest/download|download/v([^/]+))/([^/]+)", self.path[len(RELEASE):])
            if not m or kind == "404":
                return self.error(404)
            if kind == "to-http":
                return self.on_to("http://127.0.0.1:8099/good/" + m[2])
            return self.on_to("/assets/%s@%s/%s" % (kind, m[1] or "3.2.0", m[2]))
        m = re.fullmatch(r"(?:/assets)?/([a-z0-9-]+)(?:@([^/]+))?/(.+)", self.path)
        if not m:
            return self.error(404)
        self.serve(m[1], m[2] or "3.2.0", m[3])

    def serve(self, kind, version, name):
        if kind.isdigit():
            return self.error(int(kind))
        if kind == "round":
            return self.on_to(self.path)
        if kind == "sent-on":  # a path without its host
            return self.on_to("/good/" + name)
        body = files(kind, version).get(name)
        if kind == "no-program" and name != "SHA256SUMS":
            body = None
        if body is None:
            return self.error(404)
        program = name != "SHA256SUMS"
        if kind == "empty" and program:
            body = b""
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if kind in ("halfway", "stuck", "slow") and program:
            self.wfile.write(body[: len(body) // 2])
            self.wfile.flush()
            if kind == "stuck":
                time.sleep(600)
            if kind == "halfway":
                return
            time.sleep(3)
            body = body[len(body) // 2:]
        self.wfile.write(body)


class Secure(Handler):
    secure = True


class Server(http.server.ThreadingHTTPServer):
    daemon_threads = True

    def handle_error(self, request, client_address):
        pass  # a client that went away, which some tests do


plain = Server(("127.0.0.1", 8099), Handler)
safe = Server(("127.0.0.1", 443), Secure)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(os.path.join(folder, "cert.pem"), os.path.join(folder, "key.pem"))
safe.socket = context.wrap_socket(safe.socket, server_side=True)
threading.Thread(target=safe.serve_forever, daemon=True).start()
open(os.path.join(folder, "ready"), "w").close()
plain.serve_forever()
