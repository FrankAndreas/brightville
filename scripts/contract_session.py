"""The contract check's API session for Brightville (scripts/contract-check.sh starts both backends, then runs this, a
mode at a time). The same requests go to the Python backend (the reference) and the Go backend, one after the other, and
every answer is compared by value:

  session  LOCAL_MODE=1 with four invented people, on fresh data: every route, every refusal, the edge (hosts, the tunnel
           header, 404/405), key casing; at the end every row of both databases (with each column's storage class)
  swapped  each backend goes on with the database the other one wrote: first everything is read again (it must be what
           the session saw), then more changes, then the databases again
  hub      HUB_URL set, a stand-in for the family hub in this process: the hub's login, no access, no hub, renewals
  people   LOCAL_PEOPLE with blanks, odd roles and more people than colours; a wildcard in ALLOWED_HOSTS
  bare     neither HUB_URL nor LOCAL_MODE: every route that needs a login is refused with not_configured
  strict   what Pydantic coerces and Go refuses (1 for true, "5" for 5, 2.0 for 2); not compared as a failure, written
           down. Fresh data, no database comparison
  coverage every route of the Python app and every refusal the code can give was met by both backends (all modes' records)

Compared: the status, every header but IGNORED_HEADERS, cookies attribute by attribute, and the body (JSON by its values,
0 is not False and 1 not 1.0). A 422 only by its status and that its detail is a list (the wording is Pydantic's or
Huma's); a 422 with a code is compared fully. Times are compared within a few seconds (the backends run one after the
other), retry_after within a second. In the databases: every value with its storage class; times within a minute.

The answers that differ on purpose are in ALLOWED (by step label), each with the reason; one that does not occur any
more fails the check, so the list stays true. Invented data only; nothing reads backend/data.
Exit status: 0 all equal, 3 differences, 1 a crash.
"""

import argparse
import base64
import http.client
import http.server
import json
import os
import re
import sqlite3
import sys
import threading
import time
from datetime import datetime, timedelta
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DIFFERENT = 3
HOST = "brightville.local.example.org"
CSRF = {"X-Requested-With": "brightville"}
IGNORED_HEADERS = {"date", "server", "content-length", "connection", "keep-alive", "transfer-encoding"}
SHARED = ROOT / "shared"
BUILDINGS = {b["id"]: b for b in json.loads((SHARED / "buildings.json").read_text())}
PEOPLE = "Papa:PARENT,Mia:CHILD,Ben:CHILD,Oma:PARENT"
PAPA, MIA, BEN, OMA = 1, 2, 3, 4

# What differs on purpose (the spec's deliberate differences, or a harmless one the report proposes for it): step label
# prefix -> reason. Checked both ways: a difference needs a line here, a line here needs a difference.
ALLOWED: dict[str, str] = {
    # The first word of each reason: "listed" is in a porter's report (task N, difference #k), "new" is not (the verify report
    # proposes the line for the spec's list). All are bodies or paths the frontend never sends (src/services/api.ts).
    "edge/host": "listed (task 1 #9): a missing or malformed Host header is refused by Go's own server, 400 with its own text",
    "edge/nan": "new: NaN in a body: Python 500, Go 422",
    "edge/utf8 bom": "new: a body with a UTF-8 byte order mark: Python reads it, Go 422",
    "edge/invalid utf8": "new: a body that is not UTF-8: Python 400 'There was an error parsing the body', Go 422",
    "edge/surrogate": "new: a lone surrogate escape in a string: Python 500, Go reads it (404 unknown_building)",
    "edge/path diary": "new: a person number written 2.0 (Python 200) or beyond 64 bits (Python 500): Go 422",
    "edge/query days": "new: days=2.0 or +2 (Python reads them), days= empty (Python 422, Go counts it as not given)",
    "login/me padded cookie": "new: a cookie value with a leading space: Python strips it, Go doesn't (the server sets the cookie, digits only)",
    "login/choose big id": "listed (task 1 #3, integers are strict): an id beyond 64 bits: Python 404 unknown_person, Go 422",
    "login/order login before body": "new: an unreadable JSON body without a login: Python 422 (the body first), Go 401 (the login first)",
    "login/order parent before body": "new: an unreadable JSON body from a child: Python 422, Go 403 parents_only",
    "logbook/before empty": "listed (task 2 #3): before= empty counts as not given in Go, 422 in Python",
    "logbook/before unicode digits": "listed (task 2 #3): Python's \\d takes any Unicode digits, Go's pattern ASCII ones",
    "films/add brackets": "listed (task 3 #1): a link urllib raises ValueError for: Python 500, Go 422 not_youtube",
    "films/delete huge": "listed (task 3 #5): a film id beyond 64 bits: Python 500, Go 422",
    "paintings/put id with slash": "listed (task 3 #3, Python says 405 and not 404): an encoded slash in the id",
    "school/parent sets step huge": "listed (task 4 #5): a step beyond 64 bits: Python 422 bad_step, Go 422 without a code",
    "school/parent sets step int64 over": "listed (task 4 #5): as above",
    "strict/": "listed (task 1 #3, task 2 #1, task 4 #1): Pydantic's lax mode reads 1, 'true', '5', 2.0 as bool or int, Go's schema refuses them",
}

# Every refusal (status, code) the Python code can give, from main.py, auth.py and the modules (the coverage mode checks)
REFUSALS = [
    (404, "unknown_building"),
    (422, "wrong_kind"),
    (404, "not_found"),
    (404, "unknown_person"),
    (409, "too_soon"),
    (409, "soon"),
    (409, "locked"),
    (409, "time_up"),
    (409, "poor"),
    (409, "key_used"),
    (404, "unknown"),
    (409, "not_for_sale"),
    (409, "not_for_level"),
    (409, "owned"),
    (409, "bought_today"),
    (409, "shelf_locked"),
    (422, "not_youtube"),
    (409, "already_there"),
    (409, "too_many"),
    (404, "unknown_film"),
    (413, "too_large"),
    (422, "not_a_picture"),
    (404, "unknown_painting"),
    (409, "no_new_today"),
    (422, "unknown"),
    (422, "bad_step"),
    (422, "empty"),
    (422, "letters"),
    (422, "too-long"),
    (422, "exists"),
    (422, "too-many"),
    (422, "bad_look"),
    (404, "unknown"),
    (422, "empty"),
    (503, "not_configured"),
    (403, "csrf"),
    (401, "not_logged_in"),
    (503, "hub_unavailable"),
    (403, "no_access"),
    (403, "parents_only"),
    (403, "home_only"),
]
# A too-long or empty vocabulary list is 422 too; "unknown" of a vocabulary list is 404
REFUSALS += [(422, "too-long"), (422, "empty"), (422, "too-many")]


# --- the targets ------------------------------------------------------------------------------------------------


class Answer:
    def __init__(self, status, headers, body):
        self.status, self.headers, self.body = status, headers, body
        self._json = None

    @property
    def json(self):
        if self._json is None:
            self._json = json.loads(self.body)
        return self._json

    def code(self):
        try:
            detail = self.json.get("detail")
        except ValueError, AttributeError:
            return None
        return detail.get("code") if isinstance(detail, dict) else None


class Target:
    def __init__(self, name, spec):
        # host:port:datadir
        self.name = name
        self.host, port, self.data = spec.split(":", 2)
        self.port = int(port)
        self.coverage = set()
        self.routes = set()

    @property
    def db(self):
        return Path(self.data) / "brightville.db"

    def send(self, method, path, headers, body):
        connection = http.client.HTTPConnection(self.host, self.port, timeout=120)
        try:
            connection.putrequest(method, path, skip_host=True, skip_accept_encoding=True)
            for name, value in headers.items():
                connection.putheader(name, value)
            if body is not None:
                connection.putheader("Content-Length", str(len(body)))
            connection.endheaders(body)
            response = connection.getresponse()
            data = response.read()
            heads = {}
            for name, value in response.getheaders():
                name = name.lower()
                heads[name] = f"{heads[name]} | {value}" if name in heads else value
            return Answer(response.status, heads, data)
        finally:
            connection.close()


# --- comparing --------------------------------------------------------------------------------------------------

TIME_KEYS = {"got_at", "earned_at", "practised_at"}


def parse_time(text):
    try:
        return datetime.fromisoformat(text)
    except TypeError, ValueError:
        return None


def differences(a, b, path="$"):
    """What differs between two JSON values, by value and type (True is not 1, 1 is not 1.0)."""
    if type(a) is not type(b):
        return [f"{path}: {type(a).__name__} {a!r:.80} / {type(b).__name__} {b!r:.80}"]
    if isinstance(a, dict):
        found = []
        for key in sorted(set(a) | set(b)):
            if key not in a or key not in b:
                found.append(f"{path}.{key}: only in {'python' if key in a else 'go'}")
            else:
                found += differences(a[key], b[key], f"{path}.{key}")
        return found
    if isinstance(a, list):
        if len(a) != len(b):
            return [f"{path}: {len(a)} items / {len(b)} items"]
        return [d for i, (x, y) in enumerate(zip(a, b)) for d in differences(x, y, f"{path}[{i}]")]
    key = path.rsplit(".", 1)[-1].split("[")[0]
    if key in TIME_KEYS and isinstance(a, str):
        x, y = parse_time(a), parse_time(b)
        if x and y and abs((x - y).total_seconds()) <= 5 and a[19:] == b[19:]:
            return []
    if key == "updated" and isinstance(a, int) and abs(a - b) <= 5000:
        return []
    if key == "retry_after" and isinstance(a, int) and abs(a - b) <= 1:
        return []
    if key == "at" and isinstance(a, str) and re.fullmatch(r"\d\d:\d\d", a) and re.fullmatch(r"\d\d:\d\d", b):
        x, y = int(a[:2]) * 60 + int(a[3:]), int(b[:2]) * 60 + int(b[3:])
        if min((x - y) % 1440, (y - x) % 1440) <= 1:
            return []
    return [] if a == b else [f"{path}: {a!r:.80} / {b!r:.80}"]


def cookie_parts(value):
    parts = [p.strip() for p in value.split(";")]
    return [parts[0]] + sorted(p.lower() for p in parts[1:])


class Run:
    """All the comparisons of one mode."""

    def __init__(self, targets, state, mode):
        self.targets, self.state, self.mode = targets, state, mode
        self.steps = 0
        self.seen_labels = set()
        self.failed = []  # (label, [what])
        self.listed = {}  # label -> [what]
        self.last = None
        self.templates = []
        sys.path.insert(0, str(ROOT / "backend"))
        os.environ.setdefault("DATABASE_URL", "sqlite:///:memory:")
        from app.main import app  # noqa: E402 - the route table: where the routes are named

        self.templates = [(r.path_regex, r.path, r.methods) for r in app.routes if hasattr(r, "methods") and r.methods]

    def route_of(self, method, path):
        path = path.split("?")[0]
        for regex, template, methods in self.templates:
            if regex.match(path) and method in methods:
                return f"{method} {template}"
        return None

    def call(
        self,
        label,
        method,
        path,
        who=None,
        body=None,
        *,
        raw=None,
        headers=None,
        csrf=True,
        host=HOST,
        cookie=None,
        hub=None,
        quiet=False,
    ):
        """The same request to every target; compares. Returns the first target's answer."""
        head = {"Host": host} if host else {}
        if csrf:
            head.update(CSRF)
        if who is not None:
            head["Cookie"] = f"bv_person={who}"
        if cookie is not None:
            head["Cookie"] = cookie
        if hub is not None:
            head["Cookie"] = f"hub_session=tok-{hub}"
        data = raw
        if body is not None:
            data = json.dumps(body).encode()
            head["Content-Type"] = "application/json"
        head.update(headers or {})
        answers = [t.send(method, path, head, data) for t in self.targets]
        self.all = answers
        self.steps += 1
        self.seen_labels.add(label)
        python = answers[0]
        for target, answer in zip(self.targets, answers):
            route = self.route_of(method, path)
            if route and (answer.status < 400 or answer.code() is not None):
                target.routes.add(route)
            if answer.status >= 400:
                target.coverage.add((answer.status, answer.code()))
        problems = []
        self.method = method
        for other in answers[1:]:
            problems += self.compare(python, other)
        if problems:
            self.record(label, problems)
        self.last = python
        with (self.state / f"steps-{self.mode}.tsv").open("a") as file:
            file.write(
                "\t".join([label, method, path[:70], *(f"{a.status} {a.code() or ''}".strip() for a in answers)]) + "\n"
            )
        return python

    def compare(self, a, b):
        found = []
        if a.status != b.status:
            return [f"status {a.status} / {b.status}: {a.body[:160]!r} / {b.body[:160]!r}"]
        for name in sorted((set(a.headers) | set(b.headers)) - IGNORED_HEADERS):
            x, y = a.headers.get(name), b.headers.get(name)
            if name == "set-cookie" and x and y:
                if cookie_parts(x) != cookie_parts(y):
                    found.append(f"header set-cookie: {x!r} / {y!r}")
            elif name == "etag" or name == "last-modified":
                continue
            elif x != y:
                found.append(f"header {name}: {x!r} / {y!r}")
        ctype = a.headers.get("content-type", "")
        if self.method == "HEAD":
            return found
        if ctype.startswith("application/json") and b.headers.get("content-type", "").startswith("application/json"):
            try:
                x, y = a.json, b.json
            except ValueError as problem:
                return found + [f"body is no JSON: {problem}"]
            if a.status == 422 and isinstance(x, dict) and isinstance(x.get("detail"), list):
                if not (isinstance(y, dict) and isinstance(y.get("detail"), list)):
                    found.append(f"422 detail: list / {str(y)[:120]}")
            else:
                found += differences(x, y)
            for answer, name in ((a, "python"), (b, "go")):
                if "content-length" in answer.headers and int(answer.headers["content-length"]) != len(answer.body):
                    found.append(
                        f"{name} content-length {answer.headers['content-length']} for {len(answer.body)} bytes"
                    )
        elif a.body != b.body:
            found.append(f"body {a.body[:120]!r} / {b.body[:120]!r}")
        return found

    def record(self, label, problems):
        allowed = next((k for k in ALLOWED if label.startswith(k)), None)
        if allowed:
            self.listed.setdefault(allowed, []).extend(problems)
        else:
            self.failed.append((label, problems))
            print(f"DIFFERENT  {label}")
            for problem in problems:
                print(f"           {problem}")

    # -- what the checks need from the answers
    def need(self, what, ok):
        if not ok:
            raise SystemExit(f"the session is not what it was meant to be: {what}")

    def rows(self):
        """Every row of both databases, with the storage class of each value, compared."""
        dumps = [dump(t.db) for t in self.targets]
        for table in sorted(set(dumps[0]) | set(dumps[1])):
            a, b = dumps[0].get(table), dumps[1].get(table)
            if a is None or b is None:
                self.record(f"db {table}", [f"table only in {'python' if b is None else 'go'}"])
                continue
            problems = compare_rows(table, a, b)
            if problems:
                self.record(f"db {table}", problems)
        print(
            f"  databases: {sum(len(v) for v in dumps[0].values())} / {sum(len(v) for v in dumps[1].values())} rows in {len(dumps[0])} tables"
        )


def dump(path):
    connection = sqlite3.connect(f"file:{path}?mode=ro", uri=True)
    connection.text_factory = bytes
    try:
        out = {}
        names = [
            r[0].decode()
            for r in connection.execute(
                "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\\_%' ESCAPE '\\' ORDER BY name"
            )
        ]
        for name in names:
            columns = [r[1].decode() for r in connection.execute(f"PRAGMA table_info({name})")]
            select = ", ".join(f'"{c}", typeof("{c}")' for c in columns)
            order = (
                "rowid"
                if not connection.execute(
                    "SELECT 1 FROM sqlite_master WHERE name = ? AND sql LIKE '%WITHOUT ROWID%'", (name,)
                ).fetchone()
                else columns[0]
            )
            out[name] = [
                {
                    c: (row[2 * i].hex() if row[2 * i + 1] == b"blob" else row[2 * i], row[2 * i + 1].decode())
                    for i, c in enumerate(columns)
                }
                for row in connection.execute(f"SELECT {select} FROM {name} ORDER BY {order}")
            ]
        out["_pragma"] = [
            {
                "user_version": (connection.execute("PRAGMA user_version").fetchone()[0], "integer"),
                "journal_mode": (connection.execute("PRAGMA journal_mode").fetchone()[0], "text"),
            }
        ]
        return out
    finally:
        connection.close()


