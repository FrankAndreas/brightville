#!/usr/bin/env bash
# The contract check of the Go backend: starts the Python backend (the reference) and the Go backend (its runtime image) on
# fresh data, runs the same API session against both and compares the answers (scripts/contract_session.py says how and
# what not). Then it swaps the folders: each backend goes on with the other's data. Then the hub's login (a stand-in for the
# hub), a start with nothing set up, and the bodies Pydantic coerces. Last: every route and every refusal was met by both.
#   scripts/contract-check.sh
# PYTHON: the Python with the backend's packages (default venv/bin/python); GO_IMAGE: an image of backend-go to use instead
# of building one; KEEP: a folder to keep both backends' logs in.
#
# Nothing goes to another server: the Go backend's container is in a network of its own that leads nowhere but to this
# machine (the stand-in hub), and has no published port. Everything is in a temporary folder, removed at the end with the
# container, the network and the image: backend/data is never touched. Ports 8120 and 8121 must be free.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
python="$(realpath -s "${PYTHON:-$root/venv/bin/python}")"
py_port=8120 hub_port=8121
# Names of this run alone, so the cleanup never takes another run's
container="bv-contract-$$"
built=""

for port in $py_port $hub_port; do
    if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
        echo "port $port is taken" >&2
        exit 1
    fi
