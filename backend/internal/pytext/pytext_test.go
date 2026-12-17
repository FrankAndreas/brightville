package pytext

import "testing"

func TestStripIsPythonsStrip(t *testing.T) {
	for in, want := range map[string]string{
		"  a b \n": "a b", "\x1c\x1fx\x1d": "x", "": "", " \t ": "", "\u00a0y\u2003": "y",
	} {
		if got := Strip(in); got != want {
			t.Errorf("Strip(%q) = %q, want %q", in, got, want)
		}
	}
}