TIME_COLUMNS = {"at", "got_at", "earned_at", "practised_at", "updated"}


def compare_rows(table, a, b):
    if len(a) != len(b):
        return [f"{len(a)} rows / {len(b)} rows"]
    found = []
    for i, (x, y) in enumerate(zip(a, b)):
        for column in x:
            (vx, tx), (vy, ty) = x[column], y[column]
            if tx != ty:
                found.append(f"row {i} {column}: storage {tx} {vx!r:.60} / {ty} {vy!r:.60}")
                continue
            if vx == vy:
                continue
            if column in TIME_COLUMNS:
                if column == "updated":
                    if abs(int(vx) - int(vy)) <= 5000:
                        continue
                else:
                    p, q = parse_time(vx.decode()), parse_time(vy.decode())
                    if p and q and abs((p - q).total_seconds()) <= 5 and vx[19:] == vy[19:]:
                        continue
            found.append(f"row {i} {column}: {vx!r:.60} / {vy!r:.60}")
    return found[:20]


# --- the session --------------------------------------------------------------------------------------------------


def png(extra=b"", size=40):
    return b"\x89PNG\r\n\x1a\n" + bytes((i * 7) % 256 for i in range(size)) + extra


def jpeg(size=40):
    return b"\xff\xd8\xff" + bytes((i * 11) % 256 for i in range(size))


def url(kind, data):
    return f"data:image/{kind};base64," + base64.b64encode(data).decode()


def pace(building, stars, level="kindergarten"):
    b = BUILDINGS[building]
    per = b.get("minSecondsPerStar", 0)
    if level == "oberstufe" and "minSecondsPerStar" in b.get("oberstufe", {}):
        per = b["oberstufe"]["minSecondsPerStar"]
    return stars * per


def nap(seconds):
    time.sleep(seconds + 0.4)


def earn(r, label, who, building, stars, key, level="kindergarten"):
    """A visit after the wait its own Stars need since the visit before (the cool-down)."""
    nap(pace(building, stars, level))
    return r.call(label, "POST", "/api/visits", who, {"building": building, "stars": stars, "key": key})


def history(targets):
    """Days gone by, written into every database alike (the clock can't be turned back): Mia's old visits, an old round
    under the key 'old-play', goal days, an old buy; Ben's old free visit."""
    today = datetime.now().astimezone()
    rows = []
    for days, key, kind, building, stars in [
        (3, "old-v1", "visit", "school", 160),
        (2, "old-v2", "visit", "farblabor", 10),
        (2, "old-play", "play", "arcade", -3),
        (1, "old-free", "free", "malen", 0),
    ]:
        day = today.replace(hour=10, minute=0, second=0, microsecond=0) - timedelta(days=days)
        rows.append((MIA, key, kind, building, stars, day.isoformat(timespec="seconds")))
    for target in targets:
        connection = sqlite3.connect(target.db, timeout=30)
        connection.executemany(
            "INSERT INTO events (person_id, key, kind, building, stars, at) VALUES (?, ?, ?, ?, ?, ?)", rows
        )
        for days in (4, 3, 2):
            day = (today - timedelta(days=days)).date().isoformat()
            connection.execute("INSERT OR IGNORE INTO goal_days (person_id, day, goal) VALUES (?, ?, 2)", (MIA, day))
        # Keys of results from long ago (a request lets go of those older than 60 days) and from 59 days ago (it keeps them)
        for table, person in (
            ("school_keys", MIA),
            ("vocab_keys", BEN),
            ("listen_keys", BEN),
            ("speak_keys", BEN),
            ("grammar_keys", BEN),
            ("reading_keys", BEN),
            ("dates_keys", BEN),
            ("writing_keys", MIA),
        ):
            for key, days in (("ancient", 61), ("old", 59), ("older", 60), ("oldest", 400)):
                day = (today - timedelta(days=days)).date().isoformat()
                connection.execute(f"INSERT INTO {table} (person_id, key, day) VALUES (?, ?, ?)", (person, key, day))
        connection.commit()
        connection.close()


def age_buys(targets):
    """Yesterday's purchases: a new purchase is allowed again."""
    yesterday = (datetime.now().astimezone() - timedelta(days=1)).date().isoformat()
    for target in targets:
        connection = sqlite3.connect(target.db, timeout=30)
        connection.execute("UPDATE events SET at = ? || substr(at, 11) WHERE kind = 'buy'", (yesterday,))
        connection.commit()
        connection.close()


def edge(r):
    r.call("edge/health", "GET", "/health")
    r.call("edge/health head", "HEAD", "/health")
    r.call("edge/health post", "POST", "/health")
    r.call("edge/404", "GET", "/nope")
    r.call("edge/404 api", "GET", "/api/nope", PAPA)
    r.call("edge/405", "DELETE", "/api/state", MIA)
    r.call("edge/405 put", "PUT", "/api/visits", MIA, {})
    r.call("edge/trailing slash", "GET", "/api/state/", MIA)
    r.call("edge/openapi off", "GET", "/openapi.json")
    r.call("edge/docs off", "GET", "/docs")
    r.call("edge/options", "OPTIONS", "/api/state", MIA)
    r.call("edge/tunnel header", "GET", "/health", headers={"Cf-Connecting-Ip": "203.0.113.7"})
    r.call("edge/tunnel header empty", "GET", "/health", headers={"Cf-Connecting-Ip": ""})
    r.call(
        "edge/tunnel header on a post",
        "POST",
        "/api/visits",
        MIA,
        {"building": "school", "stars": 1, "key": "t"},
        headers={"Cf-Connecting-Ip": "203.0.113.7"},
    )
    r.call(
        "edge/tunnel before host",
        "GET",
        "/health",
        host="evil.example.org",
        headers={"Cf-Connecting-Ip": "203.0.113.7"},
    )
    for host in (
        "evil.example.org",
        "brightville.local.example.org:8087",
        "BRIGHTVILLE.LOCAL.EXAMPLE.ORG",
        "localhost",
        "localhost:8000",
        "127.0.0.1",
        "backend",
        "backend:8000",
        "",
        "a b",
        "brightville.local.example.org.",
        "evil.example.org:80",
        "[::1]",
    ):
        r.call(f"edge/host {host!r}", "GET", "/health", host=host if host else None)
    r.call("edge/host missing on http 1.0", "GET", "/health", host=None)
    r.call("edge/host twice", "GET", "/health", headers={"X-Dummy": "1"}, host="evil.example.org, " + HOST)
    r.call("edge/bad json", "POST", "/api/visits", MIA, raw=b"{", headers={"Content-Type": "application/json"})
    r.call("edge/json array", "POST", "/api/visits", MIA, raw=b"[]", headers={"Content-Type": "application/json"})
    r.call("edge/no content type", "POST", "/api/visits", MIA, raw=b'{"building":"school","stars":0,"key":"nct"}')
    r.call(
        "edge/form content type",
        "POST",
        "/api/visits",
        MIA,
        raw=b"building=school",
        headers={"Content-Type": "application/x-www-form-urlencoded"},
    )
    r.call("edge/empty body", "POST", "/api/visits", MIA, raw=b"", headers={"Content-Type": "application/json"})
    r.call(
        "edge/text plain body",
        "POST",
        "/api/visits",
        MIA,
        raw=b'{"building":"school","stars":0,"key":"tp"}',
        headers={"Content-Type": "text/plain"},
    )
    r.call(
        "edge/json charset",
        "POST",
        "/api/visits",
        MIA,
        raw=b'{"building":"school","stars":0,"key":"cs"}',
        headers={"Content-Type": "application/json; charset=utf-8"},
    )
    r.call("edge/json null", "POST", "/api/visits", MIA, raw=b"null", headers={"Content-Type": "application/json"})
    r.call(
        "edge/duplicate key",
        "POST",
        "/api/visits",
        MIA,
        raw=b'{"building":"school","stars":5,"stars":0,"key":"dk"}',
        headers={"Content-Type": "application/json"},
    )
    r.call(
        "edge/nan",
        "POST",
        "/api/visits",
        MIA,
        raw=b'{"building":"school","stars":NaN,"key":"nan"}',
        headers={"Content-Type": "application/json"},
    )
    r.call(
        "edge/utf8 bom",
        "POST",
        "/api/visits",
        MIA,
        raw=b'\xef\xbb\xbf{"building":"school","stars":0,"key":"bom"}',
        headers={"Content-Type": "application/json"},
    )
    r.call(
        "edge/invalid utf8",
        "POST",
        "/api/visits",
        MIA,
        raw=b'{"building":"\xff","stars":0,"key":"u"}',
        headers={"Content-Type": "application/json"},
    )
    r.call(
        "edge/surrogate",
        "POST",
        "/api/visits",
        MIA,
        raw=b'{"building":"\\ud800","stars":0,"key":"s"}',
        headers={"Content-Type": "application/json"},
    )
    for path in (
        "/api/players/abc",
        "/api/players/2.0",
        "/api/players/-1",
        "/api/players/99999999999999999999",
        "/api/players/%20",
        "/api/players/%32",
        "/api/players/%D9%A2",
        "/api/players/+2",
        "/api/players/02",
    ):
        r.call(f"edge/path {path}", "GET", path, PAPA)
        r.call(f"edge/path diary {path}", "GET", path + "/diary", PAPA)
    r.call("edge/query days abc", "GET", "/api/logbook?days=abc", MIA)
    r.call("edge/query days 2.0", "GET", "/api/logbook?days=2.0", MIA)
    r.call("edge/query days empty", "GET", "/api/logbook?days=", MIA)
    r.call("edge/query days twice", "GET", "/api/logbook?days=1&days=3", MIA)
    r.call("edge/query days +2", "GET", "/api/logbook?days=+2", MIA)
    r.call("edge/query unknown param", "GET", "/api/logbook?foo=1", MIA)


def login(r):
    me = r.call("login/me without", "GET", "/api/me")
    r.need("seven people", len(me.json["people"]) == 7)
    r.call("login/me chosen", "GET", "/api/me", cookie="bv_person=2")
    r.call("login/me unknown", "GET", "/api/me", cookie="bv_person=99")
    r.call("login/me junk", "GET", "/api/me", cookie="bv_person=abc")
    r.call("login/me no csrf header", "GET", "/api/me", csrf=False)
    r.call("login/me two cookies", "GET", "/api/me", cookie="bv_person=1; bv_person=2")
    r.call("login/me padded cookie", "GET", "/api/me", cookie="bv_person= 2")
    r.call("login/me bearer is not local", "GET", "/api/me", headers={"Authorization": "Bearer tok-Mia"})
    r.call("login/choose", "POST", "/api/local/choose", body={"id": 2})
    r.call("login/choose parent", "POST", "/api/local/choose", body={"id": 1})
    r.call("login/choose without csrf", "POST", "/api/local/choose", body={"id": 2}, csrf=False)
    r.call(
        "login/choose wrong csrf",
        "POST",
        "/api/local/choose",
        body={"id": 2},
        csrf=False,
        headers={"X-Requested-With": "other"},
    )
    r.call("login/choose unknown", "POST", "/api/local/choose", body={"id": 99})
    r.call("login/choose zero", "POST", "/api/local/choose", body={"id": 0})
    r.call("login/choose negative", "POST", "/api/local/choose", body={"id": -1})
    r.call("login/choose empty", "POST", "/api/local/choose", body={})
    r.call("login/choose null id", "POST", "/api/local/choose", body={"id": None})
    r.call("login/choose big id", "POST", "/api/local/choose", body={"id": 10**30})
    r.call("login/choose extra key", "POST", "/api/local/choose", body={"id": 2, "more": 1})
    r.call("login/choose case key", "POST", "/api/local/choose", body={"Id": 2})
    r.call("login/choose case extra", "POST", "/api/local/choose", body={"id": 2, "ID": 3})
    r.call("login/state without login", "GET", "/api/state")
    r.call("login/state unknown person", "GET", "/api/state", 99)
    r.call("login/post without csrf", "POST", "/api/playtime", MIA, {"seconds": 1}, csrf=False)
    r.call("login/get without csrf is fine", "GET", "/api/state", MIA, csrf=False)
    r.call("login/delete without csrf", "DELETE", "/api/films/1", PAPA, csrf=False)
    r.call("login/put without csrf", "PUT", "/api/look", MIA, {}, csrf=False)
    r.call("login/csrf lowercase value", "GET", "/api/state", MIA, headers={"x-requested-with": "Brightville"})
    for path in (
        "/api/players",
        "/api/players/2",
        "/api/players/2/diary",
        "/api/players/2/school",
        "/api/players/3/vocab",
    ):
        r.call(
            f"login/parents only {path}",
            "GET" if path != "/api/players/2" else "PUT",
            path,
            MIA,
            None if path != "/api/players/2" else {"daily_goal": 2, "play_minutes": None},
        )
    r.call("login/parents only films", "POST", "/api/films", MIA, {"url": "x"})
    r.call("login/parents only delete film", "DELETE", "/api/films/1", MIA)
    r.call("login/parents only texts", "PUT", "/api/players/2/writing/texts", MIA, {"texts": []})
    r.call("login/parents only step", "PUT", "/api/players/2/school", MIA, {"ladder": "zaehlen", "step": 2})
    r.call("login/parents unauthenticated", "GET", "/api/players")
    r.call(
        "login/order csrf before parents",
        "PUT",
        "/api/players/2",
        MIA,
        {"daily_goal": 2, "play_minutes": None},
        csrf=False,
    )
    r.call(
        "login/order login before body", "POST", "/api/visits", raw=b"{", headers={"Content-Type": "application/json"}
    )
    r.call(
        "login/order parent before body",
        "PUT",
        "/api/players/2",
        MIA,
        raw=b"{",
        headers={"Content-Type": "application/json"},
    )
    r.call("login/order parent before person", "PUT", "/api/players/99", MIA, {"daily_goal": 2, "play_minutes": None})
    r.call("login/order body before person", "PUT", "/api/players/99", PAPA, {"daily_goal": 9, "play_minutes": None})
    r.call("login/order person before body ok", "PUT", "/api/players/99", PAPA, {"daily_goal": 2, "play_minutes": None})


