"""Makes fromisoformat.golden: what Python's date.fromisoformat makes of a list of texts (run with the repository's
venv: venv/bin/python -I testdata/fromisoformat_by_python.py > fromisoformat.golden). One line per text: the text as
JSON, a tab, the isoformat or "-"."""

import json
import random
import sys
from datetime import date

texts = {
    "2026-11-12", "20261112", "2026-W46-4", "2026W464", "2026-W46", "2026W46", "2026-W53-1", "2020-W53-7", "2026-W00-1",
    "2026-W54", "2026-W46-0", "2026-W46-8", "0000-01-01", "0001-W01-1", "9999-W52-5", "9999-12-31", "9999-W52-7",
    "2026-02-29", "2024-02-29", "1900-02-29", "2000-02-29", "2026-13-01", "2026-00-10", "2026-11-00", "2026-11-31",
    "2026-11-1", "2026-1-11", "2026111111", "2026-1111", "202611-11", "2026/11/12", "2026-11-12 ", " 2026-11-12",
    "٢٠٢٦-١١-١٢", "２０２６-１１-１２", "2026-W4", "2026W4", "2026-W46-", "2026-W-46", "2026w46", "2026-w46", "",
    "2026-11-12T00", "1970-01-01", "2027-01-01", "2026-09-14", "0001-01-01", "2026-W46-33", "2026W46-3", "2026-W463",
    "2026-W46x", "2026-W46-x", "2026W4633", "2026-11-1é", "é026-11-12", "2026--11-12", "2026-11--12", "2026-11-12\n",
}
random.seed(2026)
alphabet = "0123456789-W"
for _ in range(12000):
    texts.add("".join(random.choice(alphabet) for _ in range(random.choice((6, 7, 7, 8, 8, 9, 10, 10, 10, 11)))))
# Years 1, 2020, 2026, 2032 ... every week and day
for year in (1, 1900, 2000, 2004, 2015, 2020, 2026, 2032, 9998, 9999):
    for week in range(0, 55):
        for day in (0, 1, 7, 8):
            texts.add(f"{year:04d}-W{week:02d}-{day}")
            texts.add(f"{year:04d}W{week:02d}{day}")
            texts.add(f"{year:04d}-W{week:02d}")
out = sys.stdout
for text in sorted(texts):
    try:
        result = date.fromisoformat(text).isoformat()
    except ValueError:
        result = "-"
    out.write(json.dumps(text) + "\t" + result + "\n")
