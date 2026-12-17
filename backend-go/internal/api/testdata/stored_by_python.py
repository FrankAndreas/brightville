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
from app import writing, school, vocab, listen, speak, grammar, reading, dates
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
# The lessons: her letters and texts, the ladders, and his rooms. Texts with umlauts, a combining mark and a ligature; answers with
# letters beyond ASCII (JSON texts are written with \\u escapes); keys of days long past are forgotten by the next result.
at("16")
writing.set_texts(c, 2, ["lena", " ich  mag dich ", "ä", "A\u0308PFEL", "\ufb01sch"])
writing.introduce(c, 2, "L"); writing.introduce(c, 2, "E")
try:
    writing.introduce(c, 2, "N")
except game.Refused:
    pass
writing.introduce(c, 2, "A", "2026-11-14")
try:
    writing.introduce(c, 2, "Ä", "1970-01-01")
except game.Refused:
    pass
for key, glyph, level, clean in (("w1", "L", 1, True), ("w2", "L", 1, True), ("w3", "L", 1, True), ("w4", "L", 2, False),
                                 ("w5", "E", 1, False), ("w6", "E", 1, True), ("w1", "E", 1, True), ("w7", "Q", 1, True)):
    writing.record(c, 2, [{"key": key, "glyph": glyph, "level": level, "clean": clean}])
school.record(c, 2, "s1", {"zaehlen": {"step": 1, "results": [True, True, False, True, True, True]}, "rechnen": None})
school.record(c, 2, "s2", {"rechnen": {"step": 1, "results": [True, False]}, "reimen": {"step": 1, "results": [False]}})
school.record(c, 2, "s3", {"rechnen": {"step": 1, "results": []}})
school.set_step(c, 2, "muster", 3)
made = vocab.create(c, 2, "en", "  Unit 3 ", [{"de": " Haus ", "foreign": "house "}, {"de": "Käse", "foreign": "cheese"}])
vocab.create(c, 2, "fr", "Fête", [{"de": "Schloss", "foreign": "château"}])
vocab.update(c, 2, made["id"], "fr", "Unit 4", [{"de": "Käse", "foreign": "fromage"}])
vocab.delete(c, 2, vocab.create(c, 2, "en", "Weg", [{"de": "a", "foreign": "b"}])["id"])
vocab.record(c, 2, "v1", "en", [{"word": "en:travel:station", "right": True}, {"word": "en:own:cheese|Käse", "right": True},
                                {"word": "fr:travel:gare", "right": True}, {"word": "en:travel:station", "right": True}])
vocab.record(c, 2, "v2", "en", [{"word": "en:travel:station", "right": False}, {"word": "en:own:cheese|Käse", "right": True}])
listen.record(c, 2, "l1", "en", [{"scene": "en:travel:platform", "right": True}, {"scene": "en:food:menu", "right": False}])
listen.record(c, 2, "l2", "en", [{"scene": "en:travel:platform", "right": False}, {"scene": "fr:x:y", "right": True}])
speak.record(c, 2, "p1", "fr", [{"item": "fr:speak:own:la gare|der Bahnhof", "right": True}, {"item": "fr:speak:x", "right": False}])
speak.record(c, 2, "p2", "fr", [{"item": "fr:speak:x", "right": True}, {"item": "en:speak:x", "right": True}])
grammar.record(c, 2, "g1", "fr", [{"item": "fr:accord:é1", "right": False}, {"item": "fr:accord:é2", "right": True},
                                  {"item": "fr:accord:é1", "right": False}, {"item": "fr:x", "right": True}])
grammar.record(c, 2, "g2", "fr", [{"item": "fr:accord:é1", "right": True}, {"item": "fr:\"q\\\\:b\"", "right": False}])
reading.record(c, 2, "r1", "en", [{"text": "en:travel:hostel", "right": 3}, {"text": "fr:travel:gare", "right": 2}])
reading.record(c, 2, "r2", "en", [{"text": "en:travel:hostel", "right": 4}])
dates.record(c, 2, "d1", "en", [{"kind": "en:spelling", "right": True}, {"kind": "en:spelling", "right": False}, {"kind": "en", "right": True}])
dates.record(c, 2, "d2", "en", [{"kind": "en:clock-words", "right": True}])
c.commit()
SELECT = {
    "paintings": "SELECT person_id, id, hex(image), image_type, hex(thumb), thumb_type, updated FROM paintings ORDER BY rowid",
}
out = []
def dump(tables, label=""):
    for t in tables:
        out.append("== " + t + label)
        for r in c.execute(SELECT.get(t, f"SELECT * FROM {t} ORDER BY rowid")):
            out.append(repr(tuple(r)))
LESSONS = ("writing_texts", "writing_letters", "writing_keys", "school_ladders", "school_keys",
    "vocab_lists", "vocab_words", "vocab_progress", "vocab_keys", "listen_progress", "listen_keys", "speak_progress",
    "speak_keys", "grammar_progress", "grammar_keys", "reading_progress", "reading_keys", "dates_progress", "dates_keys")
dump(("players", "events", "goal_days", "stickers", "looks", "outfits", "furniture", "rooms", "paintings", "films") + LESSONS)
# A result 77 days later: the keys of the days before are forgotten, the new one stays
clock.now = lambda: datetime(2027, 2, 1, 10, 0, tzinfo=ZoneInfo("Europe/Zurich"))
writing.record(c, 2, [{"key": "late", "glyph": "L", "level": 2, "clean": True}])
school.record(c, 2, "s4", {"zaehlen": {"step": 2, "results": [True]}})
vocab.record(c, 2, "v3", "en", [{"word": "en:travel:station", "right": True}])
listen.record(c, 2, "l3", "en", [{"scene": "en:travel:platform", "right": True}])
speak.record(c, 2, "p3", "fr", [{"item": "fr:speak:x", "right": True}])
grammar.record(c, 2, "g3", "fr", [{"item": "fr:accord:é1", "right": True}])
reading.record(c, 2, "r3", "en", [{"text": "en:travel:hostel", "right": 1}])
dates.record(c, 2, "d3", "en", [{"kind": "en:spelling", "right": True}])
c.commit()

dump(LESSONS, " (77 days later)")
open(sys.argv[1], "w").write("\n".join(out) + "\n")