def game(r):
    r.call("game/state", "GET", "/api/state", MIA)
    r.call("game/players list", "GET", "/api/players", PAPA)
    rules = {"daily_goal": 2, "play_minutes": 30}
    r.call("game/rules missing play_minutes", "PUT", "/api/players/2", PAPA, {"daily_goal": 2})
    r.call("game/rules goal 0", "PUT", "/api/players/2", PAPA, {**rules, "daily_goal": 0})
    r.call("game/rules goal 6", "PUT", "/api/players/2", PAPA, {**rules, "daily_goal": 6})
    r.call("game/rules minutes 4", "PUT", "/api/players/2", PAPA, {**rules, "play_minutes": 4})
    r.call("game/rules minutes 181", "PUT", "/api/players/2", PAPA, {**rules, "play_minutes": 181})
    r.call("game/rules stars -1", "PUT", "/api/players/2", PAPA, {**rules, "stars": -1})
    r.call("game/rules stars 10000", "PUT", "/api/players/2", PAPA, {**rules, "stars": 10000})
    r.call("game/rules level bad", "PUT", "/api/players/2", PAPA, {**rules, "level": "x"})
    r.call("game/rules level null", "PUT", "/api/players/2", PAPA, {**rules, "level": None, "stars": None})
    r.call("game/rules null goal", "PUT", "/api/players/2", PAPA, {"daily_goal": None, "play_minutes": 30})
    r.call("game/rules unknown person", "PUT", "/api/players/99", PAPA, rules)
    r.call("game/rules inactive person", "PUT", "/api/players/50", PAPA, rules)
    r.call("game/rules ok", "PUT", "/api/players/2", PAPA, {**rules, "play_minutes": None})
    r.call("game/rules extra key", "PUT", "/api/players/2", PAPA, {**rules, "extra": 1, "Stars": 99})
    r.call(
        "game/rules a parent's own", "PUT", "/api/players/1", PAPA, {"daily_goal": 3, "play_minutes": 60, "stars": 5}
    )
    r.call("game/rules a parent's own back", "PUT", "/api/players/1", PAPA, {"daily_goal": 2, "play_minutes": None})
    r.call(
        "game/rules ben oberstufe",
        "PUT",
        "/api/players/3",
        PAPA,
        {"daily_goal": 3, "play_minutes": 20, "stars": 40, "level": "oberstufe"},
    )
    visit = {"building": "school", "stars": 1, "key": "v-bad"}
    for what, change in [
        ("unknown building", {"building": "nope"}),
        ("wrong kind play", {"building": "arcade"}),
        ("wrong kind free", {"building": "ausmalen"}),
        ("wrong kind shop", {"building": "laden"}),
        ("stars -1", {"stars": -1}),
        ("stars 100001", {"stars": 100001}),
        ("key empty", {"key": ""}),
        ("key 65", {"key": "k" * 65}),
        ("building 41", {"building": "b" * 41}),
        ("stars null", {"stars": None}),
        ("key null", {"key": None}),
        ("stars huge", {"stars": 10**30}),
    ]:
        r.call(f"game/visit {what}", "POST", "/api/visits", MIA, {**visit, **change})
    r.call("game/visit missing stars", "POST", "/api/visits", MIA, {"building": "school", "key": "x"})
    r.call("game/visit stars 0", "POST", "/api/visits", MIA, {**visit, "stars": 0, "key": "v0"})
    r.call("game/visit 1", "POST", "/api/visits", MIA, {**visit, "key": "v1"})
    r.call("game/visit again same key", "POST", "/api/visits", MIA, {**visit, "key": "v1"})
    r.call("game/visit too soon", "POST", "/api/visits", MIA, {**visit, "key": "v-soon", "stars": 5})
    nap(pace("school", 2))
    r.call("game/visit 2 reaches the goal", "POST", "/api/visits", MIA, {**visit, "key": "v2", "stars": 2})
    nap(pace("school", 1))
    r.call("game/visit 3", "POST", "/api/visits", MIA, {**visit, "key": "v3", "stars": 1})
    for i, building in enumerate(["schreiben", "yoga", "unterschiede", "bibliothek", "farblabor", "huepfhalle"]):
        earn(r, f"game/visit {building}", MIA, building, 1, f"b{i}")
    r.call(
        "game/visit oberstufe soon",
        "POST",
        "/api/visits",
        BEN,
        {"building": "unterschiede", "stars": 1, "key": "ob-soon"},
    )
    r.call(
        "game/visit oberstufe max 15",
        "POST",
        "/api/visits",
        BEN,
        {"building": "trommelhaus", "stars": 99, "key": "ob2"},
    )
    earn(r, "game/visit oberstufe ok", BEN, "school", 1, "ob1", "oberstufe")
    r.call(
        "game/visit stars over max (a parent plays too)",
        "POST",
        "/api/visits",
        OMA,
        {"building": "farblabor", "stars": 99, "key": "om0"},
    )
    earn(r, "game/visit a parent again", OMA, "farblabor", 2, "om1")
    r.call("game/free visit", "POST", "/api/free-visits", MIA, {"building": "ausmalen", "key": "f1"})
    r.call("game/free visit again", "POST", "/api/free-visits", MIA, {"building": "ausmalen", "key": "f1"})
    r.call("game/free visit malen", "POST", "/api/free-visits", MIA, {"building": "malen", "key": "f2"})
    r.call("game/free visit unknown", "POST", "/api/free-visits", MIA, {"building": "nope", "key": "f3"})
    r.call("game/free visit wrong kind", "POST", "/api/free-visits", MIA, {"building": "school", "key": "f4"})
    r.call("game/free visit soon", "POST", "/api/free-visits", BEN, {"building": "ausmalen", "key": "f5"})
    r.call("game/free visit oberstufe ok", "POST", "/api/free-visits", BEN, {"building": "malen", "key": "f6"})
    r.call(
        "game/free visit extra key", "POST", "/api/free-visits", MIA, {"building": "ausmalen", "key": "f7", "stars": 3}
    )
    r.call("game/play locked", "POST", "/api/plays", BEN, {"building": "arcade", "key": "p-locked"})
    r.call("game/play unknown", "POST", "/api/plays", MIA, {"building": "nope", "key": "p0"})
    r.call("game/play wrong kind", "POST", "/api/plays", MIA, {"building": "school", "key": "p0"})
    r.call("game/play", "POST", "/api/plays", MIA, {"building": "arcade", "key": "p1"})
    r.call("game/play again same key", "POST", "/api/plays", MIA, {"building": "arcade", "key": "p1"})
    r.call("game/play key of a visit", "POST", "/api/plays", MIA, {"building": "arcade", "key": "v1"})
    r.call("game/play key of another day", "POST", "/api/plays", MIA, {"building": "arcade", "key": "old-play"})
    r.call(
        "game/play key of another day, other building", "POST", "/api/plays", MIA, {"building": "kino", "key": "old-v1"}
    )
    r.call("game/play oberstufe soon", "POST", "/api/plays", BEN, {"building": "schlange", "key": "p2"})
    r.call("game/play flatterflug", "POST", "/api/plays", MIA, {"building": "flatterflug", "key": "p3"})
    r.call("game/rules stars 2", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": 30, "stars": 2})
    r.call("game/play poor", "POST", "/api/plays", MIA, {"building": "bonbonjagd", "key": "p4"})
    r.call("game/playtime 0", "POST", "/api/playtime", MIA, {"seconds": 0})
    r.call("game/playtime 3601", "POST", "/api/playtime", MIA, {"seconds": 3601})
    r.call("game/playtime missing", "POST", "/api/playtime", MIA, {})
    r.call("game/playtime", "POST", "/api/playtime", MIA, {"seconds": 60})
    r.call("game/playtime big", "POST", "/api/playtime", MIA, {"seconds": 3600})
    r.call("game/playtime big again", "POST", "/api/playtime", MIA, {"seconds": 3600})
    r.call(
        "game/rules stars 50 minutes 30",
        "PUT",
        "/api/players/2",
        PAPA,
        {"daily_goal": 2, "play_minutes": 30, "stars": 50},
    )
    r.call("game/play time up", "POST", "/api/plays", MIA, {"building": "bonbonjagd", "key": "p5"})
    r.call(
        "game/rules no time limit", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": None, "stars": 150}
    )
    r.call("game/play after the limit lifted", "POST", "/api/plays", MIA, {"building": "bonbonjagd", "key": "p6"})
    r.call("game/rules goal raised", "PUT", "/api/players/2", PAPA, {"daily_goal": 5, "play_minutes": None})
    r.call("game/play locked again", "POST", "/api/plays", MIA, {"building": "kino", "key": "p7"})
    r.call("game/rules goal back", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": None})
    r.call("game/state after", "GET", "/api/state", MIA)
    r.call("game/state ben", "GET", "/api/state", BEN)
    r.call("game/players after", "GET", "/api/players", PAPA)


def stickers(r):
    r.call("stickers/list", "GET", "/api/stickers", MIA)
    r.call("stickers/list ben", "GET", "/api/stickers", BEN)
    r.call("stickers/seen", "POST", "/api/stickers/seen", MIA, {"ids": ["sternensammler", "nope"]})
    r.call("stickers/seen too many", "POST", "/api/stickers/seen", MIA, {"ids": ["x"] * 101})
    r.call("stickers/seen 100", "POST", "/api/stickers/seen", MIA, {"ids": ["x"] * 100})
    r.call("stickers/seen empty", "POST", "/api/stickers/seen", MIA, {"ids": []})
    r.call("stickers/seen null", "POST", "/api/stickers/seen", MIA, {"ids": None})
    r.call("stickers/seen id not text", "POST", "/api/stickers/seen", MIA, {"ids": [1]})
    r.call("stickers/list after", "GET", "/api/stickers", MIA)
    r.call("logbook/default", "GET", "/api/logbook", MIA)
    r.call("logbook/days 1", "GET", "/api/logbook?days=1", MIA)
    r.call("logbook/days 31", "GET", "/api/logbook?days=31", MIA)
    r.call("logbook/days 0", "GET", "/api/logbook?days=0", MIA)
    r.call("logbook/days 32", "GET", "/api/logbook?days=32", MIA)
    today = datetime.now().astimezone().date().isoformat()
    r.call("logbook/before today", "GET", f"/api/logbook?before={today}", MIA)
    r.call("logbook/before far", "GET", "/api/logbook?before=2020-01-01", MIA)
    r.call("logbook/before bad", "GET", "/api/logbook?before=garbage", MIA)
    r.call("logbook/before empty", "GET", "/api/logbook?before=", MIA)
    r.call("logbook/before 2026-13-45", "GET", "/api/logbook?before=2026-13-45", MIA)
    r.call("logbook/before unicode digits", "GET", "/api/logbook?before=%D9%A2%D9%A0%D9%A2%D9%A6-12-17", MIA)
    r.call("logbook/before with time", "GET", f"/api/logbook?before={today}T10", MIA)
    r.call("logbook/before newline", "GET", f"/api/logbook?before={today}%0A", MIA)
    r.call("logbook/ben", "GET", "/api/logbook", BEN)
    r.call("diary", "GET", "/api/players/2/diary", PAPA)
    r.call("diary days 2", "GET", "/api/players/2/diary?days=2", OMA)
    r.call("diary days 0", "GET", "/api/players/2/diary?days=0", PAPA)
    r.call("diary unknown", "GET", "/api/players/99/diary", PAPA)
    r.call("diary a parent's own", "GET", "/api/players/1/diary", PAPA)


def shops(r):
    r.call("wardrobe/state", "GET", "/api/wardrobe", MIA)
    look = {"body": "#ff9a3c", "hair": "spiky", "hairColor": "#222222", "glasses": "none"}
    r.call("wardrobe/look ok", "PUT", "/api/look", MIA, {"look": look})
    r.call("wardrobe/look bad value", "PUT", "/api/look", MIA, {"look": {**look, "hair": "bald"}})
    r.call("wardrobe/look bad colour", "PUT", "/api/look", MIA, {"look": {**look, "body": "#000000"}})
    r.call("wardrobe/look extra key", "PUT", "/api/look", MIA, {"look": {**look, "hat": "x"}})
    r.call(
        "wardrobe/look missing key",
        "PUT",
        "/api/look",
        MIA,
        {"look": {k: v for k, v in look.items() if k != "glasses"}},
    )
    r.call("wardrobe/look too long", "PUT", "/api/look", MIA, {"look": {**look, "hair": "x" * 17}})
    r.call("wardrobe/look 16 long", "PUT", "/api/look", MIA, {"look": {**look, "hair": "x" * 16}})
    r.call("wardrobe/look null", "PUT", "/api/look", MIA, {"look": None})
    r.call("wardrobe/look not an object", "PUT", "/api/look", MIA, {"look": "spiky"})
    r.call("wardrobe/look array", "PUT", "/api/look", MIA, {"look": [look]})
    r.call("wardrobe/look value not text", "PUT", "/api/look", MIA, {"look": {**look, "hair": 1}})
    r.call("wardrobe/look value null", "PUT", "/api/look", MIA, {"look": {**look, "hair": None}})
    r.call(
        "wardrobe/look keys in other case",
        "PUT",
        "/api/look",
        MIA,
        {"look": {"Body": look["body"], "hair": "spiky", "haircolor": "#222222", "glasses": "none"}},
    )
    r.call("wardrobe/look other case extra", "PUT", "/api/look", MIA, {"look": {**look, "HAIR": "x"}})
    r.call("wardrobe/look top case", "PUT", "/api/look", MIA, {"Look": look})
    r.call("wardrobe/look ben", "PUT", "/api/look", BEN, {"look": {**look, "hair": "curly", "glasses": "round"}})
    r.call(
        "wardrobe/worn nothing owned",
        "PUT",
        "/api/worn",
        MIA,
        {"worn": {"head": "kappe", "nowhere": "kappe", "neck": None}},
    )
    r.call("wardrobe/worn too many places", "PUT", "/api/worn", MIA, {"worn": {f"p{i}": None for i in range(9)}})
    r.call("wardrobe/worn 8 places", "PUT", "/api/worn", MIA, {"worn": {f"p{i}": None for i in range(8)}})
    r.call("wardrobe/worn long key", "PUT", "/api/worn", MIA, {"worn": {"k" * 41: None}})
    r.call("wardrobe/worn long value", "PUT", "/api/worn", MIA, {"worn": {"head": "v" * 41}})
    r.call("wardrobe/worn value number", "PUT", "/api/worn", MIA, {"worn": {"head": 1}})
    r.call("wardrobe/worn array", "PUT", "/api/worn", MIA, {"worn": []})
    r.call("wardrobe/worn null", "PUT", "/api/worn", MIA, {"worn": None})
    # the shops: stars are 150 now, the goal is reached
    buy = lambda who, item, key, path="/api/shop/buy": ("POST", path, who, {"item": item, "key": key})
    r.call("shop/buy unknown", *buy(MIA, "nope", "s0"))
    r.call("shop/buy not for sale", *buy(MIA, "yogaband", "s0"))
    r.call("shop/buy not for level", *buy(MIA, "hoodie", "s0"))
    r.call("shop/buy shelf locked", *buy(MIA, "krone", "s-shelf"))
    r.call("shop/buy locked (goal)", *buy(BEN, "hoodie", "s-locked"))
    r.call("shop/buy empty key", *buy(MIA, "kappe", ""))
    r.call("shop/buy long item", *buy(MIA, "k" * 41, "s0"))
    r.call("shop/buy long key", *buy(MIA, "kappe", "k" * 65))
    r.call("shop/buy", *buy(MIA, "kappe", "s1"))
    r.call("shop/buy again same key", *buy(MIA, "kappe", "s1"))
    r.call("shop/buy same key other item", *buy(MIA, "schal", "s1"))
    r.call("shop/buy owned", *buy(MIA, "kappe", "s2"))
    r.call("shop/buy bought today", *buy(MIA, "schal", "s3"))
    r.call("shop/buy key of a visit", *buy(MIA, "schal", "v1"))
    r.call("shop/buy unknown beats bought today", *buy(MIA, "nope", "s4"))
    r.call("moebel/buy bought today", *buy(MIA, "kaktus", "m0", "/api/moebel/buy"))
    r.call("wardrobe/after buy", "GET", "/api/wardrobe", MIA)
    age_buys(r.targets)
    r.call("shop/buy 2", *buy(MIA, "schleife", "s5"))
    age_buys(r.targets)
    r.call("shop/buy 3 (shelf 1)", *buy(MIA, "rucksack", "s6"))
    age_buys(r.targets)
    r.call("shop/buy 4 (shelf 1)", *buy(MIA, "schal", "s7"))
    age_buys(r.targets)
    r.call("shop/buy shelf 2 now open", *buy(MIA, "blumenkranz", "s8"))
    age_buys(r.targets)
    r.call("moebel/buy unknown", *buy(MIA, "nope", "m1", "/api/moebel/buy"))
    r.call("moebel/buy shelf locked", *buy(MIA, "palme", "m1", "/api/moebel/buy"))
    r.call("moebel/buy", *buy(MIA, "kaktus", "m2", "/api/moebel/buy"))
    r.call("moebel/buy again", *buy(MIA, "kaktus", "m2", "/api/moebel/buy"))
    r.call("moebel/buy owned", *buy(MIA, "kaktus", "m3", "/api/moebel/buy"))
    r.call("moebel/buy bought today", *buy(MIA, "teppichrund", "m4", "/api/moebel/buy"))
    r.call("moebel/buy locked (goal)", *buy(BEN, "kaktus", "m5", "/api/moebel/buy"))
    r.call("moebel/buy empty key", *buy(MIA, "kaktus", "", "/api/moebel/buy"))
    age_buys(r.targets)
    r.call(
        "shops/stars from a parent",
        "PUT",
        "/api/players/2",
        PAPA,
        {"daily_goal": 2, "play_minutes": None, "stars": 600},
    )
    r.call("moebel/buy 2", *buy(MIA, "sonnenbild", "m6", "/api/moebel/buy"))
    age_buys(r.targets)
    r.call("moebel/buy 3", *buy(MIA, "holzbett", "m7", "/api/moebel/buy"))
    r.call("room/state", "GET", "/api/room", MIA)
    r.call("room/state ben", "GET", "/api/room", BEN)
    r.call(
        "room/placed",
        "PUT",
        "/api/room/placed",
        MIA,
        {"placed": {"pflanze": None, "bild": "sonnenbild", "bett": "kaktus", "x": "y"}},
    )
    r.call("room/placed owned", "PUT", "/api/room/placed", MIA, {"placed": {"pflanze": "kaktus", "bett": "holzbett"}})
    r.call("room/placed too many", "PUT", "/api/room/placed", MIA, {"placed": {f"s{i}": None for i in range(11)}})
    r.call("room/placed long", "PUT", "/api/room/placed", MIA, {"placed": {"k" * 41: None}})
    r.call("room/placed null", "PUT", "/api/room/placed", MIA, {"placed": None})
    r.call(
        "wardrobe/worn owned",
        "PUT",
        "/api/worn",
        MIA,
        {"worn": {"head": "schleife", "neck": "schal", "back": "kappe", "body": None}},
    )
    r.call("wardrobe/worn off", "PUT", "/api/worn", MIA, {"worn": {"head": None}})
    r.call("wardrobe/final", "GET", "/api/wardrobe", MIA)
    r.call("room/final", "GET", "/api/room", MIA)
    r.call("players/after shops", "GET", "/api/players", OMA)
    # Ben at Oberstufe: his own shelf, with stars from the parent and the goal reached
    r.call("shops/ben's goal", "PUT", "/api/players/3", PAPA, {"daily_goal": 2, "play_minutes": None, "stars": 300})
    r.call("shop/ben buys his own", *buy(BEN, "muetze", "sb1"))
    r.call("shop/ben buys kindergarten's", *buy(BEN, "kappe", "sb2"))
    r.call("shop/ben bought today", *buy(BEN, "hoodie", "sb3"))
    r.call("shop/ben shelf locked", *buy(BEN, "gitarre", "sb4"))
    age_buys(r.targets)
    for i, item in enumerate(["baseballkappe", "fanschal", "hoodie", "kopfhoerer", "jacke"]):
        r.call(f"shop/ben buys {item}", *buy(BEN, item, f"sbb{i}"))
        age_buys(r.targets)
    r.call("moebel/ben buys", *buy(BEN, "kaktus", "smb", "/api/moebel/buy"))


def films(r):
    r.call("films/list empty", "GET", "/api/films", MIA)
    r.call("films/list without login", "GET", "/api/films")
    link = "https://www.youtube.com/watch?v={}"
    r.call("films/add", "POST", "/api/films", PAPA, {"url": link.format("dQw4w9WgXcQ"), "title": "  Song  "})
    r.call("films/add again", "POST", "/api/films", PAPA, {"url": "https://youtu.be/dQw4w9WgXcQ"})
    r.call(
        "films/add oberstufe",
        "POST",
        "/api/films",
        PAPA,
        {"url": "youtu.be/dQw4w9WgXcQ", "title": "x", "level": "oberstufe"},
    )
    for i, form in enumerate(
        [
            "https://youtube.com/shorts/{}",
            "https://m.youtube.com/embed/{}",
            "http://www.youtube-nocookie.com/v/{}",
            "https://music.youtube.com/live/{}",
            "youtube.com/watch?v={}&t=5",
            "https://youtu.be/{}?si=x",
        ]
    ):
        r.call(f"films/add form {i}", "POST", "/api/films", PAPA, {"url": form.format(f"abcdefghij{i}")})
    for what, link_ in [
        ("not youtube", "https://vimeo.com/123"),
        ("empty", ""),
        ("spaces", "   "),
        ("no id", "https://youtu.be/"),
        ("short id", "https://youtu.be/abc"),
        ("long id", "https://youtu.be/abcdefghijkl"),
        ("ftp", "ftp://youtu.be/abcdefghijk"),
        ("javascript", "javascript:alert(1)"),
        ("brackets", "https://[youtube.com/watch?v=abcdefghijk"),
        ("userinfo", "https://user@youtube.com/watch?v=abcdefghijk"),
        ("port", "https://youtube.com:443/watch?v=abcdefghijk"),
        ("upper host", "HTTPS://WWW.YOUTUBE.COM/watch?v=abcdefghijk"),
        ("two v", "https://youtube.com/watch?v=short&v=abcdefghijk"),
        ("fragment", "https://youtu.be/abcdefghijk#t=1"),
        ("newline", "https://youtu.be/abcdefghijk\n"),
        ("tab inside", "https://youtu.be/abcdef\tghijk"),
        ("evil host", "https://youtube.com.evil.org/watch?v=abcdefghijk"),
        ("path watch slash", "https://youtube.com/watch/?v=abcdefghijk"),
    ]:
        r.call(f"films/add {what}", "POST", "/api/films", PAPA, {"url": link_})
    r.call("films/add url 501", "POST", "/api/films", PAPA, {"url": "x" * 501})
    r.call("films/add url 500", "POST", "/api/films", PAPA, {"url": "x" * 500})
    r.call("films/add title 61", "POST", "/api/films", PAPA, {"url": link.format("abcdefghijA"), "title": "t" * 61})
    r.call("films/add title 60", "POST", "/api/films", PAPA, {"url": link.format("abcdefghijB"), "title": "t" * 60})
    r.call("films/add title null", "POST", "/api/films", PAPA, {"url": link.format("abcdefghijC"), "title": None})
    r.call("films/add level null", "POST", "/api/films", PAPA, {"url": link.format("abcdefghijD"), "level": None})
    r.call("films/add level bad", "POST", "/api/films", PAPA, {"url": link.format("abcdefghijE"), "level": "x"})
    r.call(
        "films/add level case",
        "POST",
        "/api/films",
        PAPA,
        {"url": link.format("abcdefghijF"), "Level": "oberstufe", "LEVEL": "x"},
    )
    r.call("films/add missing url", "POST", "/api/films", PAPA, {"title": "x"})
    r.call("films/add url number", "POST", "/api/films", PAPA, {"url": 5})
    r.call(
        "films/add unicode title",
        "POST",
        "/api/films",
        PAPA,
        {"url": link.format("abcdefghijG"), "title": "Käse \U0001f9c0 日本"},
    )
    for i in range(30):
        r.call(f"films/fill {i}", "POST", "/api/films", PAPA, {"url": link.format(f"fill{i:07d}x"[:11])})
    r.call("films/too many", "POST", "/api/films", PAPA, {"url": link.format("overflow_01")})
    r.call(
        "films/too many oberstufe still free",
        "POST",
        "/api/films",
        PAPA,
        {"url": link.format("overflow_02"), "level": "oberstufe"},
    )
    listing = r.call("films/list", "GET", "/api/films", MIA)
    r.call("films/list oma", "GET", "/api/films", OMA)
    first = listing.json[0]["id"]
    r.call("films/delete", "DELETE", f"/api/films/{first}", PAPA)
    r.call("films/delete again", "DELETE", f"/api/films/{first}", PAPA)
    r.call("films/delete unknown", "DELETE", "/api/films/99999", PAPA)
    r.call("films/delete zero", "DELETE", "/api/films/0", PAPA)
    r.call("films/delete negative", "DELETE", "/api/films/-1", PAPA)
    r.call("films/delete text", "DELETE", "/api/films/abc", PAPA)
    r.call("films/delete huge", "DELETE", "/api/films/99999999999999999999", PAPA)
    r.call(
        "films/readd after delete", "POST", "/api/films", PAPA, {"url": link.format("dQw4w9WgXcQ"), "title": "again"}
    )
    r.call("films/delete child", "DELETE", f"/api/films/{listing.json[1]['id']}", MIA)


def paintings(r):
    r.call("paintings/list empty", "GET", "/api/paintings", MIA)
    img, thumb = url("png", png()), url("jpeg", jpeg())
    ok = {"image": img, "thumb": thumb}
    r.call("paintings/put", "PUT", "/api/paintings/p1", MIA, ok)
    r.call(
        "paintings/put replace",
        "PUT",
        "/api/paintings/p1",
        MIA,
        {"image": url("jpeg", jpeg(80)), "thumb": url("png", png(size=10))},
    )
    r.call("paintings/put second", "PUT", "/api/paintings/p-2_x", MIA, ok)
    r.call("paintings/put id 64", "PUT", "/api/paintings/" + "a" * 64, MIA, ok)
    r.call("paintings/put id 65", "PUT", "/api/paintings/" + "a" * 65, MIA, ok)
    r.call("paintings/put id with dot", "PUT", "/api/paintings/a.b", MIA, ok)
    r.call("paintings/put id with space", "PUT", "/api/paintings/a%20b", MIA, ok)
    r.call("paintings/put id with slash", "PUT", "/api/paintings/a%2Fb", MIA, ok)
    r.call("paintings/put id unicode", "PUT", "/api/paintings/%C3%A4", MIA, ok)
    r.call("paintings/put id newline", "PUT", "/api/paintings/a%0A", MIA, ok)
    for what, image, th in [
        ("not a data url", "hello", thumb),
        ("text type", "data:text/plain;base64,aGk=", thumb),
        ("gif", "data:image/gif;base64,R0lGODlhAQABAAAAACw=", thumb),
        ("webp", url("webp", b"RIFF" + bytes(30)), thumb),
        ("png type, jpeg bytes", "data:image/png;base64," + base64.b64encode(jpeg()).decode(), thumb),
        ("jpeg type, png bytes", "data:image/jpeg;base64," + base64.b64encode(png()).decode(), thumb),
        ("bad base64", "data:image/png;base64,@@@@", thumb),
        ("empty payload", "data:image/png;base64,", thumb),
        (
            "payload with spaces",
            "data:image/png;base64,"
            + base64.b64encode(png()).decode()[:20]
            + " "
            + base64.b64encode(png()).decode()[20:],
            thumb,
        ),
        (
            "payload with newline",
            "data:image/png;base64,"
            + base64.b64encode(png()).decode()[:20]
            + "\n"
            + base64.b64encode(png()).decode()[20:],
            thumb,
        ),
        ("payload with unpadded end", "data:image/png;base64," + base64.b64encode(png()).decode().rstrip("="), thumb),
        (
            "payload with url alphabet",
            "data:image/png;base64," + base64.urlsafe_b64encode(png(b"\xfb\xff")).decode(),
            thumb,
        ),
        ("truncated base64", "data:image/png;base64," + base64.b64encode(png()).decode()[:-3], thumb),
        ("upper case type", "DATA:IMAGE/PNG;BASE64," + base64.b64encode(png()).decode(), thumb),
        ("extra parameter", "data:image/png;charset=x;base64," + base64.b64encode(png()).decode(), thumb),
        ("image too large", url("png", png(size=6 * 1024 * 1024)), thumb),
        ("image exactly 6 MiB", url("png", b"\x89PNG\r\n\x1a\n" + bytes(6 * 1024 * 1024 - 8)), thumb),
        ("thumb not a picture", img, "data:text/plain;base64,aGk="),
        ("thumb too large", img, url("png", png(size=300 * 1024))),
        ("thumb exactly 300 KiB", img, url("png", b"\x89PNG\r\n\x1a\n" + bytes(300 * 1024 - 8))),
        ("thumb bad type", img, "x"),
    ]:
        r.call(f"paintings/put {what}", "PUT", "/api/paintings/pp", MIA, {"image": image, "thumb": th})
    r.call(
        "paintings/put image string over 9 MiB",
        "PUT",
        "/api/paintings/pp",
        MIA,
        {"image": "data:image/png;base64," + "A" * (9 * 1024 * 1024), "thumb": thumb},
    )
    r.call(
        "paintings/put thumb string over 500 KiB",
        "PUT",
        "/api/paintings/pp",
        MIA,
        {"image": img, "thumb": "data:image/png;base64," + "A" * (500 * 1024)},
    )
    r.call("paintings/put missing thumb", "PUT", "/api/paintings/pp", MIA, {"image": img})
    r.call("paintings/put null", "PUT", "/api/paintings/pp", MIA, {"image": None, "thumb": None})
    r.call("paintings/put extra and case", "PUT", "/api/paintings/pp2", MIA, {**ok, "Image": "x", "extra": 1})
    r.call("paintings/put without csrf", "PUT", "/api/paintings/pp", MIA, ok, csrf=False)
    r.call("paintings/put without login", "PUT", "/api/paintings/pp", body=ok)
    r.call("paintings/list", "GET", "/api/paintings", MIA)
    r.call("paintings/image", "GET", "/api/paintings/p1/image", MIA)
    r.call("paintings/thumb", "GET", "/api/paintings/p1/thumb", MIA)
    r.call("paintings/image head", "HEAD", "/api/paintings/p1/image", MIA)
    r.call("paintings/image other child", "GET", "/api/paintings/p1/image", BEN)
    r.call("paintings/image unknown id", "GET", "/api/paintings/nope/image", MIA)
    r.call("paintings/image unknown part", "GET", "/api/paintings/p1/original", MIA)
    r.call("paintings/image bad id", "GET", "/api/paintings/a.b/image", MIA)
    r.call("paintings/image long id", "GET", "/api/paintings/" + "a" * 65 + "/image", MIA)
    r.call("paintings/image without login", "GET", "/api/paintings/p1/image")
    r.call("paintings/image if-none-match", "GET", "/api/paintings/p1/image", MIA, headers={"If-None-Match": "*"})
    r.call("paintings/image range", "GET", "/api/paintings/p1/image", MIA, headers={"Range": "bytes=0-3"})
    r.call("paintings/post on image", "POST", "/api/paintings/p1/image", MIA, {})
    r.call("paintings/list ben", "GET", "/api/paintings", BEN)
    r.call("paintings/put ben same id", "PUT", "/api/paintings/p1", BEN, ok)
    r.call("paintings/image ben", "GET", "/api/paintings/p1/image", BEN)
    for i in range(33):
        r.call(f"paintings/fill {i}", "PUT", f"/api/paintings/f{i}", MIA, ok, quiet=True)
    r.call("paintings/list newest 30", "GET", "/api/paintings", MIA)
    r.call("paintings/image of the pruned", "GET", "/api/paintings/p1/image", MIA)
    r.call("paintings/delete", "DELETE", "/api/paintings/f0", MIA)
    r.call("paintings/delete again", "DELETE", "/api/paintings/f0", MIA)
    r.call("paintings/delete other child's", "DELETE", "/api/paintings/f5", BEN)
    r.call("paintings/delete bad id", "DELETE", "/api/paintings/a.b", MIA)
    r.call("paintings/delete without login", "DELETE", "/api/paintings/f5")
    r.call("paintings/delete ben's", "DELETE", "/api/paintings/p1", BEN)
    r.call("paintings/list final", "GET", "/api/paintings", MIA)
    r.call("logbook/with paintings", "GET", "/api/logbook?days=3", MIA)


def writing(r):
    r.call("writing/state", "GET", "/api/writing", MIA)
    r.call(
        "writing/texts", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["mia", " Papa  und   Oma ", "ÄÖÜ 123"]}
    )
    for what, texts in [
        ("empty", [" "]),
        ("empty string", [""]),
        ("letters sharp s", ["straße"]),
        ("letters accent", ["café"]),
        ("letters punctuation", ["hi!"]),
        ("lowercase umlaut", ["äpfel"]),
        ("too long", ["a" * 31]),
        ("30", ["a" * 30]),
        ("exists", ["abc", "ABC"]),
        ("exists spaced", ["a  b", "A B"]),
        ("too many", [f"w{i}" for i in range(21)]),
        ("20", [f"w{i}" for i in range(20)]),
        ("full width", ["ＭＩＡ"]),
        ("ligature", ["ﬁsch"]),
        ("combining umlaut", ["A\u0308"]),
        ("tab and newline", ["a\tb\nc"]),
        ("nbsp", ["a\u00a0b"]),
        ("zero width", ["a\u200bb"]),
        ("digits", ["0123456789"]),
        ("list empty", []),
        ("turkish i", ["ı"]),
        ("kelvin", ["\u212a"]),
        ("long s", ["ſ"]),
        ("ordinal", ["ª"]),
        ("superscript", ["x²"]),
        ("roman numeral", ["Ⅻ"]),
    ]:
        r.call(f"writing/texts {what}", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": texts})
    r.call("writing/texts item 61", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["a" * 61]})
    r.call("writing/texts 101 items", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["a"] * 101})
    r.call("writing/texts 100 items", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["a"] * 100})
    r.call("writing/texts null item", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": [None]})
    r.call("writing/texts unknown person", "PUT", "/api/players/99/writing/texts", PAPA, {"texts": []})
    r.call("writing/texts set again", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["mia", "oma"]})
    r.call("writing/parent reads", "GET", "/api/players/2/writing", PAPA)
    r.call("writing/parent reads unknown", "GET", "/api/players/99/writing", PAPA)
    for what, body in [
        ("A", {"glyph": "A"}),
        ("A again", {"glyph": "A", "key": "ignored"}),
        ("B", {"glyph": "B", "key": "k"}),
        ("no new today", {"glyph": "C"}),
        ("unknown lowercase", {"glyph": "a"}),
        ("unknown sharp s", {"glyph": "ß"}),
        ("long glyph", {"glyph": "ABC"}),
        ("empty glyph", {"glyph": ""}),
        ("two chars", {"glyph": "AB"}),
        ("key 65", {"glyph": "D", "key": "k" * 65}),
        ("day past", {"glyph": "D", "day": "2026-12-10"}),
        ("day garbage", {"glyph": "E", "day": "garbage"}),
        ("day future", {"glyph": "F", "day": "2099-01-01"}),
        ("day too old", {"glyph": "G", "day": "2020-01-01"}),
        ("day 11 long", {"glyph": "H", "day": "2026-12-100"}),
        ("day null", {"glyph": "H", "day": None}),
        ("key null", {"glyph": "H", "key": None}),
        ("day with unicode digits", {"glyph": "I", "day": "٢٠٢٦-١٢-١٠"}),
        ("day compact", {"glyph": "J", "day": "20261210"}),
        ("umlaut", {"glyph": "Ä", "day": "2026-12-09"}),
        ("digit", {"glyph": "7", "day": "2026-12-08"}),
        ("case key", {"Glyph": "K"}),
        ("case extra", {"glyph": "K", "GLYPH": "x", "Day": "2026-12-01"}),
    ]:
        r.call(f"writing/introduced {what}", "POST", "/api/writing/introduced", MIA, body)
    w = lambda key, glyph, level, clean: {"key": key, "glyph": glyph, "level": level, "clean": clean}
    r.call(
        "writing/writes", "POST", "/api/writing/writes", MIA, {"writes": [w(f"w{i}", "A", 1, True) for i in range(3)]}
    )
    r.call(
        "writing/writes again",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [w(f"w{i}", "A", 2, True) for i in range(3)]},
    )
    r.call(
        "writing/writes bumpy",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [w(f"x{i}", "B", 1, False) for i in range(4)]},
    )
    r.call(
        "writing/writes a key twice",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [w("same", "A", 2, True), w("same", "A", 2, True)]},
    )
    r.call("writing/writes wrong level", "POST", "/api/writing/writes", MIA, {"writes": [w("wl", "A", 3, True)]})
    r.call("writing/writes unknown glyph", "POST", "/api/writing/writes", MIA, {"writes": [w("wg", "Z", 1, True)]})
    r.call("writing/writes empty", "POST", "/api/writing/writes", MIA, {"writes": []})
    r.call(
        "writing/writes 51",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [w(f"m{i}", "A", 2, True) for i in range(51)]},
    )
    r.call(
        "writing/writes 50",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [w(f"n{i}", "A", 2, True) for i in range(50)]},
    )
    for what, change in [
        ("level 0", {"level": 0}),
        ("level 5", {"level": 5}),
        ("key empty", {"key": ""}),
        ("key 65", {"key": "k" * 65}),
        ("glyph empty", {"glyph": ""}),
        ("glyph 3", {"glyph": "ABC"}),
        ("clean null", {"clean": None}),
        ("level null", {"level": None}),
    ]:
        r.call(
            f"writing/writes {what}",
            "POST",
            "/api/writing/writes",
            MIA,
            {"writes": [{**w("wx", "A", 2, True), **change}]},
        )
    r.call(
        "writing/writes missing field",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [{"key": "a", "glyph": "A", "level": 1}]},
    )
    r.call(
        "writing/writes case key",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [{**w("wc", "A", 2, True), "Key": "x"}]},
    )
    r.call("writing/state ben", "GET", "/api/writing", BEN)
    r.call("writing/state final", "GET", "/api/writing", MIA)


