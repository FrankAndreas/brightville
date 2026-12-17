# Plan: Brightville's backend in Go (branch `feat/go-backend`)

Design: `docs/superpowers/specs/2026-12-17-go-backend-design.md`. Each task gets a brief file and a report file in the scratchpad, goes to `go-porter`, and ends in one commit. The plan itself is committed to `docs/superpowers/plans/2026-12-17-go-backend.md`.

## Task 1: Skeleton and logins
- Copy `scripts/go-dev.sh` from family-hub (`GO_DIR=backend-go`). Create `backend-go/` from family-inventory's layout: `cmd/`, `internal/`, sqlc, `go.mod`, plus a Dockerfile and dev.Dockerfile.
- Config from the same environment variables. Read the SQLite path from `DATABASE_URL`, which is relative to the working directory, as in Python.
- Database: Python's numbered migration steps, WAL, and a refusal of any newer `user_version`. Embed `time/tzdata`.
- `/health`. The `ALLOWED_HOSTS` check, the `home_only` refusal (Cf-Connecting-Ip), and at most 2 painting uploads at once.
- Logins: the hub client v0.2.0, `/api/me`, local mode with `/api/local/choose`.
- Port the tests: `test_db`, `test_login`, `test_local`, `test_security_headers` (the backend parts), `test_parents` (the access rules).
- CI: a `backend-go` job (vet and tests in Docker) and the `backend-go` image in the image matrix.
- Then: a `migration-reviewer` run on this task (logins and data).

## Task 2: Town and player
- `/api/state`, visits, free visits, stickers, sticker seen, logbook, plays, playtime, players, player diary.
- Wardrobe, look, worn, shop buy, room, room placed, Möbel buy (the one-purchase-a-day rule across both shops).
- Port `test_game`, `test_stickers`, `test_logbook`, `test_cooldown`, `test_level`, `test_wardrobe`, `test_outfit_rules`, `test_room`, `test_furniture_rules`.

## Task 3: Paintings and films
- Paintings: list, keep (data URL, magic bytes, 6 MB/300 KB limits, 413/422 codes), image/thumb, delete, newest 30 kept.
- Films: list, add, delete.
- Port `test_paintings` and `test_films`, including the test for two uploads at once.

## Task 4: Lessons
- Writing, school, vocab (lists CRUD), listen, speak, grammar, reading and dates: the child routes and the parent `/api/players/{id}/…` routes.
- Port `test_writing`, `test_school`, `test_vocab`, `test_listen`, `test_speak`, `test_grammar`, `test_reading`, `test_dates`.

## Task 5: Proof and switch
- `migration-verifier`: test parity, the contract check with data swap (both ways), the API-type comparison, and memory at rest and during uploads. The tools come from the commits the skill names.
- The compose healthcheck becomes a line that works for both images. Add `GOMEMLIMIT=64MiB`. `mem_limit` stays at 192m until the NAS trial.
- `nas-update.sh` and `test-nas-update.sh` are adapted from family-hub, so backup and restore work without Python in the container.
- `docs/deploy-nas.md`: a "Trying the Go backend" checklist (the six NAS steps and the way back).

## Finish
- One `migration-reviewer` run on the whole branch, then fixes. Push and open the PR "feat: Go backend (drop-in for the Python one)".
- After that it's yours: merging, making the package public, the NAS switch, and later deleting Python.
