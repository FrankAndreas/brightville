package api_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// Not in Python's tests: the shapes the request models of main.py allow and refuse for the lessons, and the text handling that
// Python gets from its str (code points, not bytes; the full-width letters of NFKC).

// counted is a text of n of this character: the limits count characters, so an umlaut is one.
func counted(char string, n int) string { return strings.Repeat(char, n) }

func TestTheResultsOfTheRoomsHaveTheLimitsOfTheirModels(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	for _, room := range []struct {
		name, field string
		most, long  int
		extra       map[string]any
	}{
		{"vocab", "word", 100, 200, nil},
		{"listen", "scene", 20, 200, nil},
		{"speak", "item", 20, 200, nil},
		{"grammar", "item", 40, 120, nil},
		{"reading", "text", 5, 120, map[string]any{"right": 2}},
		{"dates", "kind", 40, 40, nil},
	} {
		t.Run(room.name, func(t *testing.T) {
			answer := func(name string) map[string]any {
				a := map[string]any{room.field: name, "right": true}
				for k, v := range room.extra {
					a[k] = v
				}
				return a
			}
			send := func(key, lang string, answers []any) int {
				return mia.Post("/api/"+room.name+"/results", map[string]any{"key": key, "lang": lang, "answers": answers}).Status
			}
			list := func(n int, name string) []any {
				out := []any{}
				for i := 0; i < n; i++ {
					out = append(out, answer(name))
				}
				return out
			}
			if got := send("k1", "en", list(room.most, "en:x:y")); got != 200 {
				t.Errorf("%d answers: %d", room.most, got)
			}
			if got := send("k2", "en", list(room.most+1, "en:x:y")); got != 422 {
				t.Errorf("%d answers: %d", room.most+1, got)
			}
			// Characters, not bytes: the limit's worth of umlauts is allowed, one more is not
			if got := send("k3", "en", []any{answer(counted("ä", room.long))}); got != 200 {
				t.Errorf("%d characters: %d", room.long, got)
			}
			if got := send("k4", "en", []any{answer(counted("ä", room.long+1))}); got != 422 {
				t.Errorf("%d characters: %d", room.long+1, got)
			}
			if got := send("k5", "en", []any{answer("")}); got != 422 {
				t.Errorf("an empty name: %d", got)
			}
			if got := send(counted("k", 64), "en", nil); got != 422 {
				// No answers: a null list is none
				t.Errorf("null answers: %d", got)
			}
			if got := send(counted("k", 64), "en", []any{}); got != 200 {
				t.Errorf("a 64 character key: %d", got)
			}
			if got := send(counted("k", 65), "en", []any{}); got != 422 {
				t.Errorf("a 65 character key: %d", got)
			}
			if got := send("", "en", []any{}); got != 422 {
				t.Errorf("an empty key: %d", got)
			}
			if got := send("k6", "de", []any{}); got != 422 {
				t.Errorf("language de: %d", got)
			}
			if got := send("k7", "fr", []any{}); got != 200 {
				t.Errorf("language fr: %d", got)
			}
		})
	}
}

func TestAnAnswerNeedsItsNameAndItsRightAndTakesNoNull(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	post := func(body string) int {
		return mia.Send(rawRequest(t, "POST", "/api/listen/results", body, mia)).Status
	}
	for body, want := range map[string]int{
		`{"key": "a", "lang": "en", "answers": [{"scene": "en:x:y", "right": true}]}`:                200,
		`{"key": "b", "lang": "en", "answers": [{"scene": "en:x:y", "right": true, "more": 1}]}`:     200,
		`{"key": "c", "lang": "en", "answers": [{"scene": "en:x:y"}]}`:                               422,
		`{"key": "d", "lang": "en", "answers": [{"right": true}]}`:                                   422,
		`{"key": "e", "lang": "en", "answers": [{"scene": "en:x:y", "right": null}]}`:                422,
		`{"key": "f", "lang": "en", "answers": [{"scene": null, "right": true}]}`:                    422,
		`{"key": "g", "lang": null, "answers": []}`:                                                  422,
		`{"key": "h", "lang": "en", "answers": null}`:                                                422,
		`{"key": "i", "lang": "en"}`:                                                                 422,
		`{"lang": "en", "answers": []}`:                                                              422,
		`[]`:                                                                                         422,
		`{"key": "j", "lang": "en", "answers": [{"scene": "en:x:y", "right": true}], "answers": []}`: 200,
	} {
		if got := post(body); got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}
	// The last of a repeated key counts: the empty list, so only a and b were counted
	if got := mia.Get("/api/listen").Int("progress", "en:x:y", "right"); got != 2 {
		t.Errorf("right %d", got)
	}
}

