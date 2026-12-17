package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_listen.py, test_speak.py, test_grammar.py, test_reading.py and test_dates.py: what the Oberstufe's rooms keep.

func sendResults(who *apitest.Browser, room, key, lang string, answers ...map[string]any) *apitest.Response {
	list := []any{}
	for _, a := range answers {
		list = append(list, a)
	}
	return who.Post("/api/"+room+"/results", map[string]any{"key": key, "lang": lang, "answers": list})
}

func progressOf(t *testing.T, answer *apitest.Response, name string) string {
	t.Helper()
	return string(mustJSON(t, answer.At("progress", name)))
}

// A parent sees the record without the keys; a child may not look; nobody is unknown.
func assertParentsSee(t *testing.T, w *apitest.World, room string) *apitest.Response {
	t.Helper()
	seen := w.As("Papa").Get("/api/players/2/" + room)
	assertStatus(t, seen, 200)
	if _, there := seen.JSON()["seen"]; there {
		t.Errorf("a parent's answer names the keys: %s", seen.Body)
	}
	assertStatus(t, w.As("Mia").Get("/api/players/2/"+room), 403)
	return seen
}

func hasKey(list []any, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// listen

func listenSend(who *apitest.Browser, key string, answers []map[string]any, lang string) *apitest.Response {
	return sendResults(who, "listen", key, lang, answers...)
}

func scene(name string, right bool) map[string]any {
	return map[string]any{"scene": name, "right": right}
}

func TestListenResultsMoveTheRecordOnce(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := listenSend(mia, "k1", []map[string]any{scene("en:travel:platform", true)}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:travel:platform")),
		`{"right": 1, "last_right": "2026-11-12", "last_asked": "2026-11-12"}`)
	if !hasKey(state.At("seen").([]any), "k1") {
		t.Errorf("seen %v", state.At("seen"))
	}
	again := listenSend(mia, "k1", []map[string]any{scene("en:travel:platform", true)}, "en")
	if got := again.Int("progress", "en:travel:platform", "right"); got != 1 {
		t.Errorf("right %d", got)
	}
	if got := mia.Get("/api/listen").Int("progress", "en:travel:platform", "right"); got != 1 {
		t.Errorf("right %d", got)
	}
}

func TestAWrongAnswerOnlyMarksItAsked(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := listenSend(mia, "k", []map[string]any{scene("en:food:menu", false)}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:food:menu")),
		`{"right": 0, "last_right": null, "last_asked": "2026-11-12"}`)
	listenSend(mia, "k2", []map[string]any{scene("en:food:menu", true)}, "en")
	state = listenSend(mia, "k3", []map[string]any{scene("en:food:menu", false)}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:food:menu")),
		`{"right": 1, "last_right": "2026-11-12", "last_asked": "2026-11-12"}`)
}

func TestListenResultsNeverCrossLanguages(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := listenSend(mia, "k", []map[string]any{scene("fr:travel:gare", true)}, "en")
	apitest.EqualJSON(t, mustJSON(t, state.At("progress")), `{}`)
	assertStatus(t, listenSend(mia, "k4", []map[string]any{scene("x", true)}, "de"), 422)
}

func TestParentsSeeWhatHeUnderstood(t *testing.T) {
	w := apitest.New(t)
	listenSend(w.As("Mia"), "k", []map[string]any{scene("en:travel:platform", true)}, "en")
	seen := assertParentsSee(t, w, "listen")
	if got := seen.Int("progress", "en:travel:platform", "right"); got != 1 {
		t.Errorf("right %d", got)
	}
}

// speak

func speakSend(who *apitest.Browser, key string, answers []map[string]any, lang string) *apitest.Response {
	return sendResults(who, "speak", key, lang, answers...)
}

func item(name string, right bool) map[string]any {
	return map[string]any{"item": name, "right": right}
}

func TestSpeakResultsMoveTheRecordOnce(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := speakSend(mia, "k1", []map[string]any{
		item("en:speak:travel:window", true), item("en:speak:sentence:food:menu", false),
	}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:speak:travel:window")),
		`{"right": 1, "last_right": "2026-11-12", "last_asked": "2026-11-12"}`)
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:speak:sentence:food:menu")),
		`{"right": 0, "last_right": null, "last_asked": "2026-11-12"}`)
	if !hasKey(state.At("seen").([]any), "k1") {
		t.Errorf("seen %v", state.At("seen"))
	}
	again := speakSend(mia, "k1", []map[string]any{item("en:speak:travel:window", true)}, "en")
	if got := again.Int("progress", "en:speak:travel:window", "right"); got != 1 {
		t.Errorf("right %d", got)
	}
	if got := mia.Get("/api/speak").Int("progress", "en:speak:travel:window", "right"); got != 1 {
		t.Errorf("right %d", got)
	}
}