def school(r):
    r.call("school/state", "GET", "/api/school", MIA)
    res = lambda step, *answers: {"step": step, "results": list(answers)}
    r.call(
        "school/results",
        "POST",
        "/api/school/results",
        MIA,
        {"key": "sc1", "zaehlen": res(1, True, True, True, True, True, True)},
    )
    r.call("school/results again", "POST", "/api/school/results", MIA, {"key": "sc1", "zaehlen": res(2, False)})
    r.call(
        "school/results move",
        "POST",
        "/api/school/results",
        MIA,
        {
            "key": "sc2",
            "zaehlen": res(2, True, False, True, True, True, True),
            "rechnen": res(1, True, True, True, True),
        },
    )
    r.call(
        "school/results all ladders",
        "POST",
        "/api/school/results",
        MIA,
        {
            "key": "sc3",
            **{n: res(1, True, True, False, True, True) for n in ("reimen", "muster", "zeit", "raum", "rhythmus")},
        },
    )
    r.call(
        "school/results all ladders move",
        "POST",
        "/api/school/results",
        MIA,
        {
            "key": "sc4",
            **{n: res(1, True, True, True, True, False) for n in ("reimen", "muster", "zeit", "raum", "rhythmus")},
        },
    )
    r.call("school/results old step", "POST", "/api/school/results", MIA, {"key": "sc5", "reimen": res(1, True)})
    r.call("school/results step 6 stays", "POST", "/api/school/results", MIA, {"key": "sc6", "zaehlen": res(6, True)})
    r.call("school/results null ladder", "POST", "/api/school/results", MIA, {"key": "sc7", "zaehlen": None})
    r.call("school/results only key", "POST", "/api/school/results", MIA, {"key": "sc8"})
    r.call("school/results unknown ladder", "POST", "/api/school/results", MIA, {"key": "sc9", "lesen": res(1, True)})
    r.call("school/results case extra", "POST", "/api/school/results", MIA, {"key": "sc10", "Zaehlen": res(1, True)})
    r.call("school/results case extra key", "POST", "/api/school/results", MIA, {"key": "sc11", "KEY": "x"})
    r.call("school/results only case key", "POST", "/api/school/results", MIA, {"Key": "sc12"})
    r.call(
        "school/results case inside",
        "POST",
        "/api/school/results",
        MIA,
        {"key": "sc13", "zaehlen": {"Step": 1, "results": [True]}},
    )
    r.call("school/results step 0", "POST", "/api/school/results", MIA, {"key": "sc14", "zaehlen": res(0, True)})
    r.call("school/results step 7", "POST", "/api/school/results", MIA, {"key": "sc14", "zaehlen": res(7, True)})
    r.call(
        "school/results 11 answers",
        "POST",
        "/api/school/results",
        MIA,
        {"key": "sc14", "zaehlen": res(1, *[True] * 11)},
    )
    r.call(
        "school/results 10 answers",
        "POST",
        "/api/school/results",
        MIA,
        {"key": "sc15", "zaehlen": res(1, *[True] * 10)},
    )
    r.call(
        "school/results answer not bool", "POST", "/api/school/results", MIA, {"key": "sc16", "zaehlen": res(1, None)}
    )
    r.call("school/results key empty", "POST", "/api/school/results", MIA, {"key": ""})
    r.call("school/results key 65", "POST", "/api/school/results", MIA, {"key": "k" * 65})
    r.call("school/results no key", "POST", "/api/school/results", MIA, {"zaehlen": res(1, True)})
    r.call("school/results empty list leaves", "POST", "/api/school/results", MIA, {"key": "sc17", "zaehlen": res(1)})
    for i in range(52):
        r.call(f"school/results key {i}", "POST", "/api/school/results", MIA, {"key": f"bulk{i:02d}"}, quiet=True)
    r.call("school/state after", "GET", "/api/school", MIA)
    step = lambda ladder, n: {"ladder": ladder, "step": n}
    r.call("school/parent reads", "GET", "/api/players/2/school", PAPA)
    r.call("school/parent reads unknown", "GET", "/api/players/99/school", PAPA)
    r.call("school/parent sets", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 3))
    for ladder in ("rechnen", "reimen", "muster", "zeit", "raum", "rhythmus"):
        r.call(f"school/parent sets {ladder}", "PUT", "/api/players/2/school", PAPA, step(ladder, 4))
    r.call("school/parent sets unknown ladder", "PUT", "/api/players/2/school", PAPA, step("lesen", 2))
    r.call("school/parent sets step 0", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 0))
    r.call("school/parent sets step 7", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 7))
    r.call("school/parent sets step -1", "PUT", "/api/players/2/school", PAPA, step("zaehlen", -1))
    r.call("school/parent sets step huge", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 10**30))
    r.call("school/parent sets step int64 max", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 2**63 - 1))
    r.call("school/parent sets step int64 over", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 2**63))
    r.call("school/parent sets step text", "PUT", "/api/players/2/school", PAPA, step("zaehlen", "2"))
    r.call("school/parent sets step float", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 2.0))
    r.call("school/parent sets step bool", "PUT", "/api/players/2/school", PAPA, step("zaehlen", True))
    r.call("school/parent sets step null", "PUT", "/api/players/2/school", PAPA, step("zaehlen", None))
    r.call("school/parent sets ladder 21", "PUT", "/api/players/2/school", PAPA, step("l" * 21, 2))
    r.call("school/parent sets ladder 20", "PUT", "/api/players/2/school", PAPA, step("l" * 20, 2))
    r.call("school/parent sets unknown person", "PUT", "/api/players/99/school", PAPA, step("zaehlen", 2))
    r.call("school/parent sets case", "PUT", "/api/players/2/school", PAPA, {"Ladder": "zaehlen", "Step": 2})
    r.call("school/parent sets back", "PUT", "/api/players/2/school", PAPA, step("zaehlen", 1))


