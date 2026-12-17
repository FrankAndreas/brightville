# Makes testdata/stored_by_python.golden: the tables after the same changes as TestWhatIsStoredIsWhatPythonWrote makes through
# the API (stored_test.go). Run from the repository root: venv/bin/python -I backend-go/internal/api/testdata/stored_by_python.py out.txt
import os, sys, tempfile, sqlite3
from datetime import datetime
from zoneinfo import ZoneInfo
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parents[4] / "backend"))
tmp = tempfile.mkdtemp()
os.environ["DATA_DIR"] = tmp
os.environ.pop("DATABASE_URL", None)
os.environ.pop("TZ", None)
import base64, types
from app import clock, db as database, game, wardrobe, room, stickers, shop, paintings, films
from app.buildings import all_buildings
game.COOLDOWN = False
def at(day, hm="10:00"):
    m = datetime.strptime(f"2026-11-{day} {hm}", "%Y-%m-%d %H:%M").replace(tzinfo=ZoneInfo("Europe/Zurich"))
    clock.now = lambda: m
B = all_buildings()
c = database.connect()
def visit(stars, key, b="school"):
    r = game.visit(c, 2, B[b], stars, key); stickers.award(c, 2); return r
def money(stars, savings):
    c.execute("UPDATE players SET stars=?, savings=? WHERE person_id=2", (stars, savings)); c.commit()
at("12")
visit(10, "v1"); visit(10, "v2"); game.free_visit(c, 2, B["malen"], "m1"); stickers.award(c, 2)
for i in range(8): visit(3, f"s{i}")
wardrobe.save_look(c, 2, {"body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "round"})
money(500, 0)
wardrobe.buy(c, 2, "schal", "b1")
for day, item in (("13", "kappe"), ("14", "tshirt")):
    at(day); visit(10, f"a{day}"); visit(10, f"b{day}"); money(500, 20); wardrobe.buy(c, 2, item, f"k{day}")
at("15"); visit(10, "a15"); visit(10, "b15"); money(500, 0)
room.buy(c, 2, "kaktus", "r1")
at("16"); visit(10, "a16"); visit(10, "b16"); money(500, 0); room.buy(c, 2, "sonnenbild", "r2")
wardrobe.wear(c, 2, {"body": None, "head": "kappe", "back": "weg", "dach": "x"})
wardrobe.wear(c, 2, {"neck": None, "body": "tshirt"})
room.place(c, 2, {"bild": None, "pflanze": "kaktus", "dach": "x"})
room.place(c, 2, {"bild": "sonnenbild"})
game.play(c, 2, B["arcade"], "p1"); game.add_play_time(c, 2, 61)
game.set_rules(c, 2, 3, 20, 77, "oberstufe")
c.commit()
# Paintings and films: a painting's number is the time in milliseconds (the clock stands still, so each is one more than the last)
paintings.time = types.SimpleNamespace(time=lambda: clock.now().timestamp())
PNG = "data:image/png;base64," + base64.b64encode(b"\x89PNG\r\n\x1a\n" + b"x" * 100).decode()
JPEG = "data:image/jpeg;base64," + base64.b64encode(b"\xff\xd8\xff" + b"y" * 50).decode()
paintings.keep(c, 2, "p-1", PNG, JPEG)
paintings.keep(c, 2, "p_2", JPEG, PNG)
paintings.keep(c, 3, "p-1", PNG, JPEG)
paintings.keep(c, 2, "p-1", JPEG, PNG)
paintings.remove(c, 2, "p_2")
paintings.keep(c, 2, "p_3", PNG, JPEG)
for i in range(paintings.MAX_PAINTINGS):
    paintings.keep(c, 3, f"n{i:02d}", PNG, JPEG)
films.add(c, "https://youtu.be/dQw4w9WgXcQ", "  Lieder ")
films.add(c, "https://youtu.be/dQw4w9WgXcQ", "Song", "oberstufe")
films.add(c, "youtube.com/watch?v=aaaaaaaaaaa", "")
films.remove(c, 3)
films.add(c, "https://www.youtube.com/shorts/bbbbbbbbbbb", "Neu")
c.commit()
SELECT = {
    "paintings": "SELECT person_id, id, hex(image), image_type, hex(thumb), thumb_type, updated FROM paintings ORDER BY rowid",
}
out = []
for t in ("players", "events", "goal_days", "stickers", "looks", "outfits", "furniture", "rooms", "paintings", "films"):
    out.append("== " + t)
    for r in c.execute(SELECT.get(t, f"SELECT * FROM {t} ORDER BY rowid")):
        out.append(repr(tuple(r)))
open(sys.argv[1], "w").write("\n".join(out) + "\n")
