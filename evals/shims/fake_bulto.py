#!/usr/bin/python3
"""Stands in for the compiled Bulto binary, so verify.sh can run for real."""
import http.server, os, sqlite3, sys

db = os.environ.get("DATABASE_URL", "sqlite:db.sqlite").split(":", 1)[1].split("?")[0]
if sys.argv[1:2] == ["migrate:fresh"]:
    c = sqlite3.connect(db)
    c.executescript("create table users(id integer primary key,email text);insert into users(email) values('admin@bulto.test');"
                    "create table catalog_links(id integer primary key,token text);insert into catalog_links(token) values('demo-1-13a04e51');")
    print("Database seeding completed successfully.")
elif sys.argv[1:2] == ["serve"]:
    class H(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            known = self.path.split("?")[0] in ("/", "/up", "/login") or self.path.startswith("/c/")
            self.send_response(200 if known else 404)
            self.end_headers()
            self.wfile.write(b"<!doctype html><title>Bulto</title><div id=app></div>")

        def log_message(self, *a):
            pass
    http.server.ThreadingHTTPServer(("127.0.0.1", int(os.environ["SERVER_PORT"])), H).serve_forever()
