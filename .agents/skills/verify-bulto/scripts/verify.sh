#!/usr/bin/env bash
# Drive a disposable Bulto instance for verification.
# Usage: verify.sh <build|up|doctor|login|http|db|down|list> [args]
# See ../SKILL.md for the full recipe.
set -euo pipefail

REPO=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
CACHE=${XDG_CACHE_HOME:-$HOME/.cache}
# On disk: /tmp is RAM on the dev box, with a quota that linking has run into.
ROOT=${VERIFY_ROOT:-$CACHE/verify-bulto}
RUN_ID=${RUN_ID:-}
BIN_DIR="$ROOT/bin/$(printf '%s' "$REPO" | md5sum | cut -c1-12)"
BIN="$BIN_DIR/bulto"

die() { echo "verify: $*" >&2; exit 1; }

run_dir() {
    [ -n "$RUN_ID" ] || die "set RUN_ID (the id 'up' printed)"
    echo "$ROOT/runs/$RUN_ID"
}

load() {
    local d; d=$(run_dir)
    [ -f "$d/env" ] || die "no instance for RUN_ID=$RUN_ID (looked in $d)"
    # shellcheck disable=SC1091
    source "$d/env"
}

# Run a Go or Vite build without overlapping other agents' builds: the host has
# 7.7 GB RAM. Waiting on a lock, not on process names, because a name also
# matches the shell that called this script, which then waits for itself.
heavy() {
    local gate=$CACHE/bulto-heavy
    if [ -n "$(find "/proc/$$/fd" -lname "$gate.*" 2>/dev/null)" ]; then
        "$@" # the caller already runs under the gate and holds a slot
    elif [ -x "$gate" ]; then
        "$gate" "$@"
    else
        flock "$ROOT/build.lock" "$@"
    fi
}

# Everything `npm run build` reads, tracked or not.
frontend_state() {
    git ls-files -co --exclude-standard -z -- resources public database/seeders/demoimages \
        package-lock.json vite.config.ts tsconfig.json | sort -z | xargs -0 sha1sum 2>&1 | sha1sum
}

cmd_build() {
    cd "$REPO"
    mkdir -p "$BIN_DIR" "$ROOT/tmp"
    # The CGo linker ignores GOTMPDIR and writes to TMPDIR.
    export TMPDIR="$ROOT/tmp"
    [ -d node_modules ] || npm ci --no-audit --no-fund
    local state; state=$(frontend_state)
    if [ -f public/build/.vite/manifest.json ] && [ "$(cat public/build/.verify-state 2>/dev/null)" = "$state" ]; then
        echo "frontend unchanged, keeping public/build"
    else
        heavy npm run build >/dev/null
        echo "$state" > public/build/.verify-state
    fi
    # Without -trimpath the cache key includes this checkout's path, and every
    # new worktree compiles the whole app again.
    heavy go build -trimpath -o "$BIN" .
    git rev-parse HEAD > "$BIN_DIR/rev"
    git status --porcelain --untracked-files=no | md5sum | cut -c1-12 > "$BIN_DIR/dirty"
    echo "built $BIN at $(cat "$BIN_DIR/rev")"
}

seeded() {
    python3 - "$RUN_DIR/db.sqlite" <<'PY' 2>/dev/null
import sys, sqlite3
c = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True)
u = c.execute("select count(*) from users where email='admin@bulto.test'").fetchone()[0]
l = c.execute("select count(*) from catalog_links where token='demo-1-13a04e51'").fetchone()[0]
sys.exit(0 if u == 1 and l == 1 else 1)
PY
}

free_port() {
    python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])'
}

