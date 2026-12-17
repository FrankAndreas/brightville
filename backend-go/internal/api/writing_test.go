package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_writing.py: Schreiben on the server: her words and sentences (written by the parents), how well she knows each
// letter (three in a row up or down) and how many new letters a day she may meet.

func writingState(b *apitest.Browser) *apitest.Response { return b.Get("/api/writing") }

func introduce(b *apitest.Browser, glyph, key string) *apitest.Response {
	if key == "" {
		key = "i-" + glyph
	}
	return b.Post("/api/writing/introduced", map[string]any{"glyph": glyph, "key": key})
}

func writeGlyph(b *apitest.Browser, glyph string, level int, clean bool, key string) *apitest.Response {
	return b.Post("/api/writing/writes", map[string]any{
		"writes": []any{map[string]any{"key": key, "glyph": glyph, "level": level, "clean": clean}},
	})
}

func setTexts(b *apitest.Browser, texts []string, personID int) *apitest.Response {
	return b.Put(fmt.Sprintf("/api/players/%d/writing/texts", personID), map[string]any{"texts": texts})
}

func putLetter(t *testing.T, w *apitest.World, glyph string, level int, introducedOn string, personID int) {
	t.Helper()
	if _, err := w.DB.Exec(
		"INSERT INTO writing_letters (person_id, glyph, level, streak, introduced_on) VALUES (?, ?, ?, 0, ?)",
		personID, glyph, level, introducedOn,
	); err != nil {
		t.Fatal(err)
	}
}

func writingTexts(b *apitest.Browser) []string {
	texts := []string{}
	for _, text := range writingState(b).At("texts").([]any) {
		texts = append(texts, text.(string))
	}
	return texts
}

func TestANewChildHasNoTextsAndTwoNewLetters(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	writingState(mia).EqualJSON(`{"texts": [], "letters": {}, "new_left_today": 2}`)
}

func TestParentsSetTextsNormalized(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	answer := setTexts(papa, []string{"lena", "  ich  mag dich ", "ä"}, 2)
	assertStatus(t, answer, 200)
	want := "LENA,ICH MAG DICH,Ä"
	apitest.EqualJSON(t, mustJSON(t, answer.At("texts")), `["LENA", "ICH MAG DICH", "Ä"]`)
	if got := strings.Join(writingTexts(mia), ","); got != want {
		t.Errorf("her texts: %s", got)
	}
	apitest.EqualJSON(t, mustJSON(t, papa.Get("/api/players/2/writing").At("texts")), `["LENA", "ICH MAG DICH", "Ä"]`)
}

func TestRefusedTexts(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	assertRefused(t, setTexts(papa, []string{"Grüße"}, 2), 422, "letters")
	assertRefused(t, setTexts(papa, []string{"HALLO!"}, 2), 422, "letters")
	assertRefused(t, setTexts(papa, []string{"  "}, 2), 422, "empty")
	assertRefused(t, setTexts(papa, []string{strings.Repeat("A", 31)}, 2), 422, "too-long")
	assertStatus(t, setTexts(papa, []string{strings.Repeat("A", 30)}, 2), 200)
	assertRefused(t, setTexts(papa, []string{"MIA", "mia"}, 2), 422, "exists")
	many := []string{}
	for i := 0; i < 21; i++ {
		many = append(many, fmt.Sprintf("A%d", i))
	}
	assertRefused(t, setTexts(papa, many, 2), 422, "too-many")
	if got := writingTexts(mia); strings.Join(got, ",") != strings.Repeat("A", 30) {
		t.Errorf("texts %v", got)
	}
}

func TestOnlyParentsSetTexts(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	assertStatus(t, setTexts(mia, []string{"MIA"}, 2), 403)
}

func TestTextsForSomeoneUnknown(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	assertStatus(t, setTexts(papa, []string{"MIA"}, 99), 404)
}

func TestIntroducingPutsALetterAtLevelOne(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	after := introduce(mia, "L", "")
	apitest.EqualJSON(t, mustJSON(t, after.At("letters", "L")), `{"level": 1, "streak": 0, "practised_at": null}`)
	if got := after.Int("new_left_today"); got != 1 {
		t.Errorf("new_left_today %d", got)
	}
}

func TestIntroducingTwiceIsOnce(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	introduce(mia, "L", "")
	assertStatus(t, introduce(mia, "L", "again"), 200)
	if got := writingState(mia).Int("new_left_today"); got != 1 {
		t.Errorf("new_left_today %d", got)
	}
}

