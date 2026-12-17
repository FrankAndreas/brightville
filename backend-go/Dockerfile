# Built from the repository root, like backend/Dockerfile (CI's image matrix builds every image with context "."):
#   docker build -f backend-go/Dockerfile .
# Stage 1: build the binary (cgo, for SQLite)
FROM golang:1.27.5-trixie AS build

WORKDIR /src
COPY backend-go/go.mod backend-go/go.sum ./
RUN go mod download
COPY backend-go/ .
RUN CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o /brightville ./cmd/brightville

# Stage 2: the binary on a small glibc base (the SQLite driver is cgo); ca-certificates for a hub behind https
FROM debian:trixie-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/*

# Non-root user (999:999), and the database folder mounted as a volume, where Python's image has it too: DATABASE_URL's
# ./data resolves from the working directory.
# Compose can run the container as another user instead (PUID/PGID, see docs/deploy-nas.md).
RUN groupadd -r -g 999 appgroup && useradd -r -u 999 -g appgroup appuser && \
    mkdir -p /srv/backend/data && chown appuser:appgroup /srv/backend/data

COPY --from=build /brightville /usr/local/bin/brightville
# The files the game's page and the backend both read, next to the working directory as in Python's image (../shared)
COPY shared /srv/shared

WORKDIR /srv/backend
USER appuser

# glibc opens an arena per thread and keeps what a large upload used there; two are enough for one SQLite connection
# (memory after two 6 MiB paintings: 43 MiB with trimming alone, 20 MiB with this)
ENV MALLOC_ARENA_MAX=2

EXPOSE 8000

# No HEALTHCHECK here: compose decides ("brightville healthcheck" answers it, over HTTP, without Python)
ENTRYPOINT ["brightville"]
CMD ["serve"]