done
stop() {  # a process started here, until it has ended
    [ -n "$1" ] || return 0
    kill "$1" 2>/dev/null || true
    wait "$1" 2>/dev/null || true
}
tmp="" python_pid=""
cleanup() {
    docker rm -f "$container" >/dev/null 2>&1 || true
    stop "$python_pid"
    docker network rm "$container" >/dev/null 2>&1 || true
    if [ -n "$built" ]; then docker rmi "$built" >/dev/null 2>&1 || true; fi
    if [ -n "$tmp" ]; then
        if [ -n "${KEEP:-}" ]; then mkdir -p "$KEEP" && cp "$tmp"/*.log "$tmp"/state/*.tsv "$tmp"/state/*.json "$KEEP" || true; fi
        rm -rf "$tmp"
    fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [ -z "${GO_IMAGE:-}" ]; then
    built="brightville-backend-go:$container"
    docker build -q -f "$root/backend-go/Dockerfile" -t "$built" "$root" >/dev/null
fi
image="${GO_IMAGE:-$built}"
docker network create --internal "$container" >/dev/null
gateway="$(docker network inspect -f '{{(index .IPAM.Config 0).Gateway}}' "$container")"
tmp="$(mktemp -d)"
state="$tmp/state"
mkdir -p "$state" "$tmp"/data-{python,go,hub-python,hub-go,bare-python,bare-go,strict-python,strict-go,people-python,people-go,people2-python,people2-go}

answers() { curl -fsS -o /dev/null --noproxy "*" -H "Host: localhost" "$@" 2>/dev/null; }
wait_for() {
    local _
    for _ in $(seq 1 120); do
        if answers "$@"; then return 0; fi
        sleep 0.5
    done
    echo "no answer: $*" >&2
    tail -n 30 "$tmp"/*.log >&2 || true
    docker logs --tail 30 "$container" >&2 || true
    return 1
}

# Both backends with the same settings: start_backends <Python's data folder> <Go's> <setting>...
start_backends() {
    python_data="$1" go_data="$2"
    shift 2
    (cd "$root/backend" && exec env -i PATH="$PATH" PYTHONDONTWRITEBYTECODE=1 TZ=Europe/Zurich "$@" \
        DATABASE_URL="sqlite:///$python_data/brightville.db" \
        "$python" -m uvicorn app.main:app --port "$py_port" >>"$tmp/python.log" 2>&1) &
    python_pid=$!
    local setting options=()
    for setting in TZ=Europe/Zurich "$@"; do options+=(-e "$setting"); done
    # GOMEMLIMIT as in compose
    docker run -d --name "$container" --network "$container" --user "$(id -u):$(id -g)" -v "$tmp:$tmp" "${options[@]}" \
        -e DATABASE_URL="sqlite:///$go_data/brightville.db" -e GOMEMLIMIT=64MiB "$image" >/dev/null
    go_address="$(docker inspect -f "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}" "$container")"
    wait_for "http://127.0.0.1:$py_port/health"
    wait_for "http://$go_address:8000/health"
}

stop_backends() {
    stop "$python_pid"
    python_pid=""
    docker stop "$container" >/dev/null
    docker logs "$container" >>"$tmp/go.log" 2>&1
    docker rm "$container" >/dev/null
}

status=0
session() {  # one mode; differences are kept for the end, anything else ends the check
    local code=0
    "$python" "$root/scripts/contract_session.py" "$1" --state "$state" \
        --python "127.0.0.1:$py_port:$python_data" --go "$go_address:8000:$go_data" "${@:2}" || code=$?
    case "$code" in
        0) ;;
        3) status=1 ;;
        *) tail -n 30 "$tmp"/*.log >&2; docker logs --tail 30 "$container" >&2; exit 1 ;;
    esac
}

local_mode=(LOCAL_MODE=1 "LOCAL_PEOPLE=Papa:PARENT,Mia:CHILD,Ben:CHILD,Oma:PARENT,Zoe:CHILD,anna:CHILD,émile:CHILD" ALLOWED_HOSTS=brightville.local.example.org)

echo "== The same session against both (LOCAL_MODE)"
start_backends "$tmp/data-python" "$tmp/data-go" "${local_mode[@]}"
session session
stop_backends

echo "== Swapped: each goes on with the other's data"
start_backends "$tmp/data-go" "$tmp/data-python" "${local_mode[@]}"
session swapped
stop_backends

echo "== A database made without the hub, started with the hub: both must refuse"
# The data folders are the swapped ones now: each has been written by both
for side in python go; do
    case "$side" in
        python)
            code=0
            (cd "$root/backend" && env -i PATH="$PATH" TZ=Europe/Zurich HUB_URL="http://$gateway:$hub_port" \
                DATABASE_URL="sqlite:///$tmp/data-python/brightville.db" \
                timeout 20 "$python" -m uvicorn app.main:app --port "$py_port" >"$tmp/refuse-python.log" 2>&1) || code=$?
            ;;
        go)
            code=0
            docker run --rm --name "$container" --network "$container" --user "$(id -u):$(id -g)" -v "$tmp:$tmp" \
                -e TZ=Europe/Zurich -e HUB_URL="http://$gateway:$hub_port" -e DATABASE_URL="sqlite:///$tmp/data-go/brightville.db" \
                "$image" >"$tmp/refuse-go.log" 2>&1 || code=$?
            ;;
    esac
    echo "  $side: exit status $code; the log says: $(grep -ioE 'made [a-z ]+ and this start is[^.]*|was made in the other mode[^"]*' "$tmp/refuse-$side.log" | head -1)"
    if [ "$code" = 0 ]; then echo "  $side started on a database of the other mode" >&2; status=1; fi
done

echo "== The hub's login, with a stand-in for the hub"
start_backends "$tmp/data-hub-python" "$tmp/data-hub-go" "HUB_URL=http://$gateway:$hub_port" HUB_PUBLIC_URL=https://home.local.example.org \
    ALLOWED_HOSTS=brightville.local.example.org
session hub --hub "$gateway:$hub_port"
stop_backends

echo "== LOCAL_PEOPLE read as it is, a wildcard in ALLOWED_HOSTS"
start_backends "$tmp/data-people-python" "$tmp/data-people-go" LOCAL_MODE=1 "LOCAL_PEOPLE= Papa : parent ,:CHILD,Bob:ALIEN,Kid,Zoe:Child,  ,Ann:CHILD:x,Éva:PARENT,a,b:PARENT,c:CHILD,d:CHILD,e:CHILD,f:CHILD,Ünal:child" \
    "ALLOWED_HOSTS=*.example.org, exact.example.com , ,Mixed.Case.Org"
session people
stop_backends
echo "== LOCAL_PEOPLE empty (as compose passes it), ALLOWED_HOSTS=*"
start_backends "$tmp/data-people2-python" "$tmp/data-people2-go" LOCAL_MODE=1 LOCAL_PEOPLE= "ALLOWED_HOSTS=*"
session people
stop_backends

echo "== Nothing set up (neither HUB_URL nor LOCAL_MODE)"
start_backends "$tmp/data-bare-python" "$tmp/data-bare-go" ALLOWED_HOSTS=
session bare
stop_backends

echo "== What Pydantic coerces and Huma refuses"
start_backends "$tmp/data-strict-python" "$tmp/data-strict-go" "${local_mode[@]}"
session strict
stop_backends

echo "== Every route and every refusal met by both"
"$python" "$root/scripts/contract_session.py" coverage --state "$state" || status=1

echo "== The logs"
echo "The Go backend's warnings and errors (each once):"
grep -E ' (WARN|ERROR) |level=(WARN|ERROR)' "$tmp/go.log" | sed -E 's/^[0-9/ T:.+-]+//; s/^time=[^ ]+ //' | sort | uniq -c | sed 's/^/  /' | cut -c1-220

if [ "$status" = 0 ]; then echo "contract ok"; else echo "contract check failed" >&2; fi
exit "$status"
