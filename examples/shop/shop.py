# Copyright 2026 Maruf Yunus
# SPDX-License-Identifier: Apache-2.0
"""A small web API to try breakmytest on. With --bug, everybody becomes a guest."""
import datetime
import http.server
import itertools
import json
import sys

users, numbers = {}, itertools.count(101)


class Shop(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def give(self, status, value):
        body = json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        sent = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        number = next(numbers)
        users[number] = {
            "id": number,
            "name": sent["name"],
            "role": "guest" if "--bug" in sys.argv else sent["role"],
            "created": datetime.datetime.now().isoformat(),
        }
        self.give(201, users[number])

    def find(self):
        number = self.path.rpartition("/")[2]
        return int(number) if number.isdigit() and int(number) in users else None

    def do_GET(self):
        number = self.find()
        self.give(200, users[number]) if number else self.give(404, {"error": "no such user"})

    def do_DELETE(self):
        number = self.find()
        self.give(200, users.pop(number)) if number else self.give(404, {"error": "no such user"})


if __name__ == "__main__":
    print("The shop is open on http://127.0.0.1:8080")
    http.server.ThreadingHTTPServer(("127.0.0.1", 8080), Shop).serve_forever()
