package api_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/gallery"
)

// Not a test of Python's: what the tables hold after the same changes as testdata/stored_by_python.py makes through
// the Python backend's own functions (the golden file is what it wrote: times, JSON texts with the order of their keys,
// numbers and flags). The Python backend can open what the Go one wrote, and the other way round, only if this is the same.
func TestWhatIsStoredIsWhatPythonWrote(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	ok := func(answer *apitest.Response) {
		t.Helper()
		assertStatus(t, answer, 200)
	}
	at := func(day, hm string) { apitest.SetTime(t, "2026-11-"+day+" "+hm) }
	sound := func(stars int, key string) { ok(visit(mia, "school", stars, key)) }

	at("12", "10:00")
	sound(10, "v1")
	sound(10, "v2")
	ok(freeVisit(mia, "malen", "m1"))
	for i := 0; i < 8; i++ {
		sound(3, fmt.Sprintf("s%d", i))
	}
	ok(mia.Put("/api/look", map[string]any{"look": map[string]any{
		"body": "#4f8fe8", "hair": "buns", "hairColor": "#6b3b1f", "glasses": "round"}}))
	setMoney(t, w, 500, 0, 2)
	ok(buy(mia, "schal", "b1"))
	for _, c := range []struct{ day, item string }{{"13", "kappe"}, {"14", "tshirt"}} {
		at(c.day, "10:00")
		sound(10, "a"+c.day)
		sound(10, "b"+c.day)
		setMoney(t, w, 500, 20, 2)
		ok(buy(mia, c.item, "k"+c.day))
	}
	at("15", "10:00")
	sound(10, "a15")
	sound(10, "b15")
	setMoney(t, w, 500, 0, 2)
	ok(moebel(mia, "kaktus", "r1"))
	at("16", "10:00")
	sound(10, "a16")
	sound(10, "b16")
	setMoney(t, w, 500, 0, 2)
	ok(moebel(mia, "sonnenbild", "r2"))
	// The order of the keys of a request is the order they are applied in, and the order they are stored in
	ok(mia.Send(rawRequest(t, "PUT", "/api/worn", `{"worn": {"body": null, "head": "kappe", "back": "weg", "dach": "x"}}`, mia)))
	ok(mia.Send(rawRequest(t, "PUT", "/api/worn", `{"worn": {"neck": null, "body": "tshirt"}}`, mia)))
	ok(mia.Send(rawRequest(t, "PUT", "/api/room/placed", `{"placed": {"bild": null, "pflanze": "kaktus", "dach": "x"}}`, mia)))
	ok(mia.Send(rawRequest(t, "PUT", "/api/room/placed", `{"placed": {"bild": "sonnenbild"}}`, mia)))
	ok(play(mia, "arcade", "p1"))
	ok(mia.Post("/api/playtime", map[string]any{"seconds": 61}))
	ok(papa.Put("/api/players/2", map[string]any{"daily_goal": 3, "play_minutes": 20, "stars": 77, "level": "oberstufe"}))

	// Paintings and films. The painting numbers are the time in milliseconds: the clock stands still, so each is one more than
	// the last (they are not rounded away by the golden's time)
	ben := w.As("Ben")
	ok(keep(mia, "p-1", png, jpeg))
	ok(keep(mia, "p_2", jpeg, png))
	ok(keep(ben, "p-1", png, jpeg))
	ok(keep(mia, "p-1", jpeg, png))
	ok(mia.Delete("/api/paintings/p_2"))
	ok(keep(mia, "p_3", png, jpeg))
	for i := 0; i < gallery.MaxPaintings; i++ {
		ok(keep(ben, fmt.Sprintf("n%02d", i), png, jpeg))
	}
	ok(addFilm(papa, "https://youtu.be/dQw4w9WgXcQ", "  Lieder "))
	ok(papa.Post("/api/films", map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ", "title": "Song", "level": "oberstufe"}))
	ok(addFilm(papa, "youtube.com/watch?v=aaaaaaaaaaa", ""))
	ok(papa.Delete("/api/films/3"))
	ok(addFilm(papa, "https://www.youtube.com/shorts/bbbbbbbbbbb", "Neu"))

	// The lessons: her letters and texts, the ladders, and his rooms. Texts with umlauts, a combining mark and a ligature;
	// answers with letters beyond ASCII (JSON texts are written with \u escapes); keys of days long past are forgotten by the
	// next result.
	at("16", "10:00")
	ok(setTexts(papa, []string{"lena", " ich  mag dich ", "ä", "A\u0308PFEL", "\ufb01sch"}, 2))
	ok(introduce(mia, "L", "k1"))
	ok(introduce(mia, "E", "k2"))
	assertRefused(t, introduce(mia, "N", "k3"), 409, "no_new_today")
	ok(introduceOn(mia, "A", "k4", "2026-11-14"))
	assertRefused(t, introduceOn(mia, "Ä", "k5", "1970-01-01"), 409, "no_new_today")
	for _, w := range []struct {
		key, glyph string
		level      int
		clean      bool
	}{
		{"w1", "L", 1, true}, {"w2", "L", 1, true}, {"w3", "L", 1, true}, {"w4", "L", 2, false}, {"w5", "E", 1, false},
		{"w6", "E", 1, true}, {"w1", "E", 1, true}, {"w7", "Q", 1, true},
	} {
		ok(writeGlyph(mia, w.glyph, w.level, w.clean, w.key))
	}
	ok(mia.Post("/api/school/results", map[string]any{
		"key": "s1", "zaehlen": result(1, true, true, false, true, true, true).body(), "rechnen": nil,
	}))
	ok(mia.Post("/api/school/results", map[string]any{
		"key": "s2", "rechnen": result(1, true, false).body(), "reimen": result(1, false).body(),
	}))
	ok(mia.Post("/api/school/results", map[string]any{"key": "s3", "rechnen": result(1).body()}))
	ok(setStep(papa, "muster", 3, 2))
	made := mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "  Unit 3 ", "words": []any{
		map[string]any{"de": " Haus ", "foreign": "house "}, map[string]any{"de": "Käse", "foreign": "cheese"}}})
	ok(made)
	ok(mia.Post("/api/vocab/lists", map[string]any{"lang": "fr", "name": "Fête", "words": []any{
		map[string]any{"de": "Schloss", "foreign": "château"}}}))
	ok(mia.Put(fmt.Sprintf("/api/vocab/lists/%d", made.Int("id")), map[string]any{"lang": "fr", "name": "Unit 4", "words": []any{
		map[string]any{"de": "Käse", "foreign": "fromage"}}}))
	gone := mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "Weg", "words": []any{
		map[string]any{"de": "a", "foreign": "b"}}})
	ok(gone)
	ok(mia.Delete(fmt.Sprintf("/api/vocab/lists/%d", gone.Int("id"))))
	ok(vocabResults(mia, "v1", "en",
		map[string]any{"word": "en:travel:station", "right": true}, map[string]any{"word": "en:own:cheese|Käse", "right": true},
		map[string]any{"word": "fr:travel:gare", "right": true}, map[string]any{"word": "en:travel:station", "right": true}))
	ok(vocabResults(mia, "v2", "en",
		map[string]any{"word": "en:travel:station", "right": false}, map[string]any{"word": "en:own:cheese|Käse", "right": true}))
	ok(listenSend(mia, "l1", []map[string]any{scene("en:travel:platform", true), scene("en:food:menu", false)}, "en"))
	ok(listenSend(mia, "l2", []map[string]any{scene("en:travel:platform", false), scene("fr:x:y", true)}, "en"))
	ok(speakSend(mia, "p1", []map[string]any{item("fr:speak:own:la gare|der Bahnhof", true), item("fr:speak:x", false)}, "fr"))
	ok(speakSend(mia, "p2", []map[string]any{item("fr:speak:x", true), item("en:speak:x", true)}, "fr"))
	ok(grammarSend(mia, "g1", []map[string]any{
		item("fr:accord:é1", false), item("fr:accord:é2", true), item("fr:accord:é1", false), item("fr:x", true)}, "fr"))
	ok(grammarSend(mia, "g2", []map[string]any{item("fr:accord:é1", true), item("fr:\"q\\\\:b\"", false)}, "fr"))
	ok(readingSend(mia, "r1", []map[string]any{text("en:travel:hostel", 3), text("fr:travel:gare", 2)}, "en"))
	ok(readingSend(mia, "r2", []map[string]any{text("en:travel:hostel", 4)}, "en"))
	ok(datesSend(mia, "d1", []map[string]any{kind("en:spelling", true), kind("en:spelling", false), kind("en", true)}, "en"))
	ok(datesSend(mia, "d2", []map[string]any{kind("en:clock-words", true)}, "en"))

	selects := map[string]string{
		"paintings": "SELECT person_id, id, hex(image), image_type, hex(thumb), thumb_type, updated FROM paintings ORDER BY rowid",
	}
	var out []string
	dump := func(tables []string, label string) {
		for _, table := range tables {
			out = append(out, "== "+table+label)
			query, found := selects[table]
			if !found {
				query = "SELECT * FROM " + table + " ORDER BY rowid"
			}
			rows, err := w.DB.Query(query)
			if err != nil {
				t.Fatal(err)
			}
			columns, _ := rows.Columns()
			for rows.Next() {
				values := make([]any, len(columns))
				pointers := make([]any, len(columns))
				for i := range values {
					pointers[i] = &values[i]
				}
				if err := rows.Scan(pointers...); err != nil {
					t.Fatal(err)
				}
				shown := make([]string, len(values))
				for i, v := range values {
					switch v := v.(type) {
					case nil:
						shown[i] = "None"
					case string:
						// Python's repr doubles a backslash (the texts of the golden hold no other character it escapes)
						shown[i] = "'" + strings.ReplaceAll(v, "\\", "\\\\") + "'"
					default:
						shown[i] = fmt.Sprint(v)
					}
				}
				out = append(out, "("+strings.Join(shown, ", ")+")")
			}
			rows.Close()
		}
	}
	lessons := []string{
		"writing_texts", "writing_letters", "writing_keys", "school_ladders", "school_keys",
		"vocab_lists", "vocab_words", "vocab_progress", "vocab_keys", "listen_progress", "listen_keys", "speak_progress",
		"speak_keys", "grammar_progress", "grammar_keys", "reading_progress", "reading_keys", "dates_progress", "dates_keys",
	}
	dump(append([]string{"players", "events", "goal_days", "stickers", "looks", "outfits", "furniture", "rooms", "paintings", "films"}, lessons...), "")

	// A result 77 days later: the keys of the days before are forgotten, the new one stays
	apitest.SetTime(t, "2027-02-01 10:00")
	ok(writeGlyph(mia, "L", 2, true, "late"))
	ok(sendSchool(mia, "s4", result(2, true), result(1)))
	ok(vocabResults(mia, "v3", "en", map[string]any{"word": "en:travel:station", "right": true}))
	ok(listenSend(mia, "l3", []map[string]any{scene("en:travel:platform", true)}, "en"))
	ok(speakSend(mia, "p3", []map[string]any{item("fr:speak:x", true)}, "fr"))
	ok(grammarSend(mia, "g3", []map[string]any{item("fr:accord:é1", true)}, "fr"))
	ok(readingSend(mia, "r3", []map[string]any{text("en:travel:hostel", 1)}, "en"))
	ok(datesSend(mia, "d3", []map[string]any{kind("en:spelling", true)}, "en"))
	dump(lessons, " (77 days later)")

	want, err := os.ReadFile("testdata/stored_by_python.golden")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(out, "\n") + "\n"; got != string(want) {
		t.Errorf("stored rows differ from Python's\n--- got\n%s\n--- want\n%s", got, want)
	}
}
