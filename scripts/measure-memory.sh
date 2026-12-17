#!/usr/bin/env bash
# The memory both backends use, measured the same way: each in its runtime image, in local mode on fresh data, with the
# container limit compose sets (192m), at rest, after a stretch of typical use (a child's day: visits, shops, lessons), and
# during two painting uploads of 6 MiB at the same time (the most work the backend does), three rounds of them. From
# /proc/<pid>/status of the container's one process (swap counts, so a process pushed out to swap doesn't look small), and
# the cgroup's own peak when the host lets it be read. The Go backend runs with GOMEMLIMIT=64MiB, as compose sets it.
#   scripts/measure-memory.sh
# PYTHON: the Python that drives the requests (default venv/bin/python); PYTHON_IMAGE, GO_IMAGE: images of backend/ and
# backend-go/ to use instead of building them. The containers are in a network of their own that leads nowhere; they, it and
# the images built here are removed at the end. The paintings are invented (random bytes behind a PNG's first bytes).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
python="$(realpath -s "${PYTHON:-$root/venv/bin/python}")"
name="bv-memory-$$"
tmp="$(mktemp -d)"
built=()
cleanup() {
    docker rm -f "$name" >/dev/null 2>&1 || true
    docker network rm "$name" >/dev/null 2>&1 || true
    if [ ${#built[@]} -gt 0 ]; then docker rmi "${built[@]}" >/dev/null 2>&1 || true; fi
    rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ -z "${PYTHON_IMAGE:-}" ] && [ -z "${ONLY_GO:-}" ]; then
    PYTHON_IMAGE="brightville-backend:$name"
    built+=("$PYTHON_IMAGE")
    docker build -q -f "$root/backend/Dockerfile" -t "$PYTHON_IMAGE" "$root" >/dev/null
fi
if [ -z "${GO_IMAGE:-}" ]; then
    GO_IMAGE="brightville-backend-go:$name"
    built+=("$GO_IMAGE")
    docker build -q -f "$root/backend-go/Dockerfile" -t "$GO_IMAGE" "$root" >/dev/null
fi
docker network create --internal "$name" >/dev/null

memory() {  # <when>
    awk -v when="$1" '
        /^VmHWM:/ { peak = $2 } /^VmRSS:/ { rss = $2 } /^RssAnon:/ { anon = $2 } /^VmSwap:/ { swap = $2 }
        END { printf "  %-26s %6.1f MiB in all, %6.1f MiB its own (not mapped files), %6.1f MiB at most so far\n",
              when, (rss + swap) / 1024, (anon + swap) / 1024, peak / 1024 }' "/proc/$pid/status"
}

cgroup_peak() {
    local file
    file="$(ls /sys/fs/cgroup/system.slice/docker-"$(docker inspect -f '{{.Id}}' "$name")".scope/memory.peak 2>/dev/null || true)"
    if [ -n "$file" ] && [ -r "$file" ]; then
        awk '{ printf "  cgroup peak (with page cache) %6.1f MiB of the 192 MiB limit\n", $1 / 1048576 }' "$file"
    fi
}

measure() {  # <title> <image> <option>...
    local title="$1" image="$2" address
    shift 2
    mkdir "$tmp/data"
    # The limit is compose's (mem_limit: 192m); swap off, so the limit is the whole memory
    docker run -d --name "$name" --network "$name" --user "$(id -u):$(id -g)" --memory 192m --memory-swap 192m \
        -v "$tmp/data:/srv/backend/data" -e DATABASE_URL=sqlite:///./data/brightville.db -e TZ=Europe/Zurich \
        -e LOCAL_MODE=1 -e "LOCAL_PEOPLE=Papa:PARENT,Mia:CHILD,Ben:CHILD" "$@" "$image" >/dev/null
    address="$(docker inspect -f "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}" "$name")"
    pid="$(docker inspect -f '{{.State.Pid}}' "$name")"
    for _ in $(seq 60); do
        if curl -fsS -o /dev/null --noproxy '*' "$address:8000/health" 2>/dev/null || curl -fsS -o /dev/null --noproxy '*' "http://$address:8000/health" 2>/dev/null; then break; fi
        sleep 0.5
    done
    echo "$title"
    sleep 10
    memory "at rest"
    "$python" -I "$tmp/load.py" use "$address"
    memory "after typical use"
    "$python" -I "$tmp/load.py" uploads "$address" 3 | sed 's/^/  /'
    memory "after 3 x 2 uploads"
    cgroup_peak
    sleep 30
    memory "30 s later"
    if [ -n "${SMAPS:-}" ]; then grep -E "^(Rss|Anonymous|Pss)" "/proc/$pid/smaps_rollup" | sed 's/^/  /'; fi
    if [ -n "${GO_LOGS:-}" ]; then docker logs "$name" 2>&1 | tail -n "$GO_LOGS" | sed "s/^/  log: /"; fi
    if [ "$(docker inspect -f '{{.State.OOMKilled}}' "$name")" != false ]; then echo "  OOM KILLED" >&2; fi
    docker rm -f "$name" >/dev/null
    rm -rf "$tmp/data"
}

cat >"$tmp/load.py" <<'PY'
import base64
import http.client
import json
import os
import sys
import threading
import time

mode, address = sys.argv[1], sys.argv[2]
host = address.split(":")[0]


def call(method, path, body=None, who=2):
    connection = http.client.HTTPConnection(host, 8000, timeout=120)
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Cookie": f"bv_person={who}", "X-Requested-With": "brightville"}
    if data is not None:
        headers["Content-Type"] = "application/json"
    connection.request(method, path, data, headers)
    response = connection.getresponse()
    out = response.read()
    connection.close()
    return response.status, out


def use():
    """A child's day, and a parent's look."""
    for who in (1, 2, 3):
        call("GET", "/api/me", who=who)
        call("GET", "/api/state", who=who)
    call("PUT", "/api/players/2", {"daily_goal": 2, "play_minutes": None, "stars": 200}, who=1)
    for i in range(6):
        call("POST", "/api/visits", {"building": "farblabor", "stars": 1, "key": f"v{i}"})
        time.sleep(1.1)
    for path in ("/api/stickers", "/api/wardrobe", "/api/room", "/api/writing", "/api/school", "/api/films", "/api/paintings",
                 "/api/logbook?days=7", "/api/vocab", "/api/listen", "/api/speak", "/api/grammar", "/api/reading", "/api/dates"):
        call("GET", path)
    call("PUT", "/api/look", {"look": {"body": "#ff9a3c", "hair": "spiky", "hairColor": "#222222", "glasses": "none"}})
    call("POST", "/api/shop/buy", {"item": "kappe", "key": "b1"})
    call("POST", "/api/plays", {"building": "arcade", "key": "p1"})
    call("POST", "/api/school/results", {"key": "s1", "zaehlen": {"step": 1, "results": [True] * 6}})
    call("POST", "/api/writing/writes", {"writes": []})
    call("GET", "/api/players", who=1)
    call("GET", "/api/players/2/diary", who=1)
    for i in range(20):
        call("PUT", f"/api/paintings/small{i}", {"image": "data:image/png;base64," + base64.b64encode(b"\x89PNG\r\n\x1a\n" + os.urandom(2000)).decode(),
                                                    "thumb": "data:image/png;base64," + base64.b64encode(b"\x89PNG\r\n\x1a\n" + os.urandom(500)).decode()})
    for i in range(10):
        call("GET", f"/api/paintings/small{i}/image")
    print("  typical use done")


def uploads(rounds):
    image = "data:image/png;base64," + base64.b64encode(b"\x89PNG\r\n\x1a\n" + os.urandom(6 * 1024 * 1024 - 8)).decode()
    thumb = "data:image/png;base64," + base64.b64encode(b"\x89PNG\r\n\x1a\n" + os.urandom(1000)).decode()
    statuses = []
    for round_ in range(rounds):
        began = time.time()
        threads = [threading.Thread(target=lambda n=n: statuses.append(call("PUT", f"/api/paintings/big{round_}{n}", {"image": image, "thumb": thumb}, who=3 if n else 2)[0]))
                   for n in range(2)]
        for t in threads:
            t.start()
        for t in threads:
            t.join()
        print(f"round {round_ + 1}: two 6 MiB paintings at once in {time.time() - began:.2f} s")
    print(f"statuses {statuses}")
    if any(s != 200 for s in statuses):
        sys.exit("an upload was refused")


if mode == "use":
    use()
else:
    uploads(int(sys.argv[3]))
PY

if [ -z "${ONLY_GO:-}" ]; then measure "Python (uvicorn), limit 192m" "$PYTHON_IMAGE"; fi
# GO_ENV: more environment for the Go container, e.g. "MALLOC_ARENA_MAX=2" (several: separated by spaces)
go_options=(-e GOMEMLIMIT=64MiB)
for setting in ${GO_ENV:-}; do go_options+=(-e "$setting"); done
measure "Go, GOMEMLIMIT=64MiB, limit 192m ${GO_ENV:-}" "$GO_IMAGE" "${go_options[@]}"