def lang_rounds(r):
    """Vocabulary, listening, speaking, grammar, reading, dates: Ben's lessons."""
    r.call("vocab/state", "GET", "/api/vocab", BEN)
    words = [{"de": "der Hund", "foreign": "dog"}, {"de": " die Katze ", "foreign": " cat "}]
    r.call("vocab/create", "POST", "/api/vocab/lists", BEN, {"lang": "en", "name": "  Tiere ", "words": words})
    r.call("vocab/create fr", "POST", "/api/vocab/lists", BEN, {"lang": "fr", "name": "Les animaux", "words": words})
    for what, body in [
        ("lang de", {"lang": "de", "name": "x", "words": words}),
        ("lang null", {"lang": None, "name": "x", "words": words}),
        ("name empty", {"lang": "en", "name": "  ", "words": words}),
        ("words empty", {"lang": "en", "name": "x", "words": []}),
        ("word empty", {"lang": "en", "name": "x", "words": [{"de": " ", "foreign": "a"}]}),
        ("foreign empty", {"lang": "en", "name": "x", "words": [{"de": "a", "foreign": ""}]}),
        ("name 41", {"lang": "en", "name": "n" * 41, "words": words}),
        ("name 40", {"lang": "en", "name": "n" * 40, "words": words}),
        ("name 201", {"lang": "en", "name": "n" * 201, "words": words}),
        ("name 200 padded", {"lang": "en", "name": " " * 100 + "n" + " " * 99, "words": words}),
        ("word 61", {"lang": "en", "name": "x", "words": [{"de": "d" * 61, "foreign": "a"}]}),
        ("word 60", {"lang": "en", "name": "x", "words": [{"de": "d" * 60, "foreign": "a"}]}),
        ("word 201", {"lang": "en", "name": "x", "words": [{"de": "d" * 201, "foreign": "a"}]}),
        ("words 61", {"lang": "en", "name": "x", "words": [{"de": f"d{i}", "foreign": "a"} for i in range(61)]}),
        ("words 60", {"lang": "en", "name": "x", "words": [{"de": f"d{i}", "foreign": "a"} for i in range(60)]}),
        ("words 201", {"lang": "en", "name": "x", "words": [{"de": "d", "foreign": "a"}] * 201}),
        ("word not an object", {"lang": "en", "name": "x", "words": ["a"]}),
        ("word missing foreign", {"lang": "en", "name": "x", "words": [{"de": "a"}]}),
        ("word case", {"lang": "en", "name": "x", "words": [{"De": "a", "foreign": "b"}]}),
        ("word case extra", {"lang": "en", "name": "x", "words": [{"de": "a", "foreign": "b", "Foreign": "c"}]}),
        ("case top", {"Lang": "en", "name": "x", "words": words}),
        ("case extra top", {"lang": "en", "name": "x", "words": words, "NAME": "y"}),
        (
            "nbsp trimmed",
            {"lang": "en", "name": "\u00a0x\u00a0", "words": [{"de": "\u2003a\u2003", "foreign": "b\u3000"}]},
        ),
        ("unicode words", {"lang": "fr", "name": "Ça va", "words": [{"de": "schön", "foreign": "joli \U0001f600"}]}),
    ]:
        r.call(f"vocab/create {what}", "POST", "/api/vocab/lists", BEN, body)
    state = r.call("vocab/state after", "GET", "/api/vocab", BEN)
    first = state.json["lists"][0]["id"]
    r.call(
        "vocab/update", "PUT", f"/api/vocab/lists/{first}", BEN, {"lang": "en", "name": "Tiere 2", "words": words[:1]}
    )
    r.call(
        "vocab/update to fr", "PUT", f"/api/vocab/lists/{first}", BEN, {"lang": "fr", "name": "Tiere 3", "words": words}
    )
    r.call(
        "vocab/update other's list",
        "PUT",
        f"/api/vocab/lists/{first}",
        MIA,
        {"lang": "en", "name": "x", "words": words},
    )
    r.call("vocab/update unknown", "PUT", "/api/vocab/lists/99999", BEN, {"lang": "en", "name": "x", "words": words})
    r.call(
        "vocab/update invalid body first",
        "PUT",
        "/api/vocab/lists/99999",
        BEN,
        {"lang": "en", "name": "", "words": words},
    )
    r.call("vocab/update text id", "PUT", "/api/vocab/lists/abc", BEN, {"lang": "en", "name": "x", "words": words})
    r.call("vocab/delete other's", "DELETE", f"/api/vocab/lists/{first}", MIA)
    r.call("vocab/delete unknown", "DELETE", "/api/vocab/lists/99999", BEN)
    for i in range(30):
        r.call(
            f"vocab/fill {i}",
            "POST",
            "/api/vocab/lists",
            BEN,
            {"lang": "en", "name": f"L{i}", "words": words[:1]},
            quiet=True,
        )
    r.call("vocab/too many", "POST", "/api/vocab/lists", BEN, {"lang": "en", "name": "one more", "words": words})
    r.call(
        "vocab/update to full language",
        "PUT",
        f"/api/vocab/lists/{first}",
        BEN,
        {"lang": "en", "name": "back", "words": words},
    )
    listing = r.call("vocab/state full", "GET", "/api/vocab", BEN)
    victim = listing.json["lists"][-1]["id"]
    r.call("vocab/delete", "DELETE", f"/api/vocab/lists/{victim}", BEN)
    r.call("vocab/delete again", "DELETE", f"/api/vocab/lists/{victim}", BEN)
    r.call("vocab/now room again", "POST", "/api/vocab/lists", BEN, {"lang": "en", "name": "room", "words": words})
    for what, body in [
        (
            "ok",
            {
                "key": "vr1",
                "lang": "en",
                "answers": [
                    {"word": "en:travel:station", "right": True},
                    {"word": "en:travel:train", "right": False},
                    {"word": "fr:travel:gare", "right": True},
                    {"word": "en:own:dog|der Hund", "right": True},
                ],
            },
        ),
        ("again", {"key": "vr1", "lang": "en", "answers": [{"word": "en:travel:station", "right": True}]}),
        (
            "second round",
            {
                "key": "vr2",
                "lang": "en",
                "answers": [
                    {"word": "en:travel:station", "right": True},
                    {"word": "en:travel:train", "right": True},
                    {"word": "en:travel:station", "right": False},
                ],
            },
        ),
        ("fr", {"key": "vr3", "lang": "fr", "answers": [{"word": "fr:travel:gare", "right": True}]}),
        ("lang de", {"key": "vr4", "lang": "de", "answers": []}),
        (
            "100 answers",
            {
                "key": "vr5",
                "lang": "en",
                "answers": [{"word": f"en:own:w{i}|x", "right": i % 2 == 0} for i in range(100)],
            },
        ),
        ("101 answers", {"key": "vr6", "lang": "en", "answers": [{"word": "w", "right": True}] * 101}),
        ("word empty", {"key": "vr7", "lang": "en", "answers": [{"word": "", "right": True}]}),
        ("word 201", {"key": "vr7", "lang": "en", "answers": [{"word": "w" * 201, "right": True}]}),
        ("word 200", {"key": "vr8", "lang": "en", "answers": [{"word": "en:own:" + "w" * 193, "right": True}]}),
        ("right missing", {"key": "vr7", "lang": "en", "answers": [{"word": "x"}]}),
        ("right null", {"key": "vr7", "lang": "en", "answers": [{"word": "x", "right": None}]}),
        ("key empty", {"key": "", "lang": "en", "answers": []}),
        ("key 65", {"key": "k" * 65, "lang": "en", "answers": []}),
        ("empty answers", {"key": "vr9", "lang": "en", "answers": []}),
        ("case", {"key": "vr10", "Lang": "en", "answers": []}),
        ("case answers", {"key": "vr11", "lang": "en", "answers": [{"Word": "x", "right": True}]}),
    ]:
        r.call(f"vocab/results {what}", "POST", "/api/vocab/results", BEN, body)
    r.call("vocab/state final", "GET", "/api/vocab", BEN)
    r.call("vocab/parent reads", "GET", "/api/players/3/vocab", PAPA)
    r.call("vocab/parent reads unknown", "GET", "/api/players/99/vocab", PAPA)

    for name, route, field, items in [
        (
            "listen",
            "listen",
            "scene",
            [
                "en:travel:platform",
                "en:travel:ticket",
                "fr:travel:platform",
                "en:nope",
                "x",
                "en:",
                "EN:travel:x",
                "en:travel:platform",
            ],
        ),
        (
            "speak",
            "speak",
            "item",
            ["en:speak:ticket", "en:speak:platform", "fr:speak:x", "en:travel:ticket", "en:speak:", "x"],
        ),
        (
            "grammar",
            "grammar",
            "item",
            ["en:present-simple-continuous:1", "en:present-simple-continuous:2", "fr:x:1", "en:x", "x"],
        ),
        (
            "reading",
            "reading",
            "text",
            ["en:travel:sam", "en:travel:other", "fr:travel:x", "en:travel", "en::x", "en:a:", "x"],
        ),
        ("dates", "dates", "kind", ["en:clock", "en:calendar", "fr:clock", "en:", "en:a:b", "x", "en:clock"]),
    ]:
        right = lambda i: (i % 2 == 0) if route != "reading" else i % 5
        r.call(f"{name}/state", "GET", f"/api/{route}", BEN)
        r.call(f"{name}/state child", "GET", f"/api/{route}", MIA)
        r.call(f"{name}/state without login", "GET", f"/api/{route}")
        for i, key in enumerate(["a", "b"]):
            r.call(
                f"{name}/results {key}",
                "POST",
                f"/api/{route}/results",
                BEN,
                {
                    "key": f"{route}-{key}",
                    "lang": "en",
                    "answers": [{field: x, "right": right(j)} for j, x in enumerate(items)],
                },
            )
        r.call(
            f"{name}/results again",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-a", "lang": "en", "answers": [{field: items[0], "right": right(1)}]},
        )
        r.call(
            f"{name}/results fr",
            "POST",
            f"/api/{route}/results",
            BEN,
            {
                "key": f"{route}-c",
                "lang": "fr",
                "answers": [{field: x, "right": right(j)} for j, x in enumerate(items)],
            },
        )
        r.call(
            f"{name}/results lang de",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-d", "lang": "de", "answers": []},
        )
        r.call(
            f"{name}/results lang case",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-d", "lang": "EN", "answers": []},
        )
        r.call(
            f"{name}/results empty",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-e", "lang": "en", "answers": []},
        )
        limit = {"listen": 20, "speak": 20, "grammar": 40, "reading": 5, "dates": 40}[route]
        r.call(
            f"{name}/results over the limit",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-f", "lang": "en", "answers": [{field: "en:x:y", "right": right(0)}] * (limit + 1)},
        )
        r.call(
            f"{name}/results at the limit",
            "POST",
            f"/api/{route}/results",
            BEN,
            {
                "key": f"{route}-g",
                "lang": "en",
                "answers": [{field: f"en:travel:{i}", "right": right(0)} for i in range(limit)],
            },
        )
        r.call(
            f"{name}/results item empty",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-h", "lang": "en", "answers": [{field: "", "right": right(0)}]},
        )
        r.call(
            f"{name}/results item long",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-h", "lang": "en", "answers": [{field: "x" * 201, "right": right(0)}]},
        )
        r.call(
            f"{name}/results right missing",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-h", "lang": "en", "answers": [{field: "x"}]},
        )
        r.call(
            f"{name}/results right null",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-h", "lang": "en", "answers": [{field: "x", "right": None}]},
        )
        r.call(
            f"{name}/results key empty", "POST", f"/api/{route}/results", BEN, {"key": "", "lang": "en", "answers": []}
        )
        r.call(
            f"{name}/results key 65",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": "k" * 65, "lang": "en", "answers": []},
        )
        r.call(
            f"{name}/results lang missing", "POST", f"/api/{route}/results", BEN, {"key": f"{route}-i", "answers": []}
        )
        r.call(
            f"{name}/results case",
            "POST",
            f"/api/{route}/results",
            BEN,
            {"key": f"{route}-j", "lang": "en", "answers": [], "Lang": "fr", "KEY": "z"},
        )
        r.call(
            f"{name}/results by a child",
            "POST",
            f"/api/{route}/results",
            MIA,
            {"key": f"{route}-k", "lang": "en", "answers": [{field: items[0], "right": right(1)}]},
        )
        if route == "reading":
            r.call(
                f"{name}/results right 5",
                "POST",
                f"/api/{route}/results",
                BEN,
                {"key": f"{route}-l", "lang": "en", "answers": [{field: "en:a:b", "right": 5}]},
            )
            r.call(
                f"{name}/results right -1",
                "POST",
                f"/api/{route}/results",
                BEN,
                {"key": f"{route}-l", "lang": "en", "answers": [{field: "en:a:b", "right": -1}]},
            )
            r.call(
                f"{name}/results right 4",
                "POST",
                f"/api/{route}/results",
                BEN,
                {"key": f"{route}-m", "lang": "en", "answers": [{field: "en:a:b", "right": 4}]},
            )
        r.call(f"{name}/state after", "GET", f"/api/{route}", BEN)
        r.call(f"{name}/parent reads", "GET", f"/api/players/3/{route}", PAPA)
        r.call(f"{name}/parent reads unknown", "GET", f"/api/players/99/{route}", PAPA)
        r.call(f"{name}/child reads others", "GET", f"/api/players/3/{route}", MIA)