cmd_up() {
    [ -x "$BIN" ] || die "no binary at $BIN; run '$0 build' first"
    [ -f "$REPO/public/build/.vite/manifest.json" ] || die "no Vite manifest; run '$0 build' first"
    local id=${RUN_ID:-$(date +%Y%m%d-%H%M%S)-$$}
    local port=${1:-$(free_port)}
    local d="$ROOT/runs/$id" ev="${VERIFY_EVIDENCE:-$ROOT/evidence}/$id"
    [ ! -e "$d" ] || die "run dir $d already exists"
    mkdir -p "$d" "$ev"
    cat > "$d/env" <<EOF
export RUN_ID=$id
export RUN_DIR=$d
export EVIDENCE=$ev
export PORT=$port
export BASE=http://127.0.0.1:$port
export APP_NAME=Bulto
export APP_ENV=local
export APP_DEBUG=true
export APP_KEY=base64:$(head -c32 /dev/urandom | base64)
export APP_URL=http://127.0.0.1:$port
export SERVER_HOST=127.0.0.1
export SERVER_PORT=$port
export DATABASE_URL=sqlite:$d/db.sqlite
export SESSION_DRIVER=database
export CACHE_STORE=database
export QUEUE_CONNECTION=sync
export MAIL_MAILER=log
export SMS_SENDER=log
export LOG_CHANNEL=stderr
export INERTIA_SSR=false
EOF
    # shellcheck disable=SC1091
    source "$d/env"
    cd "$REPO"
    "$BIN" migrate:fresh --seed -n > "$d/seed.log" 2>&1 || { cat "$d/seed.log" >&2; die "migrate/seed failed"; }
    nohup "$BIN" serve > "$d/server.log" 2>&1 &
    echo $! > "$d/pid"
    local i
    for i in $(seq 1 60); do
        # Ready = health check passes, the login page renders, and the seed is in the DB.
        # (Probing /c/<token> would record a link_open event and skew analytics.)
        if [ "$(curl -s -o /dev/null -w '%{http_code}' "$BASE/up")" = 200 ] &&
            [ "$(curl -s -o /dev/null -w '%{http_code}' "$BASE/login")" = 200 ] && seeded; then
            echo "RUN_ID=$id"
            echo "BASE=$BASE"
            echo "EVIDENCE=$ev"
            return 0
        fi
        kill -0 "$(cat "$d/pid")" 2>/dev/null || { cat "$d/server.log" >&2; die "server exited"; }
        sleep 0.5
    done
    cat "$d/server.log" >&2
    die "server not ready after 30s"
}

cmd_doctor() {
    load
    local ok=1 pid; pid=$(cat "$RUN_DIR/pid")
    if kill -0 "$pid" 2>/dev/null; then echo "ok   process $pid alive"; else echo "FAIL process $pid not running"; ok=0; fi
    local owner; owner=$(ss -ltnpH "sport = :$PORT" 2>/dev/null | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2 || true)
    if [ "$owner" = "$pid" ]; then echo "ok   port $PORT owned by our pid"; else echo "FAIL port $PORT owner is '${owner:-nobody}', expected $pid"; ok=0; fi
    local code; code=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/up" || true)
    if [ "$code" = 200 ]; then echo "ok   GET /up 200"; else echo "FAIL GET /up -> $code"; ok=0; fi
    if seeded; then echo "ok   demo seed present (admin@bulto.test, link demo-1-13a04e51)"; else echo "FAIL demo seed missing"; ok=0; fi
    code=$(curl -s -o /dev/null -w '%{http_code}' "$BASE/login" || true)
    if [ "$code" = 200 ]; then echo "ok   GET /login 200"; else echo "FAIL GET /login -> $code"; ok=0; fi
    local built head; built=$(cat "$BIN_DIR/rev" 2>/dev/null || echo none); head=$(git -C "$REPO" rev-parse HEAD)
    local dirty_now; dirty_now=$(git -C "$REPO" status --porcelain --untracked-files=no | md5sum | cut -c1-12)
    if [ "$built" = "$head" ] && [ "$(cat "$BIN_DIR/dirty" 2>/dev/null)" = "$dirty_now" ]; then
        echo "ok   binary built from HEAD $head (same working-tree state)"
    else
        echo "WARN binary built from $built, tree is now $head (or edits since build): rerun build + up to test current code"
    fi
    if [ "$(cat "$REPO/public/build/.verify-state" 2>/dev/null)" != "$(cd "$REPO" && frontend_state)" ]; then
        echo "WARN frontend sources changed after the last Vite build: rerun build"
    fi
    echo "db   $RUN_DIR/db.sqlite"
    echo "log  $RUN_DIR/server.log"
    echo "evidence $EVIDENCE"
    [ "$ok" = 1 ]
}

# Current Inertia asset version: a stale X-Inertia-Version gets a 409 whose
# X-Inertia-Version header carries the real one.
inertia_version() {
    curl -s -o /dev/null -D - -H 'X-Inertia: true' -H 'X-Inertia-Version: probe' "$BASE/up" "$BASE/login" |
        tr -d '\r' | awk -F': ' 'tolower($1)=="x-inertia-version"{print $2; exit}'
}

