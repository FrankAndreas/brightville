package gallery_test

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/gallery"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

// Not a test of Python's: the answer of the Python backend's own paintings.picture to every data URL and limit of
// testdata/pictures_by_python.golden (made by pictures_by_python.py): the same picture or the same refusal, for the
// base64 that Python decodes without validating, white space and padding among it, and the same limits.
func TestAPictureIsReadAsPythonReadsIt(t *testing.T) {
	file, err := os.Open("testdata/pictures_by_python.golden")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 1<<20)
	n := 0
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), "\t")
		switch fields[0] {
		case "SPACES":
			// \s of Python's regular expressions is the white space Go's unicode.IsSpace has, and U+001C..U+001F
			var spaces []rune
			if err := json.Unmarshal([]byte(fields[1]), &spaces); err != nil {
				t.Fatal(err)
			}
			want := map[rune]bool{}
			for _, r := range spaces {
				want[r] = true
			}
			for r := rune(0); r <= 0x10ffff; r++ {
				if pytext.IsSpace(r) != want[r] {
					t.Errorf("U+%04X: white space here %v, in Python %v", r, pytext.IsSpace(r), want[r])
				}
			}
		case "PICTURE":
			var url string
			if err := json.Unmarshal([]byte(fields[1]), &url); err != nil {
				t.Fatal(err)
			}
			limit, _ := strconv.Atoi(fields[2])
			raw, kind, err := gallery.Picture(url, limit)
			got := "OK " + kind + " " + hex.EncodeToString(raw)
			var refused *gallery.Refused
			if errors.As(err, &refused) {
				got = "REFUSED " + refused.Code
			}
			if got != fields[3] {
				t.Errorf("Picture(%s, %d) = %.100s, Python: %.100s", fields[1], limit, got, fields[3])
			}
			n++
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if n < 1000 {
		t.Errorf("only %d pictures", n)
	}
}