func TestReadingCountsAtMostFourRight(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	for right, want := range map[int]int{-1: 422, 0: 200, 4: 200, 5: 422} {
		answer := mia.Post("/api/reading/results", map[string]any{"key": fmt.Sprint("k", right), "lang": "en",
			"answers": []any{map[string]any{"text": "en:a:b", "right": right}}})
		if answer.Status != want {
			t.Errorf("right %d: %d", right, answer.Status)
		}
	}
}

func TestVocabListsKeepTheLimitsOfTheirModel(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	list := func(lang any, name string, words any) int {
		return mia.Post("/api/vocab/lists", map[string]any{"lang": lang, "name": name, "words": words}).Status
	}
	word := func(de, foreign string) any { return map[string]any{"de": de, "foreign": foreign} }
	many := func(n int) []any {
		out := []any{}
		for i := 0; i < n; i++ {
			out = append(out, word("a", "b"))
		}
		return out
	}
	if got := list("en", counted("x", 200), []any{word("a", "b")}); got != 422 {
		// Within the model's 200, but over the list's 40: refused in words (vocab.check)
		t.Errorf("a name of 200: %d", got)
	}
	answer := mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": counted("x", 201), "words": many(1)})
	if _, words := answer.Detail().([]any); !words && answer.Status != 422 {
		t.Errorf("a name of 201: %d %s", answer.Status, answer.Body)
	}
	assertRefused(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": counted("x", 200), "words": many(1)}),
		422, "too-long")
	if _, ok := mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": counted("x", 201), "words": many(1)}).Detail().([]any); !ok {
		t.Error("a name of 201 is not refused by the model")
	}
	// 40 umlauts are 40 characters (80 bytes)
	assertStatus(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": counted("ä", 40), "words": many(1)}), 200)
	assertRefused(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": counted("ä", 41), "words": many(1)}),
		422, "too-long")
	assertStatus(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "n", "words": many(60)}), 200)
	assertRefused(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "n", "words": many(61)}), 422, "too-long")
	assertRefused(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "n", "words": many(200)}), 422, "too-long")
	if _, ok := mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "n", "words": many(201)}).Detail().([]any); !ok {
		t.Error("201 words are not refused by the model")
	}
	// A side of 60 umlauts is allowed, 61 is too long; 201 is no list
	side := func(n int) int {
		return mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "n",
			"words": []any{word(counted("ö", n), "b")}}).Status
	}
	if side(60) != 200 || side(61) != 422 || side(200) != 422 || side(201) != 422 {
		t.Error("the sides of a word")
	}
	// Trimmed with Python's strip: a no-break space and an ideographic one go too
	made := mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "\u00a0Unit\u3000",
		"words": []any{word("\u2003Haus\n", " house\x1c")}})
	assertStatus(t, made, 200)
	apitest.EqualJSON(t, mustJSON(t, made.At("words")), `[{"de": "Haus", "foreign": "house"}]`)
	if made.At("name") != "Unit" {
		t.Errorf("name %q", made.At("name"))
	}
	assertStatus(t, mia.Post("/api/vocab/lists", map[string]any{"lang": nil, "name": "n", "words": many(1)}), 422)
	assertStatus(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": nil, "words": many(1)}), 422)
	assertStatus(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "n", "words": nil}), 422)
	assertStatus(t, mia.Put("/api/vocab/lists/x", map[string]any{"lang": "en", "name": "n", "words": many(1)}), 422)
	// The model is checked before the list is looked for: an unknown list with a bad body is 422, with a good one 404
	assertStatus(t, mia.Put("/api/vocab/lists/999", map[string]any{"lang": "en", "name": "n", "words": []any{}}), 422)
	assertRefused(t, mia.Put("/api/vocab/lists/999", map[string]any{"lang": "en", "name": "n", "words": many(1)}), 404, "unknown")
	assertRefused(t, mia.Delete("/api/vocab/lists/999"), 404, "unknown")
}