xsrf() {
    python3 - "$RUN_DIR/cookies" <<'PY'
import sys, urllib.parse
tok = ""
for line in open(sys.argv[1]):
    parts = line.rstrip("\n").split("\t")
    if len(parts) == 7 and parts[5] == "XSRF-TOKEN":
        tok = urllib.parse.unquote(parts[6])
print(tok)
PY
}

# http METHOD PATH [JSON_BODY] [OUT_FILE]
# Sends an Inertia request with the run's cookie jar, CSRF header and version.
# Prints "HTTP <status> <final-url> [redirect-to]" to stderr and the body to stdout (or OUT_FILE).
cmd_http() {
    load
    local method=$1 path=$2 body=${3:-} out=${4:-/dev/stdout}
    [ -f "$RUN_DIR/cookies" ] || curl -s -c "$RUN_DIR/cookies" -o /dev/null "$BASE/login"
    local ver; ver=$(inertia_version)
    # POST relies on curl's default method so a 302/303 redirect is followed as GET,
    # like a browser; other verbs are forced with -X.
    local args=(-s -b "$RUN_DIR/cookies" -c "$RUN_DIR/cookies")
    [ "$method" = POST ] && [ -n "$body" ] || args+=(-X "$method")
    args+=(
        -H 'X-Inertia: true' -H "X-Inertia-Version: $ver" -H 'X-Requested-With: XMLHttpRequest'
        -H 'Accept: text/html, application/xhtml+xml' -H "X-XSRF-TOKEN: $(xsrf)"
        -w '%{http_code} %{url_effective} %{redirect_url}' -o "$RUN_DIR/last.body")
    # Follow redirects only for GET/POST; a forced PUT/DELETE would be replayed on the
    # redirect target, so for those the 303 and its Location are printed instead.
    case "$method" in GET | POST) args+=(-L) ;; esac
    [ -z "$body" ] || args+=(-H 'Content-Type: application/json' --data "$body")
    local meta; meta=$(curl "${args[@]}" "$BASE$path")
    echo "HTTP $meta" >&2
    cat "$RUN_DIR/last.body" > "$out"
}

cmd_login() {
    load
    local email=${1:-admin@bulto.test} pass=${2:-password}
    rm -f "$RUN_DIR/cookies"
    cmd_http POST /login "{\"email\":\"$email\",\"password\":\"$pass\",\"remember\":false}" /dev/null
    cmd_http GET /admin "" | python3 -c 'import sys,json;p=json.load(sys.stdin);print("page:",p["component"],"url:",p["url"],"user:",(p["props"]["auth"]["user"] or {}).get("email"))'
}

# db "SQL" -> rows as JSON lines (read-only connection).
cmd_db() {
    load
    python3 - "$RUN_DIR/db.sqlite" "$1" <<'PY'
import sys, sqlite3, json
c = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True)
c.row_factory = sqlite3.Row
for r in c.execute(sys.argv[2]):
    print(json.dumps(dict(r), ensure_ascii=False, default=str))
PY
}

cmd_down() {
    load
    local pid; pid=$(cat "$RUN_DIR/pid" 2>/dev/null || true)
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
        kill "$pid"
        for _ in $(seq 1 40); do kill -0 "$pid" 2>/dev/null || break; sleep 0.25; done
        kill -0 "$pid" 2>/dev/null && kill -9 "$pid"
    fi
    cp "$RUN_DIR/server.log" "$EVIDENCE/server.log" 2>/dev/null || true
    rm -rf "$RUN_DIR"
    echo "stopped $RUN_ID; evidence kept in $EVIDENCE"
    ls "$EVIDENCE"
}

cmd_list() {
    for d in "$ROOT"/runs/*/; do
        [ -f "$d/env" ] || continue
        local pid; pid=$(cat "$d/pid" 2>/dev/null || echo '?')
        local state=dead; kill -0 "$pid" 2>/dev/null && state=alive
        echo "$(basename "$d") pid=$pid $state $(grep -o 'BASE=.*' "$d/env")"
    done
}

sub=${1:-}; shift || true
case "$sub" in
    build) cmd_build "$@" ;;
    up) cmd_up "$@" ;;
    doctor) cmd_doctor ;;
    login) cmd_login "$@" ;;
    http) cmd_http "$@" ;;
    db) cmd_db "$@" ;;
    down) cmd_down ;;
    list) cmd_list ;;
    *) sed -n 2,4p "$0"; exit 2 ;;
esac