func TestOnlySpeakingKeysOfTheRoundsLanguage(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := speakSend(mia, "k", []map[string]any{
		item("fr:speak:travel:gare", true), item("en:travel:window", true), item("en:speakx", true),
	}, "en")
	apitest.EqualJSON(t, mustJSON(t, state.At("progress")), `{}`)
	assertStatus(t, speakSend(mia, "k2", []map[string]any{item("x", true)}, "de"), 422)
}

func TestParentsSeeWhatHeSaid(t *testing.T) {
	w := apitest.New(t)
	speakSend(w.As("Mia"), "k", []map[string]any{item("fr:speak:own:la gare|der bahnhof", true)}, "fr")
	seen := assertParentsSee(t, w, "speak")
	if got := seen.Int("progress", "fr:speak:own:la gare|der bahnhof", "right"); got != 1 {
		t.Errorf("right %d", got)
	}
	assertStatus(t, w.As("Papa").Get("/api/players/99/speak"), 404)
}

// grammar

func grammarSend(who *apitest.Browser, key string, answers []map[string]any, lang string) *apitest.Response {
	return sendResults(who, "grammar", key, lang, answers...)
}

func TestResultsBuildTheRecordPerTopic(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := grammarSend(mia, "k1", []map[string]any{
		item("en:modals:3", true), item("en:modals:5", false), item("en:passive:1", true),
	}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:modals")), `{"recent": [true, false], "missed": ["en:modals:5"]}`)
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:passive")), `{"recent": [true], "missed": []}`)
	if !hasKey(state.At("seen").([]any), "k1") {
		t.Errorf("seen %v", state.At("seen"))
	}
	state = grammarSend(mia, "k2", []map[string]any{item("en:modals:5", true)}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:modals")), `{"recent": [true, false, true], "missed": []}`)
	apitest.EqualJSON(t, mustJSON(t, mia.Get("/api/grammar").At("progress", "en:modals", "recent")), `[true, false, true]`)
}

func TestTheRecordKeepsTheLast20(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	answers := []map[string]any{}
	want := []string{}
	for i := 0; i < 25; i++ {
		answers = append(answers, item(fmt.Sprintf("en:modals:%d", i), i%2 == 0))
		if i >= 5 {
			want = append(want, fmt.Sprint(i%2 == 0))
		}
	}
	grammarSend(mia, "a", answers, "en")
	recent := mia.Get("/api/grammar").At("progress", "en:modals", "recent")
	apitest.EqualJSON(t, mustJSON(t, recent), "["+strings.Join(want, ",")+"]")
	if len(recent.([]any)) != 20 {
		t.Errorf("%d answers", len(recent.([]any)))
	}
}

func TestGrammarTheSameKeyCountsOnce(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	grammarSend(mia, "k", []map[string]any{item("en:modals:1", true)}, "en")
	state := grammarSend(mia, "k", []map[string]any{item("en:modals:1", true)}, "en")
	apitest.EqualJSON(t, mustJSON(t, state.At("progress", "en:modals", "recent")), `[true]`)
}

func TestOtherLanguagesAndOddItemsAreSkipped(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := grammarSend(mia, "k", []map[string]any{item("fr:articles:1", true), item("en:x", true)}, "en")
	apitest.EqualJSON(t, mustJSON(t, state.At("progress")), `{}`)
	assertStatus(t, grammarSend(mia, "k2", []map[string]any{item("de:x:1", true)}, "de"), 422)
}

func TestParentsSeeHisGrammar(t *testing.T) {
	w := apitest.New(t)
	grammarSend(w.As("Mia"), "k", []map[string]any{item("en:modals:1", false)}, "en")
	seen := assertParentsSee(t, w, "grammar")
	apitest.EqualJSON(t, mustJSON(t, seen.At("progress", "en:modals", "missed")), `["en:modals:1"]`)
}

// reading

func readingSend(who *apitest.Browser, key string, answers []map[string]any, lang string) *apitest.Response {
	return sendResults(who, "reading", key, lang, answers...)
}

func text(name string, right int) map[string]any { return map[string]any{"text": name, "right": right} }

func TestAVisitIsRecordedOnce(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := readingSend(mia, "k1", []map[string]any{text("en:travel:hostel", 3)}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:travel:hostel")),
		`{"reads": 1, "last_read": "2026-11-12", "last_right": 3}`)
	if !hasKey(state.At("seen").([]any), "k1") {
		t.Errorf("seen %v", state.At("seen"))
	}
	again := readingSend(mia, "k1", []map[string]any{text("en:travel:hostel", 3)}, "en")
	if got := again.Int("progress", "en:travel:hostel", "reads"); got != 1 {
		t.Errorf("reads %d", got)
	}
	later := readingSend(mia, "k2", []map[string]any{text("en:travel:hostel", 4)}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, later, "en:travel:hostel")),
		`{"reads": 2, "last_read": "2026-11-12", "last_right": 4}`)
	if got := mia.Get("/api/reading").Int("progress", "en:travel:hostel", "reads"); got != 2 {
		t.Errorf("reads %d", got)
	}
}

