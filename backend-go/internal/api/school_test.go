package api_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/shared"
)

// tests/test_school.py: the School's Lehrplan 21 ladders on the server, each moving up by itself after two visits' worth
// of answers with a few misses on the first try at most.

var ladderNames = []string{"zaehlen", "rechnen", "reimen", "muster", "zeit", "raum", "rhythmus"}

// schoolLadders is the ladders of the answer, without the keys the server has seen.
func schoolLadders(t *testing.T, b *apitest.Browser) map[string]any {
	t.Helper()
	answer := b.Get("/api/school").JSON()
	out := map[string]any{}
	for _, name := range ladderNames {
		out[name] = answer[name]
	}
	return out
}

func ladder(t *testing.T, b *apitest.Browser, name string) string {
	t.Helper()
	return string(mustJSON(t, schoolLadders(t, b)[name]))
}

// ladderIs fails the test unless the ladder is at this step with this window (a JSON list).
func ladderIs(t *testing.T, b *apitest.Browser, name string, step int, window string) {
	t.Helper()
	apitest.EqualJSON(t, []byte(ladder(t, b, name)), fmt.Sprintf(`{"step": %d, "window": %s}`, step, window))
}

type results struct {
	step    int
	results []bool
}

func result(step int, answers ...bool) results { return results{step, answers} }

// body is the result as the page sends it.
func (r results) body() map[string]any {
	return map[string]any{"step": r.step, "results": append([]bool{}, r.results...)}
}

func sendSchool(b *apitest.Browser, key string, zaehlen, rechnen results) *apitest.Response {
	return b.Post("/api/school/results", map[string]any{
		"key":     key,
		"zaehlen": zaehlen.body(),
		"rechnen": rechnen.body(),
	})
}

// sendOnly is a result naming only some ladders, as the Reimhaus sends.
func sendOnly(b *apitest.Browser, key string, ladders map[string]results) *apitest.Response {
	body := map[string]any{"key": key}
	for name, r := range ladders {
		body[name] = r.body()
	}
	return b.Post("/api/school/results", body)
}

func setStep(b *apitest.Browser, name string, step any, personID int) *apitest.Response {
	return b.Put(fmt.Sprintf("/api/players/%d/school", personID), map[string]any{"ladder": name, "step": step})
}

func trues(n int) []bool {
	list := make([]bool, n)
	for i := range list {
		list[i] = true
	}
	return list
}

func TestANewChildStartsZaehlen1Rechnen1(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	apitest.EqualJSON(t, mustJSON(t, schoolLadders(t, mia)), `{
		"zaehlen": {"step": 1, "window": []},
		"rechnen": {"step": 1, "window": []},
		"reimen": {"step": 1, "window": []},
		"muster": {"step": 1, "window": []},
		"zeit": {"step": 1, "window": []},
		"raum": {"step": 1, "window": []},
		"rhythmus": {"step": 1, "window": []}}`)
}

func TestANewChildStaysAtRechnen1AfterAVisitWithOnlyZaehlen(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	assertStatus(t, mia.Post("/api/visits", map[string]any{"building": "school", "stars": 3, "key": "v1"}), 200)
	sendSchool(mia, "a", result(1, true, true, true), result(1))
	ladderIs(t, mia, "rechnen", 1, `[]`)
	// And the visit's Rechnen answers, sent after the Stars, still count
	assertStatus(t, mia.Post("/api/visits", map[string]any{"building": "school", "stars": 3, "key": "v2"}), 200)
	sendSchool(mia, "b", result(1), result(1, true, true))
	ladderIs(t, mia, "rechnen", 1, `[true, true]`)
}

func TestTheResultsItHasAreNamedSoADeviceCanLetThemGo(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	sendSchool(mia, "a", result(1), result(1, true))
	sendSchool(mia, "b", result(1), result(1, true))
	seen := map[string]bool{}
	for _, key := range mia.Get("/api/school").At("seen").([]any) {
		seen[key.(string)] = true
	}
	if len(seen) != 2 || !seen["a"] || !seen["b"] {
		t.Errorf("seen %v", seen)
	}
}

