package writing_test

import (
	"bufio"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/game"
	"github.com/frankandreas/brightville/backend-go/internal/writing"
)

const bases, last = "AaOuIsf", 0x2FFFF

func outcome(text string) string {
	kept, err := writing.Check([]string{text})
	var refused *game.Refused
	if errors.As(err, &refused) {
		return refused.Code
	}
	if err != nil {
		return err.Error()
	}
	return "ok:" + kept[0]
}

func decode(t *testing.T, codes string) string {
	t.Helper()
	var text strings.Builder
	for _, hex := range strings.Fields(codes) {
		cp, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		text.WriteRune(rune(cp))
	}
	return text.String()
}

// What Python's writing.check makes of a text (testdata/check_by_python.py): every code point alone, and some letters followed
// by every code point up to U+2FFFF; the golden file has the texts that are not "letters". Unicode's NFKC, the spaces
// (re's \s and str.strip), the capitals and the umlaut pasted in two pieces, all as Python has them.
func TestCheckIsPythonsCheckOnEveryCodePoint(t *testing.T) {
	file, err := os.Open("testdata/check.golden")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	want := map[string]string{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		codes, result, found := strings.Cut(scanner.Text(), "\t")
		if !found {
			t.Fatalf("bad line %q", scanner.Text())
		}
		want[decode(t, codes)] = result
	}
	if len(want) < 1000 {
		t.Fatalf("only %d texts in the golden file", len(want))
	}
	check := func(text string) {
		// U+A7F1 (a modifier letter capital S) is new in Unicode 17, which x/text has and Python 3.14 (Unicode 16) has not: it is
		// "S" here and refused there. The one difference of the two tables; Python 3.15 will agree.
		if strings.ContainsRune(text, 0xA7F1) {
			return
		}
		expected, listed := want[text]
		if !listed {
			expected = "letters"
		}
		delete(want, text)
		if got := outcome(text); got != expected {
			t.Errorf("%+q: %q, Python %q", text, got, expected)
		}
	}
	for cp := rune(0); cp <= 0x10FFFF; cp++ {
		if cp < 0xD800 || cp > 0xDFFF {
			check(string(cp))
		}
	}
	for _, base := range bases {
		for cp := rune(0); cp <= last; cp++ {
			if cp < 0xD800 || cp > 0xDFFF {
				check(string(base) + string(cp))
			}
		}
	}
	for _, text := range []string{
		"a  b", "a\u00a0b", "\u2003a\u2003", "a\x1cb", "A\u0308\u0308", "\ufb01\ufb02", "ａｂｃ１２３", "ß", "ẞ", "a\u200bb",
	} {
		check(text)
	}
	for text, result := range want {
		t.Errorf("the golden file has %+q (%s), nothing here made it", text, result)
	}
}

func TestTextsAreCheckedInOrder(t *testing.T) {
	for _, c := range []struct {
		texts []string
		want  string
	}{
		{[]string{"ok", "  ", "Grüße"}, "empty"},
		{[]string{"ok", "ß"}, "letters"},
		{[]string{"MIA", strings.Repeat("a", 31), "mia"}, "too-long"},
		{[]string{"MIA", "mia"}, "exists"},
		{make([]string, 21), "too-many"},
	} {
		_, err := writing.Check(c.texts)
		var refused *game.Refused
		if !errors.As(err, &refused) || refused.Code != c.want {
			t.Errorf("%q: %v, want %s", c.texts, err, c.want)
		}
	}
}