func TestUnknownGlyph(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	assertRefused(t, introduce(mia, "ß", ""), 404, "unknown")
}

func TestTwoNewLettersADayThen409(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	introduce(mia, "L", "")
	introduce(mia, "E", "")
	assertRefused(t, introduce(mia, "N", ""), 409, "no_new_today")
	apitest.SetTime(t, "2026-11-13 08:00")
	if got := writingState(mia).Int("new_left_today"); got != 2 {
		t.Errorf("new_left_today %d", got)
	}
	// The day's pace is set by the letters from before today: today's own new letters don't lower it
	assertStatus(t, introduce(mia, "N", ""), 200)
	if got := writingState(mia).Int("new_left_today"); got != 1 {
		t.Errorf("new_left_today %d", got)
	}
	assertStatus(t, introduce(mia, "O", ""), 200)
	assertRefused(t, introduce(mia, "P", ""), 409, "no_new_today")
}

func TestThePaceOfADayWithThreeWeakLettersFromBefore(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, g := range "ABC" {
		putLetter(t, w, string(g), 1, "2026-11-11", 2)
	}
	assertStatus(t, introduce(mia, "L", ""), 200)
	assertRefused(t, introduce(mia, "E", ""), 409, "no_new_today")
}

func TestPacingHoldsBack(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	for _, g := range "ABC" {
		putLetter(t, w, string(g), 1, "2026-11-11", 2)
	}
	if got := writingState(mia).Int("new_left_today"); got != 1 {
		t.Errorf("new_left_today %d", got)
	}
	for _, g := range "DE" {
		putLetter(t, w, string(g), 1, "2026-11-11", 2)
	}
	if got := writingState(mia).Int("new_left_today"); got != 0 {
		t.Errorf("new_left_today %d", got)
	}
	assertRefused(t, introduce(mia, "L", ""), 409, "no_new_today")
}

func letter(t *testing.T, b *apitest.Browser, glyph, field string) int {
	t.Helper()
	return writingState(b).Int("letters", glyph, field)
}

func TestThreeCleanUpThreeBumpyDown(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	introduce(mia, "L", "")
	for i := 0; i < 3; i++ {
		writeGlyph(mia, "L", 1, true, fmt.Sprintf("c%d", i))
	}
	if got := letter(t, mia, "L", "level"); got != 2 {
		t.Errorf("level %d", got)
	}
	if got := letter(t, mia, "L", "streak"); got != 0 {
		t.Errorf("streak %d", got)
	}
	for i := 0; i < 3; i++ {
		writeGlyph(mia, "L", 2, false, fmt.Sprintf("b%d", i))
	}
	if got := letter(t, mia, "L", "level"); got != 1 {
		t.Errorf("level %d", got)
	}
	for i := 0; i < 3; i++ {
		writeGlyph(mia, "L", 1, false, fmt.Sprintf("bb%d", i))
	}
	if got := letter(t, mia, "L", "level"); got != 1 {
		t.Errorf("level %d", got)
	}
	writeGlyph(mia, "L", 1, true, "x1")
	writeGlyph(mia, "L", 1, true, "x2")
	writeGlyph(mia, "L", 1, false, "x3")
	apitest.EqualJSON(t, mustJSON(t, writingState(mia).At("letters", "L")),
		`{"level": 1, "streak": -1, "practised_at": "2026-11-12T10:00:00+01:00"}`)
}

func TestKnownIsTheTop(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	putLetter(t, w, "M", 4, "2026-11-11", 2)
	for i := 0; i < 3; i++ {
		writeGlyph(mia, "M", 4, true, fmt.Sprintf("k%d", i))
	}
	if got := letter(t, mia, "M", "level"); got != 4 {
		t.Errorf("level %d", got)
	}
}

func TestWritesAtAnotherLevelOrForNewLettersAreIgnored(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	introduce(mia, "L", "")
	for i := 0; i < 3; i++ {
		writeGlyph(mia, "L", 2, true, fmt.Sprintf("w%d", i))
	}
	apitest.EqualJSON(t, mustJSON(t, writingState(mia).At("letters", "L")),
		`{"level": 1, "streak": 0, "practised_at": null}`)
	assertStatus(t, writeGlyph(mia, "Q", 1, true, "q"), 200)
	if _, there := writingState(mia).At("letters").(map[string]any)["Q"]; there {
		t.Error("Q is in her letters")
	}
}