func TestAStepMustBeAWholeNumber(t *testing.T) {
	w := apitest.New(t)
	papa := w.As("Papa")
	assertStatus(t, setStep(papa, "zaehlen", true, 2), 422)
	assertStatus(t, setStep(papa, "zaehlen", 2.5, 2), 422)
}

func TestSixAnswersWithOneMissMoveZaehlenUp(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	sendSchool(mia, "a", result(1, true, true, false), result(1))
	answer := sendSchool(mia, "b", result(1, true, true, true), result(1))
	apitest.EqualJSON(t, mustJSON(t, answer.At("zaehlen")), `{"step": 2, "window": []}`)
}

func TestTwoMissesInSixDontMove(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	sendSchool(mia, "a", result(1, true, false, true), result(1))
	sendSchool(mia, "b", result(1, true, false, true), result(1))
	sendSchool(mia, "c", result(1, true), result(1))
	ladderIs(t, mia, "zaehlen", 1, `[false, true, true, false, true, true]`)
}

func TestFewerThanSixAnswersDontMove(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	sendSchool(mia, "a", result(1, trues(5)...), result(1))
	ladderIs(t, mia, "zaehlen", 1, `[true, true, true, true, true]`)
}

func TestRechnenNeedsFour(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	sendSchool(mia, "a", result(1), result(1, true, true))
	ladderIs(t, mia, "rechnen", 1, `[true, true]`)
	sendSchool(mia, "b", result(1), result(1, true, true))
	ladderIs(t, mia, "rechnen", 2, `[]`)
}

func TestTheSameKeyCountsOnce(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	sendSchool(mia, "a", result(1), result(1, true, true))
	sendSchool(mia, "a", result(1), result(1, true, true))
	ladderIs(t, mia, "rechnen", 1, `[true, true]`)
}

func TestResultAtAnOldStepIsIgnored(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	setStep(papa, "zaehlen", 3, 2)
	sendSchool(mia, "a", result(1, trues(6)...), result(1))
	ladderIs(t, mia, "zaehlen", 3, `[]`)
}

func TestStep6Stays6(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	setStep(papa, "rechnen", 6, 2)
	sendSchool(mia, "a", result(1), result(6, trues(4)...))
	ladderIs(t, mia, "rechnen", 6, `[]`)
}

func TestAParentSetsAStepAndTheWindowEmpties(t *testing.T) {
	w := apitest.New(t)
	papa, mia := w.As("Papa"), w.As("Mia")
	sendSchool(mia, "a", result(1, true, true), result(1))
	answer := setStep(papa, "zaehlen", 4, 2)
	assertStatus(t, answer, 200)
	apitest.EqualJSON(t, mustJSON(t, answer.At("zaehlen")), `{"step": 4, "window": []}`)
	apitest.EqualJSON(t, mustJSON(t, papa.Get("/api/players/2/school").At("zaehlen")), `{"step": 4, "window": []}`)
}

func TestAChildCannotSetAStep(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	assertStatus(t, setStep(mia, "zaehlen", 4, 2), 403)
}

func TestBadStepsAndLaddersAreRefused(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	assertRefused(t, setStep(papa, "zaehlen", 0, 2), 422, "bad_step")
	assertRefused(t, setStep(papa, "zaehlen", 7, 2), 422, "bad_step")
	assertRefused(t, setStep(papa, "lesen", 2, 2), 422, "unknown")
}

func TestAnUnknownPersonIs404(t *testing.T) {
	papa := apitest.New(t).As("Papa")
	assertStatus(t, setStep(papa, "zaehlen", 2, 99), 404)
	assertStatus(t, papa.Get("/api/players/99/school"), 404)
}

// The four rungs the other ladders share: ten answers with two misses move up, a result naming only one leaves the
// others, and a parent sets the step.
func TestTenAnswersWithTwoMissesMoveTheOtherLaddersUp(t *testing.T) {
	for _, name := range []string{"reimen", "muster", "zeit", "raum", "rhythmus"} {
		t.Run(name, func(t *testing.T) {
			mia := apitest.New(t).As("Mia")
			sendOnly(mia, "a", map[string]results{name: result(1, true, false, true, true, true)})
			answer := sendOnly(mia, "b", map[string]results{name: result(1, true, true, false, true, true)})
			apitest.EqualJSON(t, mustJSON(t, answer.At(name)), `{"step": 2, "window": []}`)
		})
	}
}