def casing(r):
    """A key in another letter case: refused where the model forbids extra keys (the school's results, the look), ignored
    where it does not. The same for every body of every route."""
    cases = [
        ("visits", "POST", "/api/visits", MIA, {"building": "school", "stars": 0, "key": "case-v"}),
        ("free visits", "POST", "/api/free-visits", MIA, {"building": "ausmalen", "key": "case-f"}),
        ("stickers seen", "POST", "/api/stickers/seen", MIA, {"ids": []}),
        ("plays", "POST", "/api/plays", MIA, {"building": "arcade", "key": "case-p"}),
        ("playtime", "POST", "/api/playtime", MIA, {"seconds": 1}),
        ("rules", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": None}),
        (
            "look",
            "PUT",
            "/api/look",
            MIA,
            {"look": {"body": "#ff9a3c", "hair": "spiky", "hairColor": "#222222", "glasses": "none"}},
        ),
        ("worn", "PUT", "/api/worn", MIA, {"worn": {}}),
        ("buy", "POST", "/api/shop/buy", MIA, {"item": "nope", "key": "case-b"}),
        ("placed", "PUT", "/api/room/placed", MIA, {"placed": {}}),
        ("moebel", "POST", "/api/moebel/buy", MIA, {"item": "nope", "key": "case-m"}),
        ("writes", "POST", "/api/writing/writes", MIA, {"writes": []}),
        ("introduced", "POST", "/api/writing/introduced", MIA, {"glyph": "A"}),
        ("texts", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["mia"]}),
        (
            "school results",
            "POST",
            "/api/school/results",
            MIA,
            {"key": "case-s", "zaehlen": {"step": 1, "results": []}},
        ),
        ("school step", "PUT", "/api/players/2/school", PAPA, {"ladder": "zaehlen", "step": 1}),
        ("vocab results", "POST", "/api/vocab/results", BEN, {"key": "case-vr", "lang": "en", "answers": []}),
        ("listen results", "POST", "/api/listen/results", BEN, {"key": "case-l", "lang": "en", "answers": []}),
        ("speak results", "POST", "/api/speak/results", BEN, {"key": "case-sp", "lang": "en", "answers": []}),
        ("grammar results", "POST", "/api/grammar/results", BEN, {"key": "case-g", "lang": "en", "answers": []}),
        ("reading results", "POST", "/api/reading/results", BEN, {"key": "case-r", "lang": "en", "answers": []}),
        ("dates results", "POST", "/api/dates/results", BEN, {"key": "case-d", "lang": "en", "answers": []}),
        (
            "film",
            "POST",
            "/api/films",
            PAPA,
            {"url": "https://youtu.be/caseCASE123", "title": "t", "level": "kindergarten"},
        ),
        ("painting", "PUT", "/api/paintings/case1", MIA, {"image": url("png", png()), "thumb": url("png", png())}),
        ("choose", "POST", "/api/local/choose", None, {"id": 2}),
    ]
    for name, method, path, who, body in cases:
        r.call(f"case/{name} as sent", method, path, who, body)
        for key in list(body):
            for variant in (key.upper(), key.capitalize(), key.title()):
                if variant == key:
                    continue
                r.call(f"case/{name} extra {variant}", method, path, who, {**body, variant: body[key]})
                r.call(
                    f"case/{name} only {variant}",
                    method,
                    path,
                    who,
                    {variant if k == key else k: v for k, v in body.items()},
                )
    r.call(
        "case/school forbids extra",
        "POST",
        "/api/school/results",
        MIA,
        {"key": "case-s2", "zaehlen": {"step": 1, "results": []}, "Zaehlen": None},
    )
    r.call(
        "case/look forbids extra",
        "PUT",
        "/api/look",
        MIA,
        {"look": {"body": "#ff9a3c", "hair": "spiky", "hairColor": "#222222", "glasses": "none", "HAIRCOLOR": "x"}},
    )
    r.call(
        "case/look forbids camel",
        "PUT",
        "/api/look",
        MIA,
        {
            "look": {
                "body": "#ff9a3c",
                "hair": "spiky",
                "haircolor": "#222222",
                "glasses": "none",
                "hairColor": "#222222",
            }
        },
    )
    r.call(
        "case/visits ignores extra",
        "POST",
        "/api/visits",
        MIA,
        {"building": "school", "stars": 0, "key": "case-v2", "STARS": 99, "Building": "x"},
    )
    r.call(
        "case/rules ignores extra",
        "PUT",
        "/api/players/2",
        PAPA,
        {"daily_goal": 2, "play_minutes": None, "Daily_Goal": 5},
    )


def session_mode(run):
    edge(run)
    login(run)
    history(run.targets)
    game(run)
    stickers(run)
    shops(run)
    films(run)
    paintings(run)
    writing(run)
    school(run)
    lang_rounds(run)
    casing(run)
    capture_types(run)
    finals(run)
    run.rows()


FINAL_READS = [
    ("GET", "/api/state", MIA),
    ("GET", "/api/state", BEN),
    ("GET", "/api/state", OMA),
    ("GET", "/api/wardrobe", MIA),
    ("GET", "/api/wardrobe", BEN),
    ("GET", "/api/room", MIA),
    ("GET", "/api/films", MIA),
    ("GET", "/api/paintings", MIA),
    ("GET", "/api/writing", MIA),
    ("GET", "/api/school", MIA),
    ("GET", "/api/vocab", BEN),
    ("GET", "/api/listen", BEN),
    ("GET", "/api/speak", BEN),
    ("GET", "/api/grammar", BEN),
    ("GET", "/api/reading", BEN),
    ("GET", "/api/dates", BEN),
    ("GET", "/api/players", PAPA),
    ("GET", "/api/stickers", MIA),
    ("GET", "/api/stickers", BEN),
    ("GET", "/api/logbook?days=31", MIA),
    ("GET", "/api/logbook?days=31", BEN),
    ("GET", "/api/players/2/diary?days=31", PAPA),
    ("GET", "/api/players/3/vocab", PAPA),
    ("GET", "/api/players/2/school", PAPA),
    ("GET", "/api/players/2/writing", PAPA),
    ("GET", "/api/me", MIA),
]


