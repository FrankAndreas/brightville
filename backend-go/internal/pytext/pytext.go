// Package pytext has the Python string operations the settings and logins rely on, which the Python backend had:
// Go's own differ in places.
package pytext

import (
	"strings"
	"unicode"
)

// isSpace is Python's whitespace: Go's unicode.IsSpace lacks the separators U+001C..U+001F.
func isSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// Strip is Python's str.strip(): Python's whitespace trimmed from both ends.
func Strip(s string) string { return strings.TrimFunc(s, isSpace) }