func TestThreeMissesInTenDontMoveReimen(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	sendOnly(mia, "a", map[string]results{"reimen": result(1, false, false, true, true, true)})
	sendOnly(mia, "b", map[string]results{"reimen": result(1, false, true, true, true, true)})
	if got := mia.Get("/api/school").Int("reimen", "step"); got != 1 {
		t.Errorf("step %d", got)
	}
}

func TestAResultWithOnlyOneLadderLeavesTheOthers(t *testing.T) {
	// reimen leaves zaehlen, muster leaves reimen, zeit leaves muster, raum leaves zeit
	for _, pair := range [][2]string{{"reimen", "zaehlen"}, {"muster", "reimen"}, {"zeit", "muster"}, {"raum", "zeit"}} {
		t.Run(pair[0], func(t *testing.T) {
			mia := apitest.New(t).As("Mia")
			assertStatus(t, sendOnly(mia, "a", map[string]results{pair[0]: result(1, true)}), 200)
			ladderIs(t, mia, pair[1], 1, `[]`)
			ladderIs(t, mia, pair[0], 1, `[true]`)
		})
	}
}

func TestAnOldResultWithoutReimenStillCounts(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	assertStatus(t, sendSchool(mia, "a", result(1), result(1, true, true)), 200)
	apitest.EqualJSON(t, mustJSON(t, mia.Get("/api/school").At("rechnen", "window")), `[true, true]`)
}

func TestAParentSetsTheLadders(t *testing.T) {
	for name, step := range map[string]int{"reimen": 4, "muster": 5, "zeit": 3, "raum": 6, "rhythmus": 3} {
		t.Run(name, func(t *testing.T) {
			papa := apitest.New(t).As("Papa")
			answer := setStep(papa, name, step, 2)
			apitest.EqualJSON(t, mustJSON(t, answer.At(name)), fmt.Sprintf(`{"step": %d, "window": []}`, step))
		})
	}
}

func TestANewChildStartsMusterAt1(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	apitest.EqualJSON(t, mustJSON(t, mia.Get("/api/school").At("muster")), `{"step": 1, "window": []}`)
}

func TestTheLadderRulesComeFromTheFileThePageReadsToo(t *testing.T) {
	// One table for the server and the page (shared/ladders.json): they can't disagree in front of her
	dir, err := shared.Find(".")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "ladders.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file []struct {
		ID     string `json:"id"`
		Window int    `json:"window"`
		Misses int    `json:"misses"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	ladders := apitest.Shared(t).Ladders
	if len(ladders) != len(file) || len(file) != len(ladderNames) {
		t.Fatalf("ladders %+v, file %+v", ladders, file)
	}
	for i, l := range file {
		if ladders[i] != (shared.Ladder{ID: l.ID, Window: l.Window, Misses: l.Misses}) || l.ID != ladderNames[i] {
			t.Errorf("ladder %d: %+v, file %+v", i, ladders[i], l)
		}
	}
}

func TestAResultForALadderThisServerDoesntKnowIsRefusedSoItWaits(t *testing.T) {
	// A newer page talking to an older server during an update: refused (the device keeps it), not silently lost
	mia := apitest.New(t).As("Mia")
	answer := mia.Post("/api/school/results", map[string]any{
		"key": "new", "lesen": map[string]any{"step": 1, "results": []bool{true}},
	})
	assertStatus(t, answer, 422)
	for _, key := range mia.Get("/api/school").At("seen").([]any) {
		if key == "new" {
			t.Error("the key was taken")
		}
	}
}

func TestTheResultsBodyNamesEveryLadderOfTheSharedFile(t *testing.T) {
	// Every ladder of the file is a key the body takes, and nothing else but "key" (Python: SchoolResultsIn.model_fields)
	mia := apitest.New(t).As("Mia")
	for _, name := range ladderNames {
		body := map[string]any{"key": "k-" + name, name: map[string]any{"step": 1, "results": []bool{true}}}
		assertStatus(t, mia.Post("/api/school/results", body), 200)
	}
}
