package films_test

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/frankandreas/brightville/backend-go/internal/films"
)

const id = "dQw4w9WgXcQ"

func TestReadsTheFilmFromEveryCommonLink(t *testing.T) {
	for _, url := range []string{
		"https://www.youtube.com/watch?v=" + id,
		"https://youtube.com/watch?v=" + id + "&t=42s",
		"https://m.youtube.com/watch?feature=share&v=" + id,
		"https://youtu.be/" + id,
		"https://youtu.be/" + id + "?si=abc",
		"https://www.youtube.com/shorts/" + id,
		"https://www.youtube.com/embed/" + id,
		"https://www.youtube-nocookie.com/embed/" + id,
		"https://www.youtube.com/live/" + id,
		"youtube.com/watch?v=" + id,
		"  https://youtu.be/" + id + "  ",
	} {
		if got, ok := films.YoutubeID(url); !ok || got != id {
			t.Errorf("YoutubeID(%q) = %q, %v", url, got, ok)
		}
	}
}

func TestRefusesAnythingElse(t *testing.T) {
	for _, url := range []string{
		"",
		"https://vimeo.com/12345",
		"https://www.youtube.com/watch?v=short",
		"https://www.youtube.com/channel/UCabcdefghijklmnopqrstuv",
		"https://evil.example/watch?v=" + id,
		"https://youtube.com.evil.example/watch?v=" + id,
		"javascript:alert(1)//youtu.be/" + id,
	} {
		if got, ok := films.YoutubeID(url); ok {
			t.Errorf("YoutubeID(%q) = %q", url, got)
		}
	}
}

// Not a test of Python's: the answer of the Python backend's own youtube_id to every link of
// testdata/youtube_by_python.golden (made by youtube_by_python.py). Where Python raises an exception (a 500 there) the
// link is no film here.
func TestReadsLinksAsPythonDoes(t *testing.T) {
	file, err := os.Open("testdata/youtube_by_python.golden")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	n := 0
	for scanner.Scan() {
		quoted, want, _ := strings.Cut(scanner.Text(), "\t")
		var url string
		if err := json.Unmarshal([]byte(quoted), &url); err != nil {
			t.Fatal(err)
		}
		got, ok := films.YoutubeID(url)
		switch {
		case want == "NONE" || want == "ERROR":
			if ok {
				t.Errorf("YoutubeID(%s) = %q, Python: %s", quoted, got, want)
			}
		case !ok:
			t.Errorf("YoutubeID(%s) is none, Python: %s", quoted, want)
		default:
			var wantID string
			if err := json.Unmarshal([]byte(strings.TrimPrefix(want, "ID ")), &wantID); err != nil {
				t.Fatal(err)
			}
			if got != wantID {
				t.Errorf("YoutubeID(%s) = %q, Python: %q", quoted, got, wantID)
			}
		}
		n++
	}
	if n < 300 {
		t.Errorf("only %d links", n)
	}
}
