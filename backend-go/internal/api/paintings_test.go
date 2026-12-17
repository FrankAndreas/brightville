package api_test

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/gallery"
)

func pictureURL(kind string, magic string, rest []byte) string {
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(append([]byte(magic), rest...))
}

var (
	png  = pictureURL("image/png", "\x89PNG\r\n\x1a\n", []byte(strings.Repeat("x", 100)))
	jpeg = pictureURL("image/jpeg", "\xff\xd8\xff", []byte(strings.Repeat("y", 50)))
)

// keep is Python's keep(browser, pid, image=PNG, thumb=JPEG).
func keep(b *apitest.Browser, pid, image, thumb string) *apitest.Response {
	if image == "" {
		image = png
	}
	if thumb == "" {
		thumb = jpeg
	}
	return b.Put("/api/paintings/"+pid, map[string]any{"image": image, "thumb": thumb})
}

func paintingIDs(b *apitest.Browser) []string {
	ids := []string{}
	for _, p := range b.Get("/api/paintings").List() {
		ids = append(ids, p.(map[string]any)["id"].(string))
	}
	return ids
}

func equalStrings(a, b []string) bool { return strings.Join(a, "\x00") == strings.Join(b, "\x00") }

func TestAChildKeepsAPaintingAndFindsItAgain(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	assertStatus(t, keep(mia, "p-1", "", ""), 200)
	listing := mia.Get("/api/paintings").List()
	if ids := paintingIDs(mia); !equalStrings(ids, []string{"p-1"}) {
		t.Errorf("ids %v", ids)
	}
	if _, ok := listing[0].(map[string]any)["updated"].(float64); !ok {
		t.Errorf("updated is no number: %v", listing[0])
	}
	image := mia.Get("/api/paintings/p-1/image")
	assertStatus(t, image, 200)
	if got := image.Header.Get("Content-Type"); got != "image/png" {
		t.Errorf("content type %q", got)
	}
	if !strings.HasPrefix(string(image.Body), "\x89PNG") {
		t.Errorf("body %q", image.Body)
	}
	thumb := mia.Get("/api/paintings/p-1/thumb")
	if got := thumb.Header.Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("content type %q", got)
	}
	// Private to whoever is logged in, and never stale after painting further
	cache := image.Header.Get("Cache-Control")
	if !strings.Contains(cache, "private") || !strings.Contains(cache, "no-cache") {
		t.Errorf("cache-control %q", cache)
	}
}

func TestNewestFirstAndPaintingFurtherMovesItToTheFront(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	keep(mia, "a", "", "")
	keep(mia, "b", "", "")
	keep(mia, "a", strings.Replace(png, "eHh4", "enp6", 1), "")
	if ids := paintingIDs(mia); !equalStrings(ids, []string{"a", "b"}) {
		t.Errorf("ids %v", ids)
	}
}

func TestEachChildSeesOnlyTheirOwn(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	keep(mia, "mine", "", "")
	ben := w.As("Ben")
	if got := len(ben.Get("/api/paintings").List()); got != 0 {
		t.Errorf("Ben sees %d", got)
	}
	assertStatus(t, ben.Get("/api/paintings/mine/image"), 404)
	// The same name for Ben is a painting of his own, and Mia's stays as it was
	keep(ben, "mine", strings.Replace(png, "eHh4", "enp6", 1), "")
	if !strings.HasPrefix(string(mia.Get("/api/paintings/mine/image").Body), "\x89PNG") {
		t.Error("Mia's painting is gone")
	}
	assertStatus(t, ben.Delete("/api/paintings/mine"), 200)
	if ids := paintingIDs(mia); !equalStrings(ids, []string{"mine"}) {
		t.Errorf("ids %v", ids)
	}
}

func TestOnlyTheNewestAreKept(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	for i := 0; i < gallery.MaxPaintings+2; i++ {
		keep(mia, fmt.Sprintf("p%02d", i), "", "")
	}
	ids := paintingIDs(mia)
	if len(ids) != gallery.MaxPaintings {
		t.Fatalf("%d kept", len(ids))
	}
	for _, id := range ids {
		if id == "p00" || id == "p01" {
			t.Errorf("%s is kept", id)
		}
	}
	if want := fmt.Sprintf("p%02d", gallery.MaxPaintings+1); ids[0] != want {
		t.Errorf("first %s, want %s", ids[0], want)
	}
}

func TestAChildDeletesAPainting(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	keep(mia, "p", "", "")
	deleted := mia.Delete("/api/paintings/p")
	assertStatus(t, deleted, 200)
	deleted.EqualJSON(`{"ok": true}`)
	if got := len(mia.Get("/api/paintings").List()); got != 0 {
		t.Errorf("%d left", got)
	}
	assertRefused(t, mia.Delete("/api/paintings/p"), 404, "unknown_painting")
}

func TestOnlyPicturesAreTaken(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	gif := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("GIF89a"))
	for name, answer := range map[string]*apitest.Response{
		"html":       keep(mia, "p", "data:text/html;base64,PGI+", ""),
		"not base64": keep(mia, "p", "data:image/png;base64,not base64!", ""),
		"gif":        keep(mia, "p", gif, ""),
		"thumb url":  keep(mia, "p", "", "https://example.com/x.jpg"),
		"long id":    keep(mia, strings.Repeat("x", 65), "", ""),
	} {
		if answer.Status != 422 {
			t.Errorf("%s: %d %s", name, answer.Status, answer.Body)
		}
	}
	if got := keep(mia, "../etc", png, "").Status; got != 404 && got != 422 {
		t.Errorf("../etc: %d", got)
	}
	if got := len(mia.Get("/api/paintings").List()); got != 0 {
		t.Errorf("%d kept", got)
	}
}

