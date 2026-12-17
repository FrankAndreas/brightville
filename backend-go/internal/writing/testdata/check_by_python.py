"""Makes check.golden: what Python's writing.check makes of one text, for every code point alone, and for some letters followed
by every code point up to U+2FFFF (an umlaut pasted as letter + mark, ligatures, full-width letters, every kind of space). Only the
texts that are not refused as "letters" are written (the test knows the rest is). Run from the repository root:
venv/bin/python -I backend-go/internal/writing/testdata/check_by_python.py > backend-go/internal/writing/testdata/check.golden
One line per text: its code points in hex (a space between), a tab, "ok:<text>" or the refusal."""

import os
import sys
import tempfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[4] / "backend"))
os.environ["DATA_DIR"] = tempfile.mkdtemp()
from app import writing  # noqa: E402
from app.game import Refused  # noqa: E402

BASES = "AaOuIsf"
LAST = 0x2FFFF


def candidates():
    for cp in range(0x110000):
        if not 0xD800 <= cp <= 0xDFFF:
            yield chr(cp)
    for base in BASES:
        for cp in range(LAST + 1):
            if not 0xD800 <= cp <= 0xDFFF:
                yield base + chr(cp)
    yield from ("a  b", "a\u00a0b", "\u2003a\u2003", "a\x1cb", "A\u0308\u0308", "\ufb01\ufb02", "ａｂｃ１２３", "ß", "ẞ", "a\u200bb")


for text in candidates():
    try:
        outcome = "ok:" + writing.check([text])[0]
    except Refused as refused:
        outcome = refused.code
    if outcome != "letters":
        print(" ".join(f"{ord(c):x}" for c in text) + "\t" + outcome)