func TestAListMovedToAnotherLanguageCountsThere(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	words := []any{map[string]any{"de": "a", "foreign": "b"}}
	for i := 0; i < 30; i++ {
		assertStatus(t, mia.Post("/api/vocab/lists", map[string]any{"lang": "fr", "name": fmt.Sprint("F", i), "words": words}), 200)
	}
	made := mia.Post("/api/vocab/lists", map[string]any{"lang": "en", "name": "E", "words": words})
	assertRefused(t, mia.Put(fmt.Sprintf("/api/vocab/lists/%d", made.Int("id")),
		map[string]any{"lang": "fr", "name": "E", "words": words}), 422, "too-many")
	// In its own language it is no new list
	assertStatus(t, mia.Put(fmt.Sprintf("/api/vocab/lists/%d", made.Int("id")),
		map[string]any{"lang": "en", "name": "E2", "words": words}), 200)
}

func TestWritesHaveTheLimitsOfTheirModel(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	write := func(key, glyph any, level any, clean any) map[string]any {
		return map[string]any{"key": key, "glyph": glyph, "level": level, "clean": clean}
	}
	post := func(writes any) int { return mia.Post("/api/writing/writes", map[string]any{"writes": writes}).Status }
	many := func(n int) []any {
		out := []any{}
		for i := 0; i < n; i++ {
			out = append(out, write(fmt.Sprint("k", i), "L", 1, true))
		}
		return out
	}
	for name, c := range map[string]struct {
		writes any
		want   int
	}{
		"fifty":        {many(50), 200},
		"fifty-one":    {many(51), 422},
		"none":         {[]any{}, 200},
		"null":         {nil, 422},
		"no key":       {[]any{write("", "L", 1, true)}, 422},
		"a long key":   {[]any{write(counted("k", 65), "L", 1, true)}, 422},
		"a 64 key":     {[]any{write(counted("k", 64), "L", 1, true)}, 200},
		"no glyph":     {[]any{write("k", "", 1, true)}, 422},
		"a long glyph": {[]any{write("k", "ABC", 1, true)}, 422},
		"two umlauts":  {[]any{write("k", "ÄÖ", 1, true)}, 200},
		"level 0":      {[]any{write("k", "L", 0, true)}, 422},
		"level 5":      {[]any{write("k", "L", 5, true)}, 422},
		"level 4":      {[]any{write("k", "L", 4, true)}, 200},
		"no clean":     {[]any{map[string]any{"key": "k", "glyph": "L", "level": 1}}, 422},
		"null clean":   {[]any{write("k", "L", 1, nil)}, 422},
		"null level":   {[]any{write("k", "L", nil, true)}, 422},
	} {
		if got := post(c.writes); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestTheIntroductionTakesItsOptionalFieldsAsTheModelDoes(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	post := func(body string) *apitest.Response {
		return mia.Send(rawRequest(t, "POST", "/api/writing/introduced", body, mia))
	}
	// key defaults to "" and is no Optional: null is refused; day is Optional: null is none
	for body, want := range map[string]int{
		`{"glyph": "A"}`:                                    200,
		`{"glyph": "A", "key": null}`:                       422,
		`{"glyph": "A", "key": 5}`:                          422,
		`{"glyph": "A", "key": "` + counted("k", 65) + `"}`: 422,
		`{"glyph": "A", "key": "` + counted("k", 64) + `"}`: 200,
		`{"glyph": "A", "day": null}`:                       200,
		`{"glyph": "A", "day": 5}`:                          422,
		`{"glyph": "A", "day": "2026-11-12x"}`:              422,
		`{"glyph": "A", "day": "2026-11-12"}`:               200,
		`{"glyph": "A", "day": ""}`:                         200,
		`{"glyph": "A", "day": "not a date"}`:               200,
		`{"glyph": ""}`:                                     422,
		`{"glyph": "ABC"}`:                                  422,
		`{"glyph": null}`:                                   422,
		`{}`:                                                422,
	} {
		if got := post(body).Status; got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}
}

// The day is read as Python's date.fromisoformat reads it: the week dates too.
func TestADayIsReadAsPythonReadsIt(t *testing.T) {
	for day, want := range map[string]string{
		"2026-11-11": "2026-11-11", "20261111": "2026-11-11", "2026-W46-2": "2026-11-10", "2026W462": "2026-11-10",
		"2026-W46": "2026-11-09", "2026W46": "2026-11-09", "2026-W53": "2026-11-12", "2026-11-31": "2026-11-12",
		"2026-W99-9": "2026-11-12", "2026111111": "2026-11-11", "2026-13-01": "2026-11-12", "٢٠٢٦-١١-١١": "2026-11-12",
		"2026-11-1x": "2026-11-12", "2026-09-12": "2026-11-12", "2026-09-13": "2026-09-13",
	} {
		w := apitest.New(t)
		mia := w.As("Mia")
		assertStatus(t, introduceOn(mia, "L", "k", day), 200)
		if got := introducedOn(t, w); got != want {
			t.Errorf("%q: %s, want %s", day, got, want)
		}
	}
}

func TestTextsHaveTheLimitsOfTheirModelAndAreMeasuredInCharacters(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	// 60 umlauts are 60 characters (120 bytes): in the model, then refused as too long in words; 61 are no model
	assertRefused(t, setTexts(papa, []string{counted("ä", 60)}, 2), 422, "too-long")
	answer := setTexts(papa, []string{counted("ä", 61)}, 2)
	assertStatus(t, answer, 422)
	if _, words := answer.Detail().([]any); !words {
		t.Errorf("the model should refuse 61 characters: %s", answer.Body)
	}
	hundred := make([]string, 100)
	assertRefused(t, setTexts(papa, hundred, 2), 422, "too-many")
	over := setTexts(papa, make([]string, 101), 2)
	if _, words := over.Detail().([]any); over.Status != 422 || !words {
		t.Errorf("101 texts: %d %s", over.Status, over.Body)
	}
	// Thirty umlauts are thirty letters; the full-width and the ligature are plain letters
	assertStatus(t, setTexts(papa, []string{counted("ä", 30), "ＭＩＡ １２３", "ﬁsch"}, 2), 200)
	apitest.EqualJSON(t, mustJSON(t, papa.Get("/api/players/2/writing").At("texts")), `["ÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄÄ", "MIA 123", "FISCH"]`)
	// "ß" stays as typed: refused, not made "SS"; so does a word that has it among others
	assertRefused(t, setTexts(papa, []string{"Straße"}, 2), 422, "letters")
	assertRefused(t, setTexts(papa, []string{"STRASSE", "ß"}, 2), 422, "letters")
	// A space of any kind is a space; none at the ends
	assertStatus(t, setTexts(papa, []string{"\u3000ICH\u00a0\u2003MAG\t\nDICH\u3000"}, 2), 200)
	apitest.EqualJSON(t, mustJSON(t, papa.Get("/api/players/2/writing").At("texts")), `["ICH MAG DICH"]`)
	assertStatus(t, papa.Put("/api/players/2/writing/texts", map[string]any{"texts": nil}), 422)
	assertStatus(t, papa.Put("/api/players/2/writing/texts", map[string]any{"texts": []any{nil}}), 422)
	assertStatus(t, papa.Put("/api/players/2/writing/texts", map[string]any{}), 422)
}

func TestTheSchoolResultsTakeAKeyAndOnlyTheLaddersOfTheFile(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	post := func(body string) int { return mia.Send(rawRequest(t, "POST", "/api/school/results", body, mia)).Status }
	for body, want := range map[string]int{
		`{"key": "a"}`:                                                                                              200,
		`{"key": "b", "zaehlen": null}`:                                                                             200,
		`{"key": "c", "zaehlen": {"step": 1, "results": []}}`:                                                       200,
		`{"key": "d", "zaehlen": {"step": 1, "results": [], "more": 1}}`:                                            200,
		`{"key": "e", "zaehlen": {"step": 0, "results": []}}`:                                                       422,
		`{"key": "f", "zaehlen": {"step": 7, "results": []}}`:                                                       422,
		`{"key": "g", "zaehlen": {"step": 1}}`:                                                                      422,
		`{"key": "h", "zaehlen": {"results": []}}`:                                                                  422,
		`{"key": "i", "zaehlen": {"step": 1, "results": null}}`:                                                     422,
		`{"key": "j", "zaehlen": {"step": null, "results": []}}`:                                                    422,
		`{"key": "k", "zaehlen": {"step": 1, "results": [true,true,true,true,true,true,true,true,true,true]}}`:      200,
		`{"key": "l", "zaehlen": {"step": 1, "results": [true,true,true,true,true,true,true,true,true,true,true]}}`: 422,
		`{"key": "m", "zaehlen": 5}`:                                                                                422,
		`{"key": "n", "zaehlen": []}`:                                                                               422,
		`{"key": "o", "lesen": null}`:                                                                               422,
		`{"key": "p", "Zaehlen": {"step": 1, "results": []}}`:                                                       422,
		`{"zaehlen": {"step": 1, "results": []}}`:                                                                   422,
		`{"key": "", "zaehlen": {"step": 1, "results": []}}`:                                                        422,
		`{"key": null}`:                       422,
		`{"key": "` + counted("k", 65) + `"}`: 422,
		`{"key": "` + counted("k", 64) + `"}`: 200,
		`[]`:                                  422,
		`{"key": "q", "key": "r"}`:            200,
	} {
		if got := post(body); got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}
	seen := map[string]bool{}
	for _, key := range mia.Get("/api/school").At("seen").([]any) {
		seen[key.(string)] = true
	}
	if !seen["r"] || seen["q"] || seen["o"] || seen["p"] {
		t.Errorf("seen %v", seen)
	}
}

func TestTheStepOfAParentIsAWholeNumber(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	put := func(body string) int {
		return papa.Send(rawRequest(t, "PUT", "/api/players/2/school", body, papa)).Status
	}
	for body, want := range map[string]int{
		`{"ladder": "zaehlen", "step": 2}`:                       200,
		`{"ladder": "zaehlen", "step": 2.0}`:                     422,
		`{"ladder": "zaehlen", "step": "2"}`:                     422,
		`{"ladder": "zaehlen", "step": null}`:                    422,
		`{"ladder": "zaehlen", "step": 99999999999999999999999}`: 422,
		`{"ladder": "zaehlen"}`:                                  422,
		`{"step": 2}`:                                            422,
		`{"ladder": "` + counted("z", 21) + `", "step": 2}`:      422,
		`{"ladder": null, "step": 2}`:                            422,
		`{"ladder": "zaehlen", "step": 2, "more": 1}`:            200,
	} {
		if got := put(body); got != want {
			t.Errorf("%s: %d, want %d", body, got, want)
		}
	}
}

// Everything behind the login asks for it before the body is read; the parents' routes are for parents, and know the person.
func TestTheLessonsAskForTheLoginAndParentsFirst(t *testing.T) {
	w := apitest.New(t)
	anyone := w.Browser()
	anyone.Headers["X-Requested-With"] = "brightville"
	mia, papa := w.As("Mia"), w.As("Papa")
	for _, room := range []string{"writing", "school", "vocab", "listen", "speak", "grammar", "reading", "dates"} {
		answer := anyone.Get("/api/" + room)
		if answer.Status != 401 || answer.Code() != "not_logged_in" {
			t.Errorf("GET %s: %d %s", room, answer.Status, answer.Body)
		}
		answer = anyone.Get("/api/players/2/" + room)
		if answer.Status != 401 || answer.Code() != "not_logged_in" {
			t.Errorf("GET players/2/%s: %d %s", room, answer.Status, answer.Body)
		}
		assertRefused(t, mia.Get("/api/players/2/"+room), 403, "parents_only")
		assertRefused(t, papa.Get("/api/players/99/"+room), 404, "unknown_person")
		assertStatus(t, papa.Get("/api/players/x/"+room), 422)
		assertStatus(t, papa.Get("/api/players/2/"+room), 200)
	}
	for _, r := range []struct{ method, path string }{
		{"POST", "/api/writing/writes"}, {"POST", "/api/writing/introduced"}, {"PUT", "/api/players/2/writing/texts"},
		{"POST", "/api/school/results"}, {"PUT", "/api/players/2/school"}, {"POST", "/api/vocab/lists"},
		{"PUT", "/api/vocab/lists/1"}, {"DELETE", "/api/vocab/lists/1"}, {"POST", "/api/vocab/results"},
		{"POST", "/api/listen/results"}, {"POST", "/api/speak/results"}, {"POST", "/api/grammar/results"},
		{"POST", "/api/reading/results"}, {"POST", "/api/dates/results"},
	} {
		// Without a body: the login is asked before the body is
		answer := anyone.Do(r.method, r.path, nil)
		if answer.Status != 401 || answer.Code() != "not_logged_in" {
			t.Errorf("%s %s: %d %s", r.method, r.path, answer.Status, answer.Body)
		}
	}
	for _, r := range []struct{ method, path string }{
		{"PUT", "/api/players/2/writing/texts"}, {"PUT", "/api/players/2/school"},
	} {
		assertRefused(t, mia.Do(r.method, r.path, nil), 403, "parents_only")
	}
	// A parent has no lists or answers of his own to send: only a child's own
	assertStatus(t, mia.Do("PATCH", "/api/vocab/lists/1", nil), 405)
}

// A change that has begun is finished when the client hangs up.
func TestALessonChangeIsFinishedWhenTheClientHangsUp(t *testing.T) {
	w := apitest.New(t)
	mia, papa := w.As("Mia"), w.As("Papa")
	hungUp, hangUp := context.WithCancel(context.Background())
	hangUp()
	send := func(b *apitest.Browser, method, path, body string) {
		t.Helper()
		answer := b.Send(rawRequest(t, method, path, body, b).WithContext(hungUp))
		if answer.Status != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, answer.Status, answer.Body)
		}
	}
	send(papa, "PUT", "/api/players/2/writing/texts", `{"texts": ["mia"]}`)
	send(mia, "POST", "/api/writing/introduced", `{"glyph": "L"}`)
	send(mia, "POST", "/api/writing/writes", `{"writes": [{"key": "k", "glyph": "L", "level": 1, "clean": false}]}`)
	send(mia, "POST", "/api/school/results", `{"key": "s", "rechnen": {"step": 1, "results": [true]}}`)
	send(papa, "PUT", "/api/players/2/school", `{"ladder": "zeit", "step": 4}`)
	send(mia, "POST", "/api/vocab/lists", `{"lang": "en", "name": "n", "words": [{"de": "a", "foreign": "b"}]}`)
	send(mia, "PUT", "/api/vocab/lists/1", `{"lang": "en", "name": "m", "words": [{"de": "a", "foreign": "b"}]}`)
	send(mia, "POST", "/api/vocab/results", `{"key": "v", "lang": "en", "answers": [{"word": "en:a:b", "right": true}]}`)
	send(mia, "POST", "/api/listen/results", `{"key": "l", "lang": "en", "answers": [{"scene": "en:a:b", "right": true}]}`)
	send(mia, "POST", "/api/speak/results", `{"key": "p", "lang": "en", "answers": [{"item": "en:speak:b", "right": true}]}`)
	send(mia, "POST", "/api/grammar/results", `{"key": "g", "lang": "en", "answers": [{"item": "en:a:b", "right": false}]}`)
	send(mia, "POST", "/api/reading/results", `{"key": "r", "lang": "en", "answers": [{"text": "en:a:b", "right": 3}]}`)
	send(mia, "POST", "/api/dates/results", `{"key": "d", "lang": "en", "answers": [{"kind": "en:a", "right": true}]}`)
	send(mia, "DELETE", "/api/vocab/lists/1", ``)
	for room, what := range map[string]string{
		"writing": `"texts":["MIA"]`, "school": `"rhythmus"`, "vocab": `"en:a:b":{"box":1`, "listen": `"en:a:b"`,
		"speak": `"en:speak:b"`, "grammar": `"missed":["en:a:b"]`, "reading": `"last_right":3`, "dates": `"en:a":{"recent":[true]}`,
	} {
		if body := strings.ReplaceAll(string(mia.Get("/api/"+room).Body), " ", ""); !strings.Contains(body, what) {
			t.Errorf("%s: %s lacks %s", room, body, what)
		}
	}
	if got := mia.Get("/api/vocab").At("lists").([]any); len(got) != 0 {
		t.Errorf("lists %v", got)
	}
	if got := mia.Get("/api/school").Int("zeit", "step"); got != 4 {
		t.Errorf("zeit %d", got)
	}
}
