#!/bin/bash
# The whole game on this machine: the server on :8000 (its database in backend/data) and Vite on :5173, which
# forwards /api to it. The server runs in the Go dev container (scripts/go-dev.sh; nothing is installed on the host)
# and is published on 127.0.0.1 only: restart it after a change to the Go code. Without HUB_URL there is no family
# login: the page asks who plays (LOCAL_PEOPLE, default "Kind:CHILD,Eltern:PARENT"). With HUB_URL (and
# HUB_PUBLIC_URL) set, the family hub's login is used instead; a hub on this machine is reached as
# http://host.docker.internal:<port>.
#
#   npm run dev                                   # no hub
#   LOCAL_PEOPLE="Mia:CHILD,Ben:CHILD,Papa:PARENT" npm run dev
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
# Without a hub the server lets nobody in unless asked to: here that is the point
[ -z "${HUB_URL:-}" ] && export LOCAL_MODE=1
export DATA_DIR="${DATA_DIR:-./data}"    # in the container's working directory, backend/
name=brightville-dev-backend
args="--init --name $name -p 127.0.0.1:8000:8000 --add-host host.docker.internal:host-gateway"
for var in LOCAL_MODE LOCAL_PEOPLE HUB_URL HUB_PUBLIC_URL HUB_APP_KEY ALLOWED_HOSTS DATA_DIR TZ; do
    args+=" -e $var"
done
GO_DEV_ARGS="$args" scripts/go-dev.sh go run ./cmd/brightville serve &
server=$!
trap 'docker stop "$name" >/dev/null 2>&1 || true; kill $server 2>/dev/null || true' EXIT INT TERM
npx vite "$@"
