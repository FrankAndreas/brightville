# Makes testdata/pictures_by_python.golden: what the Python backend's paintings.picture answers to each data URL and limit, and
# which characters its \s matches. Run from the repository root:
#   venv/bin/python -I backend-go/internal/gallery/testdata/pictures_by_python.py backend-go/internal/gallery/testdata/pictures_by_python.golden
import base64, itertools, json, re, sys
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parents[4] / "backend"))
from app import paintings

out = []
# Which characters \s matches (as ranges), the set the data URL's text may hold besides the alphabet
spaces = [c for c in range(0x110000) if re.match(r"\s", chr(c))]
out.append("SPACES\t" + json.dumps(spaces))

PNG = b"\x89PNG\r\n\x1a\n"
JPG = b"\xff\xd8\xff"

def case(url, limit):
    try:
        raw, kind = paintings.picture(url, limit)
        shown = f"OK {kind} {raw.hex()}"
    except paintings.Refused as refused:
        shown = "REFUSED " + refused.code
    out.append("PICTURE\t" + json.dumps(url) + "\t" + str(limit) + "\t" + shown)

def png(text):
    return "data:image/png;base64," + text

# Every text of up to 3 characters out of the signs that matter to the decoder, behind a PNG's signature, so what the decoder
# makes of them is seen (the first 8 bytes of the picture are the signature: 12 characters, no padding)
head = base64.b64encode(PNG + b"\x00").decode()  # 12 characters
signs = ["Q", "A", "=", " ", "+", "\n", "/"]
for n in range(0, 4):
    for combo in itertools.product(signs, repeat=n):
        case(png(head + "".join(combo)), 1000)
# The same with no signature (the decoder alone), for texts of up to 4 characters
for n in range(1, 5):
    for combo in itertools.product(["Q", "A", "=", " ", "\x1f"], repeat=n):
        case(png("".join(combo)), 1000)

cases = [
    "", "data:image/png;base64,", "data:image/png;base64", "data:image/gif;base64,AAAA", "data:image/PNG;base64,AAAA",
    "data:image/jpeg;base64,/9j/AAAA", "data:image/jpg;base64,/9j/AAAA", "data:image/jpeg;base64,/9j/", "data:image/jpeg;base64,/9j/\n",
    " data:image/png;base64,AAAA", "data:image/png;base64,AAAA ", "data:image/png;base64,AAAA\n", "data:image/png;base64,AA AA",
    "data:image/png;base64,AA\u00a0AA", "data:image/png;base64,AA\u3000AA", "data:image/png;base64,AA\x85AA",
    "data:image/png;base64,AA\x1cAA", "data:image/png;base64,AA\x0bAA", "data:image/png;base64,AA\x0cAA", "data:image/png;base64,AA\x00AA",
    "data:image/png;base64,AA-AA", "data:image/png;base64,AA_AA", "data:image/png;base64,AA.AA", "data:image/png;base64,AA\u00e9AA",
    "data:image/png;base64,AA\ud7ffAA", "data:image/png;base64,\u00e9", "data:image/png;base64,\u00a0", "data:image/png;base64, ",
    "data:image/png;base64,\n", "data:image/png;base64,=", "data:image/png;base64,====",
    "data:image/png;charset=x;base64,AAAA", "data:image/png,AAAA", "data:image/png;base64,,AAAA", "data:image/png;base64;base64,AAAA",
    "DATA:image/png;base64,AAAA", "data:image/png;BASE64,AAAA", "data:image/png; base64,AAAA",
    png(base64.b64encode(PNG).decode()), png(base64.b64encode(PNG + b"x").decode()), png(base64.b64encode(PNG[:-1]).decode()),
    png(base64.b64encode(PNG + b"xxxxxxxxxx").decode()), png(base64.b64encode(PNG + b"x" * 40).decode()),
    "data:image/jpeg;base64," + base64.b64encode(JPG).decode(), "data:image/jpeg;base64," + base64.b64encode(JPG[:2]).decode(),
    "data:image/jpeg;base64," + base64.b64encode(JPG + b"y" * 20).decode(), "data:image/png;base64," + base64.b64encode(JPG + b"y" * 20).decode(),
    "data:image/jpeg;base64," + base64.b64encode(PNG + b"y" * 20).decode(), png(base64.b64encode(b"GIF89a").decode()),
]
# The limits: a picture just at it, just over it, and a long text before decoding
for limit in (20, 30, 100):
    more = []
    for size in (limit - 1, limit, limit + 1, limit + 3, limit + 4, limit * 2):
        raw = PNG + b"x" * max(0, size - len(PNG))
        text = base64.b64encode(raw).decode()
        more += [png(text), png(text.rstrip("=")), png(text[:-1]), png(text + "\n" * 20)]
    n = limit * 4 // 3 + 16
    more += [png("A" * (n - 1)), png("A" * n), png("A" * (n + 1)), png("\u00a0" * (n + 1)), png("\u00e9" * (n + 1)),
             png("A" * n + "\u00e9"), png(" " * (n + 1)), png("=" * (n + 1))]
    for url in cases + more:
        case(url, limit)
for url in [
    "data:image/png;base64,iVBORw0KGgo=", "data:image/png;base64,iVBORw0KGgoA", "data:image/png;base64,iVBORw0KGgoAAA==",
    "data:image/png;base64,iVBORw0KGgoAAA=", "data:image/png;base64,iVBORw0KGgoAAA", "data:image/png;base64,iVBORw0KGgoAAAA",
    "data:image/png;base64,iVBORw0K Ggo=", "data:image/png;base64,iVBORw0KGgo=iVBORw0KGgo=", "data:image/png;base64,iVBORw0KGgo==",
    "data:image/png;base64,iVBORw0KGgo===", "data:image/png;base64,iVBORw0KGgo=\n=", "data:image/png;base64,iVBORw0KGgo= =",
    "data:image/png;base64,iVBORw0KGgo=A", "data:image/png;base64,iVBORw0KGgoAAAA=AAAA", "data:image/png;base64,iVBOR=w0KGgo=",
    "data:image/png;base64,iVBORw0K=Ggo=", "data:image/png;base64,=iVBORw0KGgo=", "data:image/png;base64,iVBORw0KGgo=\u00e9",
]:
    case(url, 1000)
Path(sys.argv[1]).write_text("\n".join(out) + "\n")
