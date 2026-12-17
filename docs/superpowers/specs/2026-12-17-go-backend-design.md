# Brightville's backend in Go — design

Date: 2026-12-17 · Size: **small** (go-migration skill)

## Why

The NAS has 1.75 GB RAM and swaps. The Python backend needs about 60 MB at rest, and its limit is 192 MB because of
painting uploads. In Go, the same work took 9–22 MiB for inventory and the hub. Brightville is the fourth app to move.

## Goals

- A **drop-in** Go backend in `backend-go/`. It keeps the same API (all 58 routes, same JSON values, same refusals with
  the same status and `detail.code`), the same database file and schema, and the same frontend. It reads the same
  environment variables (`DATABASE_URL`, `HUB_URL`, `HUB_PUBLIC_URL`, `HUB_APP_KEY`, `ALLOWED_HOSTS`, `LOCAL_MODE`,
  `LOCAL_PEOPLE`, `TZ`) and uses the same data folder.
- The way back stays open. Whatever Go writes (times, booleans, text) is byte-identical to what Python writes, so
  Python can take over the same database at any time.
- The NAS can switch Python ↔ Go with `scripts/nas-update.sh`, with backups and rollback working for both.

## Non-goals and anti-goals

- No new features and no API cleanups. The backend is frozen from this design until the NAS switch.
- No change to the frontend, nginx or the frontend image.
- Python is not deleted in this PR. That happens after the NAS has run Go and Andreas says so.
- A failure, even if it compiles: any change to stored values, any refusal Python gives that Go lets through, or
  touching real data.

## Constraints

- Tests use invented data only. Never the NAS database, `backend/data`, real keys or `.env` files.
- Go runs in Docker only (`scripts/go-dev.sh`, copied from family-hub with `GO_DIR=backend-go`). Nothing gets
  installed on the laptop. Check `df -h /home` before image builds and stop under 3 GB.
- No other repo starts Brightville's Python in its tests or CI (checked), so no PRs elsewhere.

## Approaches

1. **A Go port next to Python, switched by image (picked).** This is the proven path from three earlier moves: Huma
   on net/http, sqlc, mattn/go-sqlite3 and slog, with family-inventory's `backend/` as the blueprint.
2. *A rewrite with API cleanups.* Rejected: it breaks the drop-in and with it the way back. The frontend would change
   too.
3. *Tuning Python instead* (fewer workers, a smaller limit). Rejected: the earlier moves showed the gain is in the
   runtime, not the settings.

## How (decided)

- **Stack and layout:** as in family-inventory. The image is `ghcr.io/frankandreas/brightville/backend-go`, with a new
  CI job beside the Python one.
- **Database:** open the existing file and run the same numbered migration steps (`PRAGMA user_version`, WAL). A file
  with a newer version than Go knows is refused at start. Go creates a fresh database exactly as Python does: the
  same schema, checked with `dump-schema.sh`.
- **Logins:** the hub client from `github.com/frankandreas/family-hub/go@v0.2.0`. On top of it come Brightville's own
  rules:
  - local mode (`LOCAL_MODE=1`, `LOCAL_PEOPLE`, `/api/local/choose`);
  - the `ALLOWED_HOSTS` check (with `localhost`, `127.0.0.1` and `backend` always allowed);
  - the `home_only` refusal of any request with `Cf-Connecting-Ip`.

  Their refusal tests are ported too.
- **Paintings:** checked as now: PNG/JPEG data URL, magic bytes, 6 MB image and 300 KB thumbnail limits, newest 30
  kept, `Cache-Control: private, no-cache`. No image processing, so no libvips. At most **two** painting uploads are
  read at once and others wait their turn, as Python's semaphore does.
- **Day boundaries:** `TZ` (default Europe/Zurich), with the time zone database embedded (`time/tzdata`) because the
  image has none.
- **Tests:** each Python test file is ported 1:1 (`test_foo_bar` → `TestFooBar`, same assertions).
- **The switch:**
  - The compose healthcheck becomes a line that works for both images.
  - `GOMEMLIMIT=64MiB`.
  - `nas-update.sh` is adapted from family-hub's, because today's version runs Python inside the container for
    backup/restore. Its tests come with it.
  - `README_DOCKER`/`docs/deploy-nas.md` get a "Trying the Go backend" checklist.

## Tasks

1. Skeleton and logins: module, config, database open and migrations, health, the middleware above, Dockerfile, CI.
   → `migration-reviewer` run.
2. Town and player: state, visits, stickers, logbook, plays/playtime, players and diary, wardrobe, look, shop, room,
   furniture.
3. Paintings and films.
4. Lessons: writing, school, vocab, listen, speak, grammar, reading, dates (the child and parent routes).
5. Proof against Python (`migration-verifier`: test parity, contract check with data swap, API types, memory), then
   the switch files above.

Each task goes to the `go-porter` helper. One `migration-reviewer` run on the whole branch comes before the PR.

## Deliberate differences

These were found by the porters and the proof against Python (`scripts/contract-check.sh`), and accepted. None
affects what the page sends or what is stored. They are only about inputs the page never sends:

- A database from a newer version than Go knows is refused at start. A wrong `TZ` refuses the start as well, while
  Python failed only on the first request. Both mode refusals have the same text, but Go exits with status 1 where
  Python exits with 3.
- **Strict types:** numbers and booleans must be real JSON values. Pydantic also takes `"5"`, `5.0`, `1` or
  `"true"`. This is the same for path and query numbers (`2.0`, `+2`, Unicode digits), and for empty `days=` and
  `before=`, which Go ignores and Python refuses.
- **Odd bodies give 422 in Go**, where Python gives 500, 400 or 200: `NaN`, a UTF-8 BOM, non-UTF-8 bytes, numbers
  beyond int64. A lone surrogate escape is read rather than giving 500. A film link Python's urllib crashes on gives
  `not_youtube`.
- **Order of checks:** an unreadable body without a login gets 401 (Python: 422), and from a child on a parents'
  route gets 403 `parents_only`.
- **422 details:** Go's are worded differently and have no `input` field. The status and any `detail.code` are the
  same, except a school step beyond int64 (422 without `bad_step`).
- **Size and time:** a painting body over 12 MiB gets 413 (Python had no limit; nginx and the 6 MiB check stand
  before it). Reading a body is cut off after 2 minutes.
- **Edge cases:** `%2F` in a painting id gives 422 (Python: 405). A bad Host gives 400 with a different text. A
  `bv_person` cookie with a leading space isn't found. Answers over about 2 KB are chunked.
- **Data and settings:** a hub colour `""` is stored as NULL, because the Go hub client can't tell it from null; the
  people copy is refreshed at every login. The `*_FILE` overrides of the `shared/` files are not read. There is no
  per-request access log. U+A7F1 is a letter in Go's Unicode 17 tables but not in Python 3.14's Unicode 16.

## Left to the builder

The package layout inside `backend-go/`, how the sqlc queries are split, and naming. The plan fixes the task briefs.

## Andreas's alone

Approving this design and the plan, merging, making the `backend-go` package public, and everything on the NAS.