func TestAWriteCountsOncePerKey(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	introduce(mia, "L", "")
	for i := 0; i < 3; i++ {
		writeGlyph(mia, "L", 1, true, "same")
	}
	if got := letter(t, mia, "L", "streak"); got != 1 {
		t.Errorf("streak %d", got)
	}
}

func TestSeveralWritesInOneRequest(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	introduce(mia, "L", "")
	writes := []any{}
	for i := 0; i < 3; i++ {
		writes = append(writes, map[string]any{"key": fmt.Sprintf("k%d", i), "glyph": "L", "level": 1, "clean": true})
	}
	after := mia.Post("/api/writing/writes", map[string]any{"writes": writes})
	if got := after.Int("letters", "L", "level"); got != 2 {
		t.Errorf("level %d", got)
	}
}

func TestEachChildHasTheirOwn(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	introduce(mia, "L", "")
	setTexts(papa, []string{"MIA"}, 2)
	ben := w.As("Ben")
	writingState(ben).EqualJSON(`{"texts": [], "letters": {}, "new_left_today": 2}`)
}

func TestTextsWithCombiningMarksOrLigatures(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	// An umlaut pasted as A + U+0308, and the "fi" ligature some keyboards make
	answer := setTexts(papa, []string{"A\u0308PFEL", "\ufb01sch"}, 2)
	assertStatus(t, answer, 200)
	apitest.EqualJSON(t, mustJSON(t, answer.At("texts")), `["ÄPFEL", "FISCH"]`)
}

func introducedOn(t *testing.T, w *apitest.World) string {
	t.Helper()
	var day string
	if err := w.DB.QueryRow("SELECT introduced_on FROM writing_letters WHERE glyph = 'L'").Scan(&day); err != nil {
		t.Fatal(err)
	}
	return day
}

func introduceOn(b *apitest.Browser, glyph, key, day string) *apitest.Response {
	return b.Post("/api/writing/introduced", map[string]any{"glyph": glyph, "key": key, "day": day})
}

func TestAnIntroductionMadeOfflineYesterdayCountsForYesterday(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	answer := introduceOn(mia, "L", "k", "2026-11-11")
	assertStatus(t, answer, 200)
	if got := answer.Int("new_left_today"); got != 2 {
		t.Errorf("new_left_today %d", got)
	}
	if got := introducedOn(t, w); got != "2026-11-11" {
		t.Errorf("day %s", got)
	}
}

func TestAnIntroductionDatedInTheFutureCountsForToday(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	answer := introduceOn(mia, "L", "k", "2027-01-01")
	if got := answer.Int("new_left_today"); got != 1 {
		t.Errorf("new_left_today %d", got)
	}
}

func TestYesterdayHadItsOwnLimit(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	for _, g := range []string{"A", "B"} {
		introduceOn(mia, g, g, "2026-11-11")
	}
	assertRefused(t, introduceOn(mia, "C", "C", "2026-11-11"), 409, "no_new_today")
	if got := writingState(mia).Int("new_left_today"); got != 2 {
		t.Errorf("new_left_today %d", got)
	}
}

func writeKeys(t *testing.T, w *apitest.World) []string {
	t.Helper()
	rows, err := w.DB.Query("SELECT key FROM writing_keys")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	keys := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	return keys
}

func TestOldWriteKeysAreForgottenAndIntroductionsKeepNone(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	introduce(mia, "L", "")
	writeGlyph(mia, "L", 1, true, "old")
	if keys := writeKeys(t, w); strings.Join(keys, ",") != "old" {
		t.Errorf("keys %v", keys)
	}
	apitest.SetTime(t, "2027-03-01 10:00")
	writeGlyph(mia, "L", 1, true, "new")
	if keys := writeKeys(t, w); strings.Join(keys, ",") != "new" {
		t.Errorf("keys %v", keys)
	}
}

func TestADayLongPastCountsAsToday(t *testing.T) {
	// A device whose clock was reset (a dead battery) would put every new letter on one old day
	mia := apitest.New(t).As("Mia")
	answer := introduceOn(mia, "L", "k", "1970-01-01")
	if got := answer.Int("new_left_today"); got != 1 {
		t.Errorf("new_left_today %d", got)
	}
}

func TestADayWithinSixtyDaysIsKept(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	introduceOn(mia, "L", "k", "2026-09-14")
	if got := introducedOn(t, w); got != "2026-09-14" {
		t.Errorf("day %s", got)
	}
}
