package pydate_test

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/pydate"
)

// Python's date.fromisoformat on 12 thousand and more texts (testdata/fromisoformat_by_python.py): the same date, or the same refusal.
func TestFromISOIsPythonsFromisoformat(t *testing.T) {
	file, err := os.Open("testdata/fromisoformat.golden")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	checked, valid := 0, 0
	for scanner.Scan() {
		quoted, want, found := strings.Cut(scanner.Text(), "\t")
		if !found {
			t.Fatalf("bad line %q", scanner.Text())
		}
		var text string
		if err := json.Unmarshal([]byte(quoted), &text); err != nil {
			t.Fatal(err)
		}
		got := "-"
		if date, ok := pydate.FromISO(text); ok {
			got = pydate.ISO(date)
			valid++
		}
		if got != want {
			t.Errorf("%q: %s, Python %s", text, got, want)
		}
		checked++
	}
	if checked < 1000 || valid < 1000 {
		t.Errorf("only %d texts, %d of them dates", checked, valid)
	}
}