# What the frontend's src/services/api.ts says each answer is: the answers are checked against these by TypeScript itself
# (scripts/compare-api-types.sh)
TYPED = [
    ("Me", "GET", "/api/me", None, None),
    ("Me", "GET", "/api/me", MIA, None),
    ("Me", "GET", "/api/me", PAPA, None),
    ("ServerState", "GET", "/api/state", MIA, None),
    ("ServerState", "GET", "/api/state", BEN, None),
    (
        "{ state: ServerState; goal_reached_now: boolean; stickers?: string[] }",
        "POST",
        "/api/visits",
        MIA,
        {"building": "school", "stars": 0, "key": "ty-v"},
    ),
    ("{ stickers: string[] }", "POST", "/api/free-visits", MIA, {"building": "ausmalen", "key": "ty-f"}),
    ("StickerRow[]", "GET", "/api/stickers", MIA, None),
    ("StickerRow[]", "GET", "/api/stickers", BEN, None),
    ("LogDay[]", "GET", "/api/logbook?days=31", MIA, None),
    ("LogDay[]", "GET", "/api/logbook?days=31", BEN, None),
    ("{ days: LogDay[]; stickers: StickerRow[] }", "GET", "/api/players/2/diary?days=31", PAPA, None),
    ("{ state: ServerState }", "POST", "/api/plays", MIA, {"building": "arcade", "key": "p1"}),
    ("ServerState", "POST", "/api/playtime", MIA, {"seconds": 1}),
    ("PlayerRow[]", "GET", "/api/players", PAPA, None),
    ("ServerState", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": None}),
    ("Film[]", "GET", "/api/films", MIA, None),
    ("Film", "POST", "/api/films", PAPA, {"url": "https://youtu.be/typetypetyp", "title": "t", "level": "oberstufe"}),
    ("PaintingRow[]", "GET", "/api/paintings", MIA, None),
    ("PaintingRow", "PUT", "/api/paintings/ty1", MIA, {"image": url("png", png()), "thumb": url("png", png())}),
    ("WardrobeState", "GET", "/api/wardrobe", MIA, None),
    ("WardrobeState", "GET", "/api/wardrobe", BEN, None),
    (
        "WardrobeState",
        "PUT",
        "/api/look",
        MIA,
        {"look": {"body": "#ff9a3c", "hair": "spiky", "hairColor": "#222222", "glasses": "none"}},
    ),
    ("WardrobeState", "PUT", "/api/worn", MIA, {"worn": {"head": "schleife"}}),
    (
        "{ state: ServerState; wardrobe: WardrobeState }",
        "POST",
        "/api/shop/buy",
        MIA,
        {"item": "perlenkette", "key": "ty-b"},
    ),
    ("RoomState", "GET", "/api/room", MIA, None),
    ("RoomState", "PUT", "/api/room/placed", MIA, {"placed": {"bild": "sonnenbild"}}),
    ("{ state: ServerState; room: RoomState }", "POST", "/api/moebel/buy", MIA, {"item": "teppichrund", "key": "ty-m"}),
    ("WritingState", "GET", "/api/writing", MIA, None),
    ("WritingState", "GET", "/api/players/2/writing", PAPA, None),
    ("WritingState", "POST", "/api/writing/writes", MIA, {"writes": []}),
    ("WritingState", "POST", "/api/writing/introduced", MIA, {"glyph": "A", "key": "k"}),
    ("WritingState", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["mia"]}),
    ("SchoolState", "GET", "/api/school", MIA, None),
    ("SchoolState", "GET", "/api/players/2/school", PAPA, None),
    ("SchoolState", "POST", "/api/school/results", MIA, {"key": "ty-s"}),
    ("SchoolState", "PUT", "/api/players/2/school", PAPA, {"ladder": "zaehlen", "step": 1}),
    ("VocabState", "GET", "/api/vocab", BEN, None),
    ("VocabState", "GET", "/api/players/3/vocab", PAPA, None),
    (
        "VocabList",
        "POST",
        "/api/vocab/lists",
        BEN,
        {"lang": "fr", "name": "types", "words": [{"de": "a", "foreign": "b"}]},
    ),
    ("VocabState", "POST", "/api/vocab/results", BEN, {"key": "ty-vr", "lang": "en", "answers": []}),
    ("ListenState", "GET", "/api/listen", BEN, None),
    ("ListenState", "GET", "/api/players/3/listen", PAPA, None),
    ("ListenState", "POST", "/api/listen/results", BEN, {"key": "ty-l", "lang": "en", "answers": []}),
    ("SpeakState", "GET", "/api/speak", BEN, None),
    ("SpeakState", "GET", "/api/players/3/speak", PAPA, None),
    ("SpeakState", "POST", "/api/speak/results", BEN, {"key": "ty-sp", "lang": "en", "answers": []}),
    ("GrammarState", "GET", "/api/grammar", BEN, None),
    ("GrammarState", "GET", "/api/players/3/grammar", PAPA, None),
    ("GrammarState", "POST", "/api/grammar/results", BEN, {"key": "ty-g", "lang": "en", "answers": []}),
    ("ReadingState", "GET", "/api/reading", BEN, None),
    ("ReadingState", "GET", "/api/players/3/reading", PAPA, None),
    ("ReadingState", "POST", "/api/reading/results", BEN, {"key": "ty-r", "lang": "en", "answers": []}),
    ("DatesState", "GET", "/api/dates", BEN, None),
    ("DatesState", "GET", "/api/players/3/dates", PAPA, None),
    ("DatesState", "POST", "/api/dates/results", BEN, {"key": "ty-d", "lang": "en", "answers": []}),
]


def capture_types(run):
    """The answers by the TypeScript type the frontend gives them, for each backend: scripts/compare-api-types.sh."""
    captured = {t.name: [] for t in run.targets}
    for name, method, path, who, body in TYPED:
        if path.endswith("/buy"):
            age_buys(run.targets)
        run.call(f"types/{method} {path}", method, path, who, body)
        for target, answer in zip(run.targets, run.all):
            captured[target.name].append(
                {"type": name, "route": f"{method} {path}", "status": answer.status, "body": answer.json}
            )
    for target in run.targets:
        (run.state / f"types-{target.name}.json").write_text(json.dumps(captured[target.name]))


def finals(run):
    """What everything reads like at the end: kept for the swap, which must read the same."""
    kept = {}
    for method, path, who in FINAL_READS:
        answer = run.call(f"final {path} {who}", method, path, who)
        kept[f"{path} {who}"] = answer.json
    # the answers of the paintings' bytes
    for who in (MIA,):
        listing = run.call("final paintings", "GET", "/api/paintings", who).json
        for painting in listing[:3]:
            for part in ("image", "thumb"):
                answer = run.call(
                    f"final painting {painting['id']} {part}", "GET", f"/api/paintings/{painting['id']}/{part}", who
                )
                kept[f"painting {painting['id']} {part}"] = base64.b64encode(answer.body).decode()
    (run.state / "final.json").write_text(json.dumps(kept))


