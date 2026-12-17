# Makes testdata/youtube_by_python.golden: what the Python backend's films.youtube_id answers to each link (a Python error is
# written as ERROR). Run from the repository root:
#   venv/bin/python -I backend-go/internal/films/testdata/youtube_by_python.py backend-go/internal/films/testdata/youtube_by_python.golden
import json, sys
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parents[4] / "backend"))
from app.films import youtube_id

ID = "dQw4w9WgXcQ"
hosts = ["youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtube-nocookie.com",
         "www.youtube-nocookie.com", "youtu.be", "YouTube.COM", "WWW.YOUTUBE.COM", "Youtu.Be", "evil.example",
         "youtube.com.evil.example", "xyoutube.com", "youtube.com.", "yout\u212aube.com", "youtube-no\u212aookie.com",
         "mus\u0130c.youtube.com", "\uff59outube.com", "gaming.youtube.com", "youtube.co", "youtu.be.example"]
cases = []
for h in hosts:
    for tail in (f"/watch?v={ID}", f"/{ID}", f"/shorts/{ID}", f"/embed/{ID}", f"/live/{ID}", f"/v/{ID}",
                 f"/watch/{ID}", f"/channel/{ID}"):
        cases.append(f"https://{h}{tail}")
cases += [
    "", " ", "   \t ", f"\x1c{ID}", f"\x1chttps://youtu.be/{ID}\x1f", f"\u00a0https://youtu.be/{ID}\u2003", f"\x85https://youtu.be/{ID}",
    f"\ufeffhttps://youtu.be/{ID}", f"\x00https://youtu.be/{ID}", f"\x01 https://youtu.be/{ID}",
    f"https://www.youtube.com/watch?v={ID}", f"https://youtube.com/watch?v={ID}&t=42s",
    f"https://m.youtube.com/watch?feature=share&v={ID}", f"https://youtu.be/{ID}?si=abc",
    f"youtube.com/watch?v={ID}", f"  https://youtu.be/{ID}  ", f"youtu.be/{ID}", f"//youtu.be/{ID}", f"://youtu.be/{ID}",
    "https://vimeo.com/12345", "https://www.youtube.com/watch?v=short",
    "https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv", f"https://evil.example/watch?v={ID}",
    f"https://youtube.com.evil.example/watch?v={ID}", f"javascript:alert(1)//youtu.be/{ID}",
    f"HTTPS://YOUTU.BE/{ID}", f"Https://youtu.be/{ID}", f"http://youtu.be/{ID}", f"ftp://youtu.be/{ID}",
    f"file://youtu.be/{ID}", f"x://youtu.be/{ID}", f"1http://youtu.be/{ID}", f"+https://youtu.be/{ID}",
    f"ht+tp://youtu.be/{ID}", f"h.t-t+p://youtu.be/{ID}", f"https ://youtu.be/{ID}",
    f"https://youtu.be/{ID}/", f"https://youtu.be//{ID}", f"https://youtu.be///{ID}//x", f"https://youtu.be/{ID}/extra/more",
    f"https://youtu.be/{ID}extra", f"https://youtu.be/{ID[:10]}", f"https://youtu.be/{ID}\n", f"https://youtu.be/{ID}%0A",
    f"https://youtu.be/{ID}#x", f"https://youtu.be/#{ID}", f"https://youtu.be/?{ID}", f"https://youtu.be/{ID}?x#y",
    f"https://youtu.be/{ID};x", f"https://youtu.be/{ID};x/y", f"https://youtu.be/;{ID}", f"https://youtu.be/a;b/{ID}",
    f"https://youtu.be/{ID}%3Bx", f"https://youtu.be/%64QW4w9WgXcQ", f"https://youtu.be/{ID}%20",
    f"https://www.youtube.com/shorts/{ID};x", f"https://www.youtube.com/shorts/{ID}/x", f"https://www.youtube.com/shorts/{ID}?x=1",
    f"https://www.youtube.com/shorts/{ID}#a", f"https://www.youtube.com/shorts//{ID}", f"https://www.youtube.com/Shorts/{ID}",
    f"https://www.youtube.com/shorts{ID}", f"https://www.youtube.com/watch;x?v={ID}", f"https://www.youtube.com/watch/?v={ID}",
    f"https://www.youtube.com/watch?v={ID}\n", f"https://www.youtube.com/watch?v={ID}%0A", f"https://www.youtube.com/watch?v={ID}%0a%0a",
    f"https://www.youtube.com/watch?v=%64QW4w9WgXcQ", f"https://www.youtube.com/watch?%76={ID}",
    f"https://www.youtube.com/watch?v=&v={ID}", f"https://www.youtube.com/watch?v={ID}&v=other", f"https://www.youtube.com/watch?v=other&v={ID}",
    f"https://www.youtube.com/watch?V={ID}", f"https://www.youtube.com/watch?v={ID}&", f"https://www.youtube.com/watch?&v={ID}",
    f"https://www.youtube.com/watch?v={ID};x=1", f"https://www.youtube.com/watch?x=1;v={ID}", f"https://www.youtube.com/watch?v={ID}#v=other",
    f"https://www.youtube.com/watch#?v={ID}", f"https://www.youtube.com/watch?v", f"https://www.youtube.com/watch?v=", f"https://www.youtube.com/watch",
    f"https://www.youtube.com/watch?v+={ID}", f"https://www.youtube.com/watch?v={ID[:5]}+{ID[6:]}", f"https://www.youtube.com/watch?v=%zz{ID[:8]}",
    f"https://www.youtube.com/watch?v=%{ID[:10]}", f"https://www.youtube.com/watch?v={ID}%", f"https://www.youtube.com/watch?v=%C3%A4{ID[:8]}",
    f"https://www.youtube.com/watch?v=\u00e4{ID[:9]}", f"https://www.youtube.com/watch?v={ID}\u00e4",
    f"https://user@youtu.be/{ID}", f"https://user:pw@youtu.be/{ID}", f"https://evil@youtu.be@youtube.com/watch?v={ID}",
    f"https://youtu.be@evil.example/{ID}", f"https://youtu.be:443/{ID}", f"https://youtu.be:abc/{ID}", f"https://youtu.be:/{ID}",
    f"https://youtu.be:99999999/{ID}", f"https://:80/{ID}", f"https:///{ID}", f"https://youtu.be\\{ID}", f"https:/youtu.be/{ID}",
    f"https:youtu.be/{ID}", f"https://youtu.be\t/{ID}", f"https://you\ttu.be/{ID}", f"https://youtu.be/{ID[:5]}\t{ID[5:]}",
    f"https://youtu.be/{ID[:5]}\r\n{ID[5:]}", f"htt\nps://youtu.be/{ID}", f"https://[::1]/{ID}", f"https://[::1]@youtu.be/{ID}",
    f"https://[youtu.be]/{ID}", f"https://[youtu.be/{ID}", f"https://youtu.be]/{ID}", f"https://[v1.x]@youtu.be/{ID}",
    f"https://[v1.x@youtu.be/{ID}", f"https://[::1%25eth0]@youtu.be/{ID}", f"https://[1.2.3.4]@youtu.be/{ID}", f"https://[::ffff:1.2.3.4]@youtu.be/{ID}",
    f"https://[vx.y]@youtu.be/{ID}", f"https://[v1.]@youtu.be/{ID}", f"https://[]@youtu.be/{ID}",
    f"https://www.youtube.com/watch?v={ID}://", f"youtube.com/watch?v={ID}://x", f"youtu.be/{ID}?u=http://x",
    f"watch?v={ID}", f"www.youtube.com/watch?v={ID}", f"WWW.YOUTUBE.COM/watch?v={ID}", f"m.youtube.com/shorts/{ID}",
    f"https://youtu.be/{ID} ", f"https://youtu.be/ {ID}", f"https://youtu.be/{ID[:5]} {ID[5:]}", f"https://youtu.be/{ID}\u00a0",
    f"https://youtu.be/{ID}\u3000", f"\u3000https://youtu.be/{ID}", f"https://youtu.be/{ID}\x1f", f"https://youtu.be/\x1f{ID}",
    "https://youtu.be/" + "a" * 11 + "\n", "https://youtu.be/" + "-" * 11, "https://youtu.be/" + "_" * 11, "https://youtu.be/" + "a" * 12,
    "https://youtu.be/" + "\u0661" * 11, "https://youtu.be/" + "\uff21" * 11,
    "https://youtu.be/" + "aaaaaaaaaa\u00e9", f"https://\u00fc.example/{ID}", f"https://\u00fc@youtu.be/{ID}", f"https://\u2100@youtu.be/{ID}",
    f"https://youtu.be\u2100/{ID}", f"https://youtu.be\uff0f{ID}", f"https://youtu.be/{ID}\u2024", f"https://youtu\uff0ebe/{ID}",
    f"https://youtube.com?v={ID}", f"https://youtube.com#v={ID}", f"https://youtube.com/watch?v={ID}\x00", f"https://youtube.com/watch?v=\x00{ID[:10]}",
]
out = []
for url in cases:
    try:
        result = youtube_id(url)
        shown = "NONE" if result is None else "ID " + json.dumps(result)
    except Exception as e:
        shown = "ERROR"
    out.append(json.dumps(url) + "\t" + shown)
Path(sys.argv[1]).write_text("\n".join(out) + "\n")
