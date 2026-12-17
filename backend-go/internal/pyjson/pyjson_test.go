package pyjson_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/pyjson"
)

func TestADictIsWrittenAsPythonsJsonDumpsDoes(t *testing.T) {
	m := pyjson.NewMap()
	if got := m.Dumps(); got != "{}" {
		t.Errorf("empty: %s", got)
	}
	m.Set("neck", "schal")
	m.Set("head", "kappe")
	m.Set("neck", "tuch") // an old key keeps its place
	if got := m.Dumps(); got != `{"neck": "tuch", "head": "kappe"}` {
		t.Errorf("dumps: %s", got)
	}
	m.Delete("neck")
	m.Set("neck", "schal") // a new one goes last
	if got := m.Dumps(); got != `{"head": "kappe", "neck": "schal"}` {
		t.Errorf("dumps: %s", got)
	}
	raw, _ := json.Marshal(m)
	if string(raw) != `{"head":"kappe","neck":"schal"}` {
		t.Errorf("answer: %s", raw)
	}
}

func TestTextIsQuotedAsPythonDoes(t *testing.T) {
	for in, want := range map[string]string{
		"plain":      `"plain"`,
		"a\"b\\c":    `"a\"b\\c"`,
		"line\nend":  `"line\nend"`,
		"\x01":       `"\u0001"`,
		"\x7f":       "\"\x7f\"",
		"Käse":       `"K\u00e4se"`,
		"\U0001F600": `"\ud83d\ude00"`,
		"<&>":        `"<&>"`,
	} {
		if got := pyjson.Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestMembersComeInOrderAndOfARepeatedKeyTheLastValueCounts(t *testing.T) {
	pairs, ok := pyjson.Members([]byte(` {"b": 1, "a": 2, "b": 3, "c": null} `))
	if !ok {
		t.Fatal("not an object")
	}
	var got []string
	for _, p := range pairs {
		got = append(got, p.Key+"="+string(p.Value))
	}
	if want := []string{"b=3", "a=2", "c=null"}; !reflect.DeepEqual(got, want) {
		t.Errorf("members %v, want %v", got, want)
	}
	for _, bad := range []string{``, `[]`, `"x"`, `{"a": 1`, `{"a": 1} {}`, `{"a": 1}x`, `{1: 2}`} {
		if _, ok := pyjson.Members([]byte(bad)); ok {
			t.Errorf("%q is no object", bad)
		}
	}
}

func TestAStoredObjectIsReadInOrderAndWhatIsNoStringIsLeftOut(t *testing.T) {
	m, ok := pyjson.ParseMap(`{"z": "1", "a": "2", "n": 3, "l": [1], "x": null}`)
	if !ok || m.Dumps() != `{"z": "1", "a": "2"}` {
		t.Errorf("%v %v", m, ok)
	}
	for _, text := range []string{"{not json", "[1, 2]", `"bett"`, "null", ""} {
		if _, ok := pyjson.ParseMap(text); ok {
			t.Errorf("%q is no object", text)
		}
	}
}

func TestChangesKeepTheOrderOfTheRequest(t *testing.T) {
	var c pyjson.Changes
	if err := json.Unmarshal([]byte(`{"neck": null, "body": "tshirt", "neck": "schal"}`), &c); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.Keys, []string{"neck", "body"}) || *c.Values["neck"] != "schal" || *c.Values["body"] != "tshirt" {
		t.Errorf("%v", c)
	}
	if err := json.Unmarshal([]byte(`{"neck": 5}`), &c); err == nil {
		t.Error("a number is neither an id nor null")
	}
}

func TestDumpsAreJSONDumpsOfAList(t *testing.T) {
	if got := pyjson.DumpsBools(nil); got != "[]" {
		t.Errorf("none: %s", got)
	}
	if got := pyjson.DumpsBools([]bool{true, false, true}); got != "[true, false, true]" {
		t.Errorf("bools: %s", got)
	}
	if got := pyjson.DumpsStrings([]string{}); got != "[]" {
		t.Errorf("no strings: %s", got)
	}
	// json.dumps(["a", "é", "\"q\\", "😀"])
	if got := pyjson.DumpsStrings([]string{"a", "é", "\"q\\", "😀"}); got != `["a", "\u00e9", "\"q\\", "\ud83d\ude00"]` {
		t.Errorf("strings: %s", got)
	}
}