func TestOtherLanguagesOddKeysAndCountsAreRefusedOrSkipped(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := readingSend(mia, "k", []map[string]any{text("fr:travel:gare", 2), text("en:x", 1)}, "en")
	apitest.EqualJSON(t, mustJSON(t, state.At("progress")), `{}`)
	assertStatus(t, readingSend(mia, "k2", []map[string]any{text("en:travel:a", 5)}, "en"), 422)
}

func TestParentsSeeHisReading(t *testing.T) {
	w := apitest.New(t)
	readingSend(w.As("Mia"), "k", []map[string]any{text("en:travel:hostel", 2)}, "en")
	seen := assertParentsSee(t, w, "reading")
	if got := seen.Int("progress", "en:travel:hostel", "last_right"); got != 2 {
		t.Errorf("last_right %d", got)
	}
}

// dates

func datesSend(who *apitest.Browser, key string, answers []map[string]any, lang string) *apitest.Response {
	return sendResults(who, "dates", key, lang, answers...)
}

func kind(name string, right bool) map[string]any {
	return map[string]any{"kind": name, "right": right}
}

func TestResultsBuildTheRecordPerKind(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := datesSend(mia, "k1", []map[string]any{
		kind("en:spelling", true), kind("en:spelling", false), kind("en:clock-words", true),
	}, "en")
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:spelling")), `{"recent": [true, false]}`)
	apitest.EqualJSON(t, []byte(progressOf(t, state, "en:clock-words")), `{"recent": [true]}`)
	if !hasKey(state.At("seen").([]any), "k1") {
		t.Errorf("seen %v", state.At("seen"))
	}
	again := datesSend(mia, "k1", []map[string]any{kind("en:spelling", true)}, "en")
	apitest.EqualJSON(t, mustJSON(t, again.At("progress", "en:spelling", "recent")), `[true, false]`)
}

func TestTheRecordKeepsTheLast10(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	answers := []map[string]any{}
	want := []string{}
	for i := 0; i < 14; i++ {
		answers = append(answers, kind("en:spelling", i%3 == 0))
		if i >= 4 {
			want = append(want, fmt.Sprint(i%3 == 0))
		}
	}
	datesSend(mia, "a", answers, "en")
	recent := mia.Get("/api/dates").At("progress", "en:spelling", "recent")
	apitest.EqualJSON(t, mustJSON(t, recent), "["+strings.Join(want, ",")+"]")
}

func TestOtherLanguagesAndOddKindsAreSkipped(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := datesSend(mia, "k", []map[string]any{kind("fr:spelling", true), kind("en", true), kind("en:", true)}, "en")
	apitest.EqualJSON(t, mustJSON(t, state.At("progress")), `{}`)
}

func TestParentsSeeHisDates(t *testing.T) {
	w := apitest.New(t)
	datesSend(w.As("Mia"), "k", []map[string]any{kind("en:date-words", false)}, "en")
	seen := assertParentsSee(t, w, "dates")
	apitest.EqualJSON(t, mustJSON(t, seen.At("progress", "en:date-words")), `{"recent": [false]}`)
}
