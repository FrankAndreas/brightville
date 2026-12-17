#!/usr/bin/env bash
# The schema of a fresh database from each backend, dumped the same way and compared: every sqlite_master row as stored
# (type, name, table, the CREATE text byte for byte), user_version, the journal mode, the settings rows, and the AUTOINCREMENT
# counters. The Python backend makes its database in db.connect(), the Go backend (its runtime image) in db.Setup.
#   scripts/dump-schema.sh [<folder to keep the two dumps in>]
# PYTHON: the Python with the backend's packages (default venv/bin/python); GO_IMAGE: an image of backend-go to use instead of
# building one. The Go container is in a network of its own that leads nowhere; it and the image built here are removed.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
python="$(realpath -s "${PYTHON:-$root/venv/bin/python}")"
name="bv-schema-$$"
tmp="$(mktemp -d)"
built=""
cleanup() {
    docker rm -f "$name" >/dev/null 2>&1 || true
    docker network rm "$name" >/dev/null 2>&1 || true
    if [ -n "$built" ]; then docker rmi "$built" >/dev/null 2>&1 || true; fi
    rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
if [ -z "${GO_IMAGE:-}" ]; then
    built="brightville-backend-go:$name"
    docker build -q -f "$root/backend-go/Dockerfile" -t "$built" "$root" >/dev/null
fi
image="${GO_IMAGE:-$built}"
mkdir "$tmp/python" "$tmp/go"

# Python: opens (and so makes) the database, in local mode
(cd "$root/backend" && env -i PATH="$PATH" PYTHONDONTWRITEBYTECODE=1 LOCAL_MODE=1 DATABASE_URL="sqlite:///$tmp/python/brightville.db" \
    "$python" -c "from app import db, main; main.check_mode(); db.connect().close()")

# Go: starts, makes the database, and is stopped
docker network create --internal "$name" >/dev/null
docker run -d --name "$name" --network "$name" --user "$(id -u):$(id -g)" -v "$tmp:$tmp" -e LOCAL_MODE=1 \
    -e DATABASE_URL="sqlite:///$tmp/go/brightville.db" "$image" >/dev/null
address="$(docker inspect -f "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}" "$name")"
for _ in $(seq 1 60); do
    if curl -fsS -o /dev/null --noproxy '*' "http://$address:8000/health" 2>/dev/null; then break; fi
    sleep 0.5
done
docker stop "$name" >/dev/null

dump() {  # <database>
    "$python" -I - "$1" <<'PY'
import sqlite3
import sys

c = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True)
for row in c.execute("SELECT type, name, tbl_name, sql FROM sqlite_master WHERE name NOT LIKE 'sqlite\\_%' ESCAPE '\\' ORDER BY type, name"):
    print("|".join(str(x) for x in row))
    print("--")
print("user_version", c.execute("PRAGMA user_version").fetchone()[0])
print("journal_mode", c.execute("PRAGMA journal_mode").fetchone()[0])
print("settings", c.execute("SELECT key, value FROM settings ORDER BY key").fetchall())
print("sqlite_sequence", c.execute("SELECT name, seq FROM sqlite_sequence ORDER BY name").fetchall())
print("tables", c.execute("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'").fetchone()[0],
      "indexes", c.execute("SELECT COUNT(*) FROM sqlite_master WHERE type = 'index'").fetchone()[0])
PY
}
dump "$tmp/python/brightville.db" >"$tmp/python.txt"
dump "$tmp/go/brightville.db" >"$tmp/go.txt"
if [ -n "${1:-}" ]; then mkdir -p "$1" && cp "$tmp/python.txt" "$tmp/go.txt" "$1"; fi
if diff -u --label python --label go "$tmp/python.txt" "$tmp/go.txt"; then
    echo "schema identical: $(tail -1 "$tmp/python.txt"), $(grep -c '^--$' "$tmp/python.txt") objects, $(grep '^user_version' "$tmp/python.txt")"
else
    echo "the schemas differ (see above)" >&2
    exit 1
fi
