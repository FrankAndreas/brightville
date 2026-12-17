package api_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
)

// tests/test_vocab.py: the Oberstufe's vocabulary: his own lists (per language) and how well he knows each word.

func vocabWords(n int) []any {
	list := []any{}
	for i := 0; i < n; i++ {
		list = append(list, map[string]any{"de": fmt.Sprintf("Wort %d", i), "foreign": fmt.Sprintf("word %d", i)})
	}
	return list
}

func newList(who *apitest.Browser, lang, name string, n int) *apitest.Response {
	return who.Post("/api/vocab/lists", map[string]any{"lang": lang, "name": name, "words": vocabWords(n)})
}

func listNames(who *apitest.Browser) []string {
	names := []string{}
	for _, list := range who.Get("/api/vocab").At("lists").([]any) {
		names = append(names, list.(map[string]any)["name"].(string))
	}
	return names
}

func TestAListIsMadeChangedAndDeleted(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	made := newList(mia, "en", "Unit 3", 3)
	assertStatus(t, made, 200)
	if made.At("lang") != "en" || made.At("name") != "Unit 3" || len(made.At("words").([]any)) != 3 {
		t.Errorf("made %s", made.Body)
	}
	id := made.Int("id")
	changed := mia.Put(fmt.Sprintf("/api/vocab/lists/%d", id),
		map[string]any{"lang": "en", "name": "Unit 4", "words": vocabWords(2)})
	if changed.At("name") != "Unit 4" || len(changed.At("words").([]any)) != 2 {
		t.Errorf("changed %s", changed.Body)
	}
	if got := strings.Join(listNames(mia), ","); got != "Unit 4" {
		t.Errorf("lists %s", got)
	}
	deleted := mia.Delete(fmt.Sprintf("/api/vocab/lists/%d", id))
	assertStatus(t, deleted, 200)
	if got := deleted.At("lists").([]any); len(got) != 0 {
		t.Errorf("lists %v", got)
	}
	if got := mia.Get("/api/vocab").At("lists").([]any); len(got) != 0 {
		t.Errorf("lists %v", got)
	}
}

func TestListsAreHisOwn(t *testing.T) {
	w := apitest.New(t)
	mia, ben := w.As("Mia"), w.As("Ben")
	made := newList(mia, "en", "Unit 3", 3)
	id := made.Int("id")
	if got := ben.Get("/api/vocab").At("lists").([]any); len(got) != 0 {
		t.Errorf("lists %v", got)
	}
	assertStatus(t, ben.Put(fmt.Sprintf("/api/vocab/lists/%d", id),
		map[string]any{"lang": "en", "name": "x", "words": vocabWords(1)}), 404)
	assertStatus(t, ben.Delete(fmt.Sprintf("/api/vocab/lists/%d", id)), 404)
	if got := mia.Get("/api/vocab").At("lists").([]any); len(got) != 1 {
		t.Errorf("lists %v", got)
	}
}

func TestListLimits(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	for i := 0; i < 30; i++ {
		assertStatus(t, newList(mia, "en", fmt.Sprintf("L%d", i), 1), 200)
	}
	assertRefused(t, newList(mia, "en", "L30", 1), 422, "too-many")
	assertStatus(t, newList(mia, "fr", "F", 1), 200)
	assertRefused(t, newList(mia, "fr", "Unit 3", 61), 422, "too-long")
	long := mia.Post("/api/vocab/lists", map[string]any{
		"lang": "fr", "name": "x", "words": []any{map[string]any{"de": strings.Repeat("a", 61), "foreign": "b"}},
	})
	assertRefused(t, long, 422, "too-long")
	assertRefused(t, mia.Post("/api/vocab/lists",
		map[string]any{"lang": "fr", "name": strings.Repeat("x", 41), "words": vocabWords(1)}), 422, "too-long")
	assertRefused(t, mia.Post("/api/vocab/lists",
		map[string]any{"lang": "fr", "name": "  ", "words": vocabWords(1)}), 422, "empty")
	assertRefused(t, mia.Post("/api/vocab/lists",
		map[string]any{"lang": "fr", "name": "x", "words": []any{}}), 422, "empty")
	blank := mia.Post("/api/vocab/lists", map[string]any{
		"lang": "fr", "name": "x", "words": []any{map[string]any{"de": " ", "foreign": "b"}},
	})
	assertRefused(t, blank, 422, "empty")
	assertStatus(t, mia.Post("/api/vocab/lists",
		map[string]any{"lang": "de", "name": "x", "words": vocabWords(1)}), 422)
}

func vocabResults(who *apitest.Browser, key, lang string, answers ...map[string]any) *apitest.Response {
	list := []any{}
	for _, a := range answers {
		list = append(list, a)
	}
	return who.Post("/api/vocab/results", map[string]any{"key": key, "lang": lang, "answers": list})
}

func TestResultsMoveBoxesOnce(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	right := map[string]any{"word": "en:travel:station", "right": true}
	state := vocabResults(mia, "k1", "en", right)
	apitest.EqualJSON(t, mustJSON(t, state.At("progress", "en:travel:station")), `{"box": 1, "due": "2026-11-13"}`)
	if !hasKey(state.At("seen").([]any), "k1") {
		t.Errorf("seen %v", state.At("seen"))
	}
	again := vocabResults(mia, "k1", "en", right)
	apitest.EqualJSON(t, mustJSON(t, again.At("progress", "en:travel:station")), `{"box": 1, "due": "2026-11-13"}`)
	wrong := vocabResults(mia, "k2", "en", map[string]any{"word": "en:travel:station", "right": false})
	apitest.EqualJSON(t, mustJSON(t, wrong.At("progress", "en:travel:station")), `{"box": 1, "due": "2026-11-13"}`)
}

func TestVocabResultsNeverCrossLanguages(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	state := vocabResults(mia, "k", "en", map[string]any{"word": "fr:travel:gare", "right": true})
	state.EqualJSON(`{"lists": [], "progress": {}, "seen": ["k"]}`)
}

func TestParentsSeeHisVocab(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	newList(mia, "en", "Unit 3", 3)
	vocabResults(mia, "k", "en", map[string]any{"word": "en:own:word 0", "right": true})
	seen := papa.Get("/api/players/2/vocab")
	lists := seen.At("lists").([]any)
	if len(lists) != 1 || lists[0].(map[string]any)["name"] != "Unit 3" {
		t.Errorf("lists %v", lists)
	}
	if got := seen.Int("progress", "en:own:word 0", "box"); got != 1 {
		t.Errorf("box %d", got)
	}
	assertStatus(t, mia.Get("/api/players/2/vocab"), 403)
}