func TestAPaintingTooLargeIsRefused(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	big := pictureURL("image/png", "\x89PNG\r\n\x1a\n", []byte(strings.Repeat("x", gallery.MaxImageBytes)))
	assertRefused(t, keep(mia, "big", big, ""), 413, "too_large")
}

func TestPaintingsNeedALogin(t *testing.T) {
	w := apitest.New(t)
	stranger := w.Browser()
	stranger.Headers["X-Requested-With"] = "brightville"
	assertStatus(t, stranger.Get("/api/paintings"), 401)
	assertStatus(t, stranger.Get("/api/paintings/p/image"), 401)
}

// Not in Python's tests: the limits and refusals of the picture check that its tests leave out.
func TestThePictureLimitsAreTheirOwn(t *testing.T) {
	mia := apitest.New(t).As("Mia")
	// A thumbnail has its own, smaller limit: 300 KiB
	bigThumb := pictureURL("image/jpeg", "\xff\xd8\xff", []byte(strings.Repeat("y", gallery.MaxThumbBytes)))
	assertRefused(t, keep(mia, "p", "", bigThumb), 413, "too_large")
	// Exactly at the limit is fine
	atLimit := pictureURL("image/jpeg", "\xff\xd8\xff", []byte(strings.Repeat("y", gallery.MaxThumbBytes-3)))
	assertStatus(t, keep(mia, "p", "", atLimit), 200)
	// Longer than the schema allows is a 422 of the schema, before the picture is looked at
	assertStatus(t, keep(mia, "q", "", "data:image/jpeg;base64,"+strings.Repeat("A", 500*1024)), 422)
	// Body: missing members, a number, null
	assertStatus(t, mia.Put("/api/paintings/p", map[string]any{"image": png}), 422)
	assertStatus(t, mia.Put("/api/paintings/p", map[string]any{"image": png, "thumb": nil}), 422)
	assertStatus(t, mia.Put("/api/paintings/p", map[string]any{"image": 5, "thumb": jpeg}), 422)
	// Another thing than image or thumb
	assertRefused(t, mia.Get("/api/paintings/p/original"), 404, "unknown_painting")
	// The type is the one that was sent; a JPEG for the image is kept as one
	keep(mia, "j", jpeg, png)
	if got := mia.Get("/api/paintings/j/image").Header.Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("content type %q", got)
	}
	// A picture that says PNG but is a JPEG is none
	assertRefused(t, keep(mia, "k", pictureURL("image/png", "\xff\xd8\xff", nil), ""), 422, "not_a_picture")
}

// Every painting is newer than the last of its child's, even when they come within one millisecond.
func TestEachPaintingIsNewerThanTheLast(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	// The clock stands still
	var stamps []float64
	for _, id := range []string{"a", "b", "c"} {
		stamps = append(stamps, keep(mia, id, "", "").At("updated").(float64))
	}
	if !(stamps[0] < stamps[1] && stamps[1] < stamps[2]) {
		t.Errorf("stamps %v", stamps)
	}
	if ids := paintingIDs(mia); !equalStrings(ids, []string{"c", "b", "a"}) {
		t.Errorf("ids %v", ids)
	}
}

// The tests hold two uploads open (their bodies never end), and a third waits for one of them: nothing of the third is
// read or answered, and other requests go on.
func TestAThirdUploadWaitsForOneOfTheFirstTwo(t *testing.T) {
	w := apitest.New(t)
	mia := w.As("Mia")
	body := fmt.Sprintf(`{"image": %q, "thumb": %q}`, png, jpeg)
	type upload struct {
		writer *io.PipeWriter
		done   chan *apitest.Response
	}
	start := func(id string, reader io.Reader) chan *apitest.Response {
		done := make(chan *apitest.Response, 1)
		req := httptest.NewRequest(http.MethodPut, "/api/paintings/"+id, reader)
		req.Host = "testserver"
		req.Header.Set("Content-Type", "application/json")
		for name, value := range mia.Headers {
			req.Header.Set(name, value)
		}
		go func() { done <- mia.Send(req) }()
		return done
	}
	var open []upload
	for _, id := range []string{"first", "second"} {
		reader, writer := io.Pipe()
		open = append(open, upload{writer, start(id, reader)})
	}
	// Give the two time to be in
	time.Sleep(100 * time.Millisecond)
	third := start("third", strings.NewReader(body))
	select {
	case answer := <-third:
		t.Fatalf("the third upload was answered while two were open: %d", answer.Status)
	case <-time.After(300 * time.Millisecond):
	}
	// Others are not held back
	assertStatus(t, mia.Get("/api/paintings"), 200)
	// One finishes, and the third has its turn
	go func() {
		open[0].writer.Write([]byte(body))
		open[0].writer.Close()
	}()
	select {
	case answer := <-third:
		assertStatus(t, answer, 200)
	case <-time.After(5 * time.Second):
		t.Fatal("the third upload never had its turn")
	}
	assertStatus(t, <-open[0].done, 200)
	open[1].writer.Write([]byte(body))
	open[1].writer.Close()
	assertStatus(t, <-open[1].done, 200)
	if ids := paintingIDs(mia); len(ids) != 3 {
		t.Errorf("ids %v", ids)
	}
}