def swapped_mode(run):
    kept = json.loads((run.state / "final.json").read_text())
    # Everything is read again: the same as before (volatile values fuzzy as always)
    for method, path, who in FINAL_READS:
        answer = run.call(f"swapped {path} {who}", method, path, who)
        if method == "GET" and "/api/me" not in path:
            before = kept[f"{path} {who}"]
            problems = differences(before, answer.json)
            # a time of today's answers moves on; a day that changed is not an error of the backends
            problems = [p for p in problems if "retry_after" not in p]
            if problems:
                run.record(f"swapped read back {path} {who}", problems)
    for who in (MIA,):
        listing = run.call("swapped paintings", "GET", "/api/paintings", who).json
        for painting in listing[:3]:
            for part in ("image", "thumb"):
                answer = run.call(
                    f"swapped painting {painting['id']} {part}", "GET", f"/api/paintings/{painting['id']}/{part}", who
                )
                if base64.b64encode(answer.body).decode() != kept[f"painting {painting['id']} {part}"]:
                    run.record(
                        f"swapped painting bytes {painting['id']}", ["the bytes differ from the first session's"]
                    )
    run.rows()  # reading changes some rows (awards, gifts): still equal
    # more changes, on the other's data
    earn(run, "swapped/visit", MIA, "yoga", 2, "sw1")
    run.call("swapped/visit again", "POST", "/api/visits", MIA, {"building": "yoga", "stars": 2, "key": "sw1"})
    run.call("swapped/visit too soon", "POST", "/api/visits", MIA, {"building": "yoga", "stars": 9, "key": "sw1b"})
    run.call(
        "swapped/visit key of the other's", "POST", "/api/visits", MIA, {"building": "yoga", "stars": 2, "key": "b0"}
    )
    run.call("swapped/play", "POST", "/api/plays", MIA, {"building": "schlange", "key": "sw2"})
    run.call("swapped/playtime", "POST", "/api/playtime", MIA, {"seconds": 5})
    run.call("swapped/free visit", "POST", "/api/free-visits", MIA, {"building": "ausmalen", "key": "sw3"})
    run.call(
        "swapped/school results",
        "POST",
        "/api/school/results",
        MIA,
        {"key": "sc1", "zaehlen": {"step": 3, "results": [True]}},
    )
    run.call(
        "swapped/school results new",
        "POST",
        "/api/school/results",
        MIA,
        {"key": "sw-sc", "zaehlen": {"step": 3, "results": [True, True]}},
    )
    run.call(
        "swapped/writing",
        "POST",
        "/api/writing/writes",
        MIA,
        {"writes": [{"key": "sw-w", "glyph": "A", "level": 2, "clean": True}]},
    )
    run.call(
        "swapped/vocab results",
        "POST",
        "/api/vocab/results",
        BEN,
        {"key": "sw-v", "lang": "en", "answers": [{"word": "en:travel:station", "right": True}]},
    )
    run.call(
        "swapped/vocab results again of the other's",
        "POST",
        "/api/vocab/results",
        BEN,
        {"key": "vr1", "lang": "en", "answers": [{"word": "en:travel:station", "right": True}]},
    )
    run.call(
        "swapped/listen results",
        "POST",
        "/api/listen/results",
        BEN,
        {"key": "sw-l", "lang": "en", "answers": [{"scene": "en:travel:platform", "right": True}]},
    )
    run.call(
        "swapped/reading results",
        "POST",
        "/api/reading/results",
        BEN,
        {"key": "sw-r", "lang": "en", "answers": [{"text": "en:travel:sam", "right": 2}]},
    )
    run.call(
        "swapped/dates results",
        "POST",
        "/api/dates/results",
        BEN,
        {"key": "sw-d", "lang": "en", "answers": [{"kind": "en:clock", "right": False}]},
    )
    run.call(
        "swapped/speak results",
        "POST",
        "/api/speak/results",
        BEN,
        {"key": "sw-s", "lang": "en", "answers": [{"item": "en:speak:ticket", "right": True}]},
    )
    run.call(
        "swapped/grammar results",
        "POST",
        "/api/grammar/results",
        BEN,
        {"key": "sw-g", "lang": "en", "answers": [{"item": "en:present-simple-continuous:1", "right": True}]},
    )
    run.call(
        "swapped/painting", "PUT", "/api/paintings/sw1", MIA, {"image": url("png", png()), "thumb": url("jpeg", jpeg())}
    )
    run.call("swapped/painting delete", "DELETE", "/api/paintings/f10", MIA)
    run.call("swapped/painting list", "GET", "/api/paintings", MIA)
    run.call("swapped/film", "POST", "/api/films", PAPA, {"url": "https://youtu.be/swapswapswa", "title": "swapped"})
    run.call("swapped/film delete", "DELETE", "/api/films/3", PAPA)
    run.call("swapped/film list", "GET", "/api/films", MIA)
    run.call(
        "swapped/vocab update",
        "PUT",
        "/api/vocab/lists/1",
        BEN,
        {"lang": "en", "name": "swapped", "words": [{"de": "a", "foreign": "b"}]},
    )
    run.call("swapped/vocab delete", "DELETE", "/api/vocab/lists/2", BEN)
    run.call(
        "swapped/vocab create",
        "POST",
        "/api/vocab/lists",
        BEN,
        {"lang": "fr", "name": "swapped", "words": [{"de": "a", "foreign": "b"}]},
    )
    run.call("swapped/texts", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": ["swapped"]})
    run.call("swapped/step", "PUT", "/api/players/2/school", PAPA, {"ladder": "reimen", "step": 2})
    run.call("swapped/rules", "PUT", "/api/players/2", PAPA, {"daily_goal": 3, "play_minutes": 90, "stars": 70})
    run.call(
        "swapped/look",
        "PUT",
        "/api/look",
        MIA,
        {"look": {"body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "star"}},
    )
    run.call("swapped/worn", "PUT", "/api/worn", MIA, {"worn": {"head": "blumenkranz"}})
    run.call("swapped/buy", "POST", "/api/shop/buy", MIA, {"item": "kleid", "key": "sw-buy"})
    run.call("swapped/buy owned", "POST", "/api/shop/buy", MIA, {"item": "kleid", "key": "sw-buy2"})
    run.call("swapped/buy again", "POST", "/api/shop/buy", MIA, {"item": "kleid", "key": "sw-buy"})
    run.call("swapped/buy kept key of the other's", "POST", "/api/shop/buy", MIA, {"item": "umhang", "key": "s5"})
    age_buys(run.targets)
    run.call("swapped/moebel", "POST", "/api/moebel/buy", MIA, {"item": "pilzlampe", "key": "sw-m"})
    run.call("swapped/room", "PUT", "/api/room/placed", MIA, {"placed": {"lampe": "pilzlampe"}})
    run.call("swapped/stickers", "GET", "/api/stickers", MIA)
    run.call("swapped/logbook", "GET", "/api/logbook?days=31", MIA)
    run.call("swapped/state", "GET", "/api/state", MIA)
    run.call("swapped/players", "GET", "/api/players", PAPA)
    run.rows()


# --- the hub ------------------------------------------------------------------------------------------------------


class Hub:
    """A stand-in for the family hub (the two calls the apps make): /api/session and /api/apps/<key>/people."""

    def __init__(self, bind):
        self.people = {}
        self.access = set()
        self.renewing = set()
        self.down = False
        self.requests = []
        self.next_id = 11
        outer = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_GET(self):
                outer.requests.append(
                    (self.path, self.headers.get("Authorization"), self.headers.get("Cf-Connecting-Ip"))
                )
                if outer.down:
                    self.connection.close()
                    return
                status, body = outer.answer(self.path, dict(self.headers))
                data = json.dumps(body).encode()
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

        host, port = bind.rsplit(":", 1)
        self.server = http.server.ThreadingHTTPServer((host, int(port)), Handler)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def add(self, name, role, access=True, color=None):
        self.people[name] = {"id": self.next_id, "name": name, "role": role, "color": color, "language": "de"}
        self.next_id += 1
        if access:
            self.access.add(name)

    def caller(self, headers):
        scheme, _, sent = headers.get("Authorization", "").partition(" ")
        sent = sent if scheme.lower() == "bearer" else None
        return next((n for n in self.people if sent == f"tok-{n}"), None)

    def answer(self, path, headers):
        from urllib.parse import parse_qs, urlsplit

        url_ = urlsplit(path)
        who = self.caller(headers)
        if url_.path == "/api/session":
            if who is None:
                return 200, {"valid": False, "person": None}
            app = parse_qs(url_.query).get("app", [None])[0]
            answer = {"valid": True, "person": self.people[who], "renew": who in self.renewing}
            if app is not None:
                answer["access"] = app == "brightville" and who in self.access
            return 200, answer
        if url_.path == "/api/apps/brightville/people":
            if who is None:
                return 401, None
            if who not in self.access:
                return 403, None
            return 200, [self.people[n] for n in sorted(self.access, key=str.casefold)]
        return 404, None


def hub_mode(run, hub):
    hub.add("Papa", "PARENT", color="#3366cc")
    hub.add("Mia", "CHILD", color="#ff66aa")
    hub.add("Ben", "CHILD")
    hub.add("Nora", "CHILD", access=False)
    hub.add("Oma", "PARENT")
    hub.renewing.add("Ben")
    run.call("hub/health", "GET", "/health")
    run.call("hub/me without login", "GET", "/api/me")
    run.call("hub/me", "GET", "/api/me", hub="Mia")
    run.call("hub/me bearer", "GET", "/api/me", headers={"Authorization": "Bearer tok-Mia"})
    run.call("hub/me bearer lower case", "GET", "/api/me", headers={"Authorization": "bearer tok-Papa"})
    run.call("hub/me bearer empty", "GET", "/api/me", headers={"Authorization": "Bearer "})
    run.call("hub/me basic", "GET", "/api/me", headers={"Authorization": "Basic dG9rLU1pYQ=="})
    run.call("hub/me bad token", "GET", "/api/me", cookie="hub_session=nonsense")
    run.call(
        "hub/me cookie and bearer",
        "GET",
        "/api/me",
        cookie="hub_session=nonsense",
        headers={"Authorization": "Bearer tok-Mia"},
    )
    run.call("hub/me no access", "GET", "/api/me", hub="Nora")
    run.call("hub/state without login", "GET", "/api/state")
    run.call("hub/state bad token", "GET", "/api/state", cookie="hub_session=nonsense")
    run.call("hub/state no access", "GET", "/api/state", hub="Nora")
    run.call("hub/state", "GET", "/api/state", hub="Mia")
    run.call("hub/state csrf", "POST", "/api/playtime", hub="Mia", body={"seconds": 3}, csrf=False)
    run.call("hub/playtime", "POST", "/api/playtime", hub="Mia", body={"seconds": 3})
    run.call("hub/renew", "GET", "/api/state", hub="Ben")
    run.call("hub/renew on a refusal", "GET", "/api/players", hub="Ben")
    run.call("hub/choose is not found", "POST", "/api/local/choose", body={"id": 12})
    run.call("hub/choose is not found without csrf", "POST", "/api/local/choose", body={"id": 12}, csrf=False)
    run.call("hub/local cookie is no login", "GET", "/api/state", who=12)
    run.call("hub/tunnel", "GET", "/api/state", hub="Mia", headers={"Cf-Connecting-Ip": "203.0.113.7"})
    run.call("hub/players child", "GET", "/api/players", hub="Mia")
    run.call("hub/players", "GET", "/api/players", hub="Papa")
    run.call("hub/players again", "GET", "/api/players", hub="Oma")
    # the hub changes: the copy of the people is kept for a minute, so both still show the first list
    hub.add("Zoe", "CHILD")
    hub.access.discard("Ben")
    run.call("hub/players after the hub changed (cached)", "GET", "/api/players", hub="Papa")
    run.call("hub/rules", "PUT", "/api/players/12", hub="Papa", body={"daily_goal": 2, "play_minutes": 20, "stars": 12})
    run.call("hub/rules unknown", "PUT", "/api/players/99", hub="Papa", body={"daily_goal": 2, "play_minutes": 20})
    run.call(
        "hub/rules local-mode number", "PUT", "/api/players/2", hub="Papa", body={"daily_goal": 2, "play_minutes": 20}
    )
    run.call("hub/diary", "GET", "/api/players/12/diary", hub="Papa")
    run.call("hub/visit", "POST", "/api/visits", hub="Mia", body={"building": "farblabor", "stars": 1, "key": "h1"})
    run.call("hub/paintings", "GET", "/api/paintings", hub="Mia")
    run.call("hub/ben lost access (cached for a minute)", "GET", "/api/state", hub="Ben")
    run.call("hub/zoe is new", "GET", "/api/state", hub="Zoe")
    # a login the hub had seen: kept while the hub does not answer; a new one is refused
    hub.down = True
    run.call("hub/down, a known login", "GET", "/api/state", hub="Mia")
    run.call("hub/down, a known login parents", "GET", "/api/players", hub="Papa")
    run.call("hub/down, a login not seen before", "GET", "/api/state", hub="Oma")
    run.call("hub/down, a made-up login", "GET", "/api/state", cookie="hub_session=nonsense2")
    run.call("hub/down, no login", "GET", "/api/state")
    run.call("hub/down, me", "GET", "/api/me", hub="Papa")
    run.call("hub/down, me unknown", "GET", "/api/me", cookie="hub_session=nonsense3")
    run.call("hub/down, health", "GET", "/health")
    hub.down = False
    run.call("hub/back, a login not seen before", "GET", "/api/state", hub="Oma")
    run.call("hub/back, me", "GET", "/api/me", hub="Oma")
    run.rows()


def people_mode(run):
    """LOCAL_PEOPLE read as it is: blanks, roles in any case, entries without a name or with an unknown role, more people than
    colours; hosts of a wildcard setting. The same for every person the setting makes."""
    run.call("people/me", "GET", "/api/me")
    for who in range(0, 16):
        run.call(f"people/choose {who}", "POST", "/api/local/choose", body={"id": who})
        run.call(f"people/me as {who}", "GET", "/api/me", who)
        run.call(f"people/state as {who}", "GET", "/api/state", who)
        run.call(f"people/players as {who}", "GET", "/api/players", who)
    for host in (
        "foo.example.org",
        "example.org",
        "a.b.example.org",
        "EXACT.example.com",
        "exact.example.com:8087",
        "xexample.org",
        ".example.org",
        "mixed.case.org",
        "Mixed.Case.Org",
        "www.exact.example.com",
        "www.foo.example.org",
        "evil.org",
        "localhost",
        "backend",
        "127.0.0.1:1",
    ):
        run.call(f"people/host {host}", "GET", "/health", host=host)
        run.call(f"people/host redirect {host}", "GET", "/api/me?x=1", host=host)
    run.rows()


def bare_mode(run):
    run.call("bare/health", "GET", "/health")
    run.call("bare/me", "GET", "/api/me")
    run.call("bare/me with cookie", "GET", "/api/me", MIA)
    run.call("bare/state", "GET", "/api/state", MIA)
    run.call("bare/state without login", "GET", "/api/state")
    run.call("bare/state without csrf", "POST", "/api/playtime", MIA, {"seconds": 1}, csrf=False)
    run.call("bare/choose", "POST", "/api/local/choose", body={"id": 1})
    run.call("bare/choose without csrf", "POST", "/api/local/choose", body={"id": 1}, csrf=False)
    run.call("bare/choose invalid body", "POST", "/api/local/choose", body={})
    run.call("bare/players", "GET", "/api/players", PAPA)
    run.call("bare/films", "GET", "/api/films", PAPA)
    run.call("bare/paintings", "GET", "/api/paintings", PAPA)
    run.call("bare/tunnel", "GET", "/api/me", headers={"Cf-Connecting-Ip": "203.0.113.7"})
    run.call("bare/404", "GET", "/api/nope")
    run.rows()


# --- strict: what Pydantic coerces -----------------------------------------------------------------------------------


def strict_mode(run):
    """Bodies Pydantic's lax mode accepts and Huma refuses. Not failures: each answer pair is written down and the report
    says whether the frontend sends any of them (it must not)."""
    run.call(
        "strict/setup rules",
        "PUT",
        "/api/players/3",
        PAPA,
        {"daily_goal": 2, "play_minutes": None, "stars": 20, "level": "oberstufe"},
    )
    run.call(
        "strict/setup rules mia", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": None, "stars": 20}
    )
    probes = [
        ("choose id as text", "POST", "/api/local/choose", None, {"id": "2"}),
        ("choose id 2.0", "POST", "/api/local/choose", None, {"id": 2.0}),
        ("choose id true", "POST", "/api/local/choose", None, {"id": True}),
        ("visit stars as text", "POST", "/api/visits", MIA, {"building": "school", "stars": "0", "key": "z1"}),
        ("visit stars 0.0", "POST", "/api/visits", MIA, {"building": "school", "stars": 0.0, "key": "z2"}),
        ("visit stars false", "POST", "/api/visits", MIA, {"building": "school", "stars": False, "key": "z3"}),
        ("visit stars 1.5", "POST", "/api/visits", MIA, {"building": "school", "stars": 1.5, "key": "z4"}),
        ("visit stars 1e0", "POST", "/api/visits", MIA, {"building": "school", "stars": 1e0, "key": "z5"}),
        ("visit key number", "POST", "/api/visits", MIA, {"building": "school", "stars": 0, "key": 5}),
        ("visit building number", "POST", "/api/visits", MIA, {"building": 5, "stars": 0, "key": "z6"}),
        ("playtime as text", "POST", "/api/playtime", MIA, {"seconds": "5"}),
        ("playtime 5.0", "POST", "/api/playtime", MIA, {"seconds": 5.0}),
        ("playtime true", "POST", "/api/playtime", MIA, {"seconds": True}),
        ("rules goal as text", "PUT", "/api/players/2", PAPA, {"daily_goal": "2", "play_minutes": None}),
        ("rules goal 2.0", "PUT", "/api/players/2", PAPA, {"daily_goal": 2.0, "play_minutes": None}),
        ("rules minutes as text", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": "30"}),
        ("rules stars as text", "PUT", "/api/players/2", PAPA, {"daily_goal": 2, "play_minutes": None, "stars": "20"}),
        (
            "write clean 1",
            "POST",
            "/api/writing/writes",
            MIA,
            {"writes": [{"key": "z", "glyph": "Z", "level": 1, "clean": 1}]},
        ),
        (
            "write clean text",
            "POST",
            "/api/writing/writes",
            MIA,
            {"writes": [{"key": "z", "glyph": "Z", "level": 1, "clean": "true"}]},
        ),
        (
            "write clean yes",
            "POST",
            "/api/writing/writes",
            MIA,
            {"writes": [{"key": "z", "glyph": "Z", "level": 1, "clean": "yes"}]},
        ),
        (
            "write level as text",
            "POST",
            "/api/writing/writes",
            MIA,
            {"writes": [{"key": "z", "glyph": "Z", "level": "1", "clean": True}]},
        ),
        (
            "write level 1.0",
            "POST",
            "/api/writing/writes",
            MIA,
            {"writes": [{"key": "z", "glyph": "Z", "level": 1.0, "clean": True}]},
        ),
        (
            "school step as text",
            "POST",
            "/api/school/results",
            MIA,
            {"key": "z7", "zaehlen": {"step": "9", "results": []}},
        ),
        ("school result 1", "POST", "/api/school/results", MIA, {"key": "z8", "zaehlen": {"step": 9, "results": [1]}}),
        (
            "vocab right 1",
            "POST",
            "/api/vocab/results",
            BEN,
            {"key": "z9", "lang": "en", "answers": [{"word": "x", "right": 1}]},
        ),
        (
            "vocab right text",
            "POST",
            "/api/vocab/results",
            BEN,
            {"key": "z10", "lang": "en", "answers": [{"word": "x", "right": "true"}]},
        ),
        (
            "vocab right 0",
            "POST",
            "/api/vocab/results",
            BEN,
            {"key": "z11", "lang": "en", "answers": [{"word": "x", "right": 0}]},
        ),
        (
            "listen right text",
            "POST",
            "/api/listen/results",
            BEN,
            {"key": "z12", "lang": "en", "answers": [{"scene": "x", "right": "1"}]},
        ),
        (
            "speak right 1",
            "POST",
            "/api/speak/results",
            BEN,
            {"key": "z13", "lang": "en", "answers": [{"item": "x", "right": 1}]},
        ),
        (
            "grammar right 1",
            "POST",
            "/api/grammar/results",
            BEN,
            {"key": "z14", "lang": "en", "answers": [{"item": "x", "right": 1}]},
        ),
        (
            "reading right text",
            "POST",
            "/api/reading/results",
            BEN,
            {"key": "z15", "lang": "en", "answers": [{"text": "x", "right": "2"}]},
        ),
        (
            "reading right 2.0",
            "POST",
            "/api/reading/results",
            BEN,
            {"key": "z16", "lang": "en", "answers": [{"text": "x", "right": 2.0}]},
        ),
        (
            "reading right true",
            "POST",
            "/api/reading/results",
            BEN,
            {"key": "z17", "lang": "en", "answers": [{"text": "x", "right": True}]},
        ),
        (
            "dates right 1",
            "POST",
            "/api/dates/results",
            BEN,
            {"key": "z18", "lang": "en", "answers": [{"kind": "x", "right": 1}]},
        ),
        ("texts item number", "PUT", "/api/players/2/writing/texts", PAPA, {"texts": [5]}),
        ("film title number", "POST", "/api/films", PAPA, {"url": "https://youtu.be/strictstrict", "title": 5}),
        (
            "look value number",
            "PUT",
            "/api/look",
            MIA,
            {"look": {"body": 1, "hair": "x", "hairColor": "x", "glasses": "x"}},
        ),
        ("seen ids number", "POST", "/api/stickers/seen", MIA, {"ids": [1]}),
        ("worn value number", "PUT", "/api/worn", MIA, {"worn": {"head": 1}}),
        ("buy key number", "POST", "/api/shop/buy", MIA, {"item": "kappe", "key": 5}),
        ("vocab words text", "POST", "/api/vocab/lists", BEN, {"lang": "en", "name": "x", "words": []}),
    ]
    for label, method, path, who, body in probes:
        run.call(f"strict/{label}", method, path, who, body)
    print("strict probes: every line is the Python status / Go status; DIFFERENT lines above are the ones that differ")


# --- coverage -------------------------------------------------------------------------------------------------------


def coverage_mode(state):
    sys.path.insert(0, str(ROOT / "backend"))
    os.environ.setdefault("DATABASE_URL", "sqlite:///:memory:")
    from app.main import app

    routes = {
        f"{m} {r.path}"
        for r in app.routes
        if hasattr(r, "methods") and r.methods
        for m in r.methods
        if m not in ("HEAD",)
    }
    code = 0
    for name in ("python", "go"):
        met_routes, met_refusals = set(), set()
        for file in state.glob(f"cov-{name}-*.json"):
            data = json.loads(file.read_text())
            met_routes |= set(data["routes"])
            met_refusals |= {tuple(x) for x in data["refusals"]}
        missing = sorted(routes - met_routes)
        refusals = sorted(set(REFUSALS) - met_refusals)
        print(
            f"{name}: {len(routes & met_routes)} of {len(routes)} routes met, {len(set(REFUSALS) & met_refusals)} of {len(set(REFUSALS))} refusals met"
        )
        for m in missing:
            print(f"  route not met: {m}")
        for s, c in refusals:
            print(f"  refusal not met: {s} {c}")
    return code


# --- main -------------------------------------------------------------------------------------------------------------


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("mode", choices=["session", "swapped", "hub", "bare", "people", "strict", "coverage"])
    parser.add_argument("--state", required=True)
    parser.add_argument("--python")
    parser.add_argument("--go")
    parser.add_argument("--hub", help="ip:port the stand-in hub listens on")
    args = parser.parse_args()
    state = Path(args.state)
    if args.mode == "coverage":
        sys.exit(coverage_mode(state))
    targets = [Target("python", args.python), Target("go", args.go)]
    run = Run(targets, state, args.mode)
    hub = Hub(args.hub) if args.mode == "hub" else None
    began = time.time()
    {
        "session": session_mode,
        "swapped": swapped_mode,
        "bare": bare_mode,
        "people": people_mode,
        "strict": strict_mode,
        "hub": lambda run: hub_mode(run, hub),
    }[args.mode](run)
    for target in targets:
        (state / f"cov-{target.name}-{args.mode}.json").write_text(
            json.dumps({"routes": sorted(target.routes), "refusals": sorted(target.coverage, key=str)}, default=list)
        )
    unused = [k for k in ALLOWED if k not in run.listed and any(label.startswith(k) for label in run.seen_labels)]
    for label, why in run.listed.items():
        print(f"listed  {label}: {len(why)} difference(s), e.g. {why[0][:160]}")
    for label in unused:
        print(f"UNUSED line in ALLOWED: {label}")
        run.failed.append((label, ["listed but no longer different"]))
    print(
        f"{args.mode}: {run.steps} requests to each backend in {time.time() - began:.0f} s, {len(run.failed)} step(s) differ"
    )
    (state / f"result-{args.mode}.json").write_text(
        json.dumps({"steps": run.steps, "failed": run.failed, "listed": run.listed})
    )
    sys.exit(DIFFERENT if run.failed else 0)


if __name__ == "__main__":
    main()
