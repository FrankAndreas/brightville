// Package gallery is each child's paintings from Malen, so the gallery is the same on every device. Only the newest
// MaxPaintings stay (paintings.py).
package gallery

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/frankandreas/brightville/backend-go/internal/clock"
	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
	"github.com/frankandreas/brightville/backend-go/internal/stickers"
)

// The limits: how many paintings a child keeps, and the largest picture and thumbnail (their bytes, after decoding).
const (
	MaxPaintings   = 30
	MaxImageBytes  = 6 * 1024 * 1024
	MaxThumbBytes  = 300 * 1024
	idPattern      = `^[A-Za-z0-9_-]{1,64}$`
	pngMagic       = "\x89PNG\r\n\x1a\n"
	jpegMagic      = "\xff\xd8\xff"
	pngDataPrefix  = "data:image/png;base64,"
	jpegDataPrefix = "data:image/jpeg;base64,"
)

// IDPattern is what a painting's id looks like (for the route's path).
const IDPattern = idPattern

// Refused is a picture that can't be kept; Code says why: not_a_picture or too_large.
type Refused struct{ Code string }

func (r *Refused) Error() string { return r.Code }

// Gallery is the paintings of the database.
type Gallery struct{ DB *sql.DB }

// Picture is the bytes and type of a PNG or JPEG data URL; a Refused for anything else or anything too large. It is no
// work for a transaction: it reads and decodes megabytes.
func Picture(dataURL string, limit int) ([]byte, string, error) {
	kind, magic, text := "", "", ""
	switch {
	case strings.HasPrefix(dataURL, pngDataPrefix):
		kind, magic, text = "image/png", pngMagic, dataURL[len(pngDataPrefix):]
	case strings.HasPrefix(dataURL, jpegDataPrefix):
		kind, magic, text = "image/jpeg", jpegMagic, dataURL[len(jpegDataPrefix):]
	default:
		return nil, "", &Refused{"not_a_picture"}
	}
	// The text of the data URL's pattern: the base64 alphabet, "=" and what Python's \s matches
	if text == "" || strings.IndexFunc(text, func(r rune) bool { return !inText(r) }) >= 0 {
		return nil, "", &Refused{"not_a_picture"}
	}
	// Base64 is a third larger than what it holds: a quick refusal before decoding a huge string
	if utf8.RuneCountInString(text) > limit*4/3+16 {
		return nil, "", &Refused{"too_large"}
	}
	// Python encodes the text as ASCII before it decodes it, and fails for anything else (white space of Unicode)
	if len(text) != utf8.RuneCountInString(text) {
		return nil, "", &Refused{"not_a_picture"}
	}
	raw, ok := decode(text)
	if !ok {
		return nil, "", &Refused{"not_a_picture"}
	}
	if len(raw) > limit {
		return nil, "", &Refused{"too_large"}
	}
	if !bytes.HasPrefix(raw, []byte(magic)) {
		return nil, "", &Refused{"not_a_picture"}
	}
	return raw, kind, nil
}

func inText(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '/' || r == '=' ||
		pytext.IsSpace(r)
}

// sextet is the value of a base64 letter, -1 for anything else.
func sextet(c byte) int {
	switch {
	case c >= 'A' && c <= 'Z':
		return int(c - 'A')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 26
	case c >= '0' && c <= '9':
		return int(c-'0') + 52
	case c == '+':
		return 62
	case c == '/':
		return 63
	}
	return -1
}

// decode is Python's base64.b64decode(text, validate=False), which is binascii.a2b_base64 in its lenient mode: what is no
// letter of the alphabet is skipped (white space among it), "=" is skipped too, and counts only at the end: the group of
// letters at the end is complete if it has two or three letters and the "=" signs after its last letter make it four. False
// where Python raises binascii.Error.
func decode(text string) ([]byte, bool) {
	out := make([]byte, 0, len(text)/4*3+3)
	position, pads := 0, 0
	var left int
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '=' {
			if position >= 2 {
				pads++
			}
			continue
		}
		v := sextet(c)
		if v < 0 {
			continue
		}
		pads = 0
		switch position {
		case 0:
			position, left = 1, v
		case 1:
			out = append(out, byte(left<<2|v>>4))
			position, left = 2, v&0xf
		case 2:
			out = append(out, byte(left<<4|v>>2))
			position, left = 3, v&3
		case 3:
			out = append(out, byte(left<<6|v))
			position, left = 0, 0
		}
	}
	// A group that isn't complete must be made so by the padding that came after its last letter
	if position != 0 && position+pads < 4 {
		return nil, false
	}
	return out, true
}

// Listing is a child's paintings, the newest first.
func (g *Gallery) Listing(ctx context.Context, personID int64) ([]stickers.Painting, error) {
	rows, err := q.New(g.DB).PaintingList(ctx, personID)
	if err != nil {
		return nil, err
	}
	list := make([]stickers.Painting, 0, len(rows))
	for _, r := range rows {
		list = append(list, stickers.Painting{ID: r.ID, Updated: r.Updated})
	}
	return list, nil
}

// Keep stores a painting (a new one, or the same one painted further), and drops the oldest beyond MaxPaintings. Both
// pictures are decoded and checked first; the transaction holds only the writing.
func (g *Gallery) Keep(ctx context.Context, personID int64, id, image, thumb string) (stickers.Painting, error) {
	imageBytes, imageType, err := Picture(image, MaxImageBytes)
	if err != nil {
		return stickers.Painting{}, err
	}
	thumbBytes, thumbType, err := Picture(thumb, MaxThumbBytes)
	if err != nil {
		return stickers.Painting{}, err
	}
	var updated int64
	err = db.InTx(ctx, g.DB, func(tx *q.Queries) error {
		newest, err := tx.NewestPainting(ctx, personID)
		if err != nil {
			return err
		}
		// Strictly newer than every other painting of this child, even within one millisecond
		updated = max(clock.Now().UnixMilli(), newest+1)
		if err := tx.UpsertPainting(ctx, q.UpsertPaintingParams{
			PersonID: personID, ID: id, Image: imageBytes, ImageType: imageType, Thumb: thumbBytes, ThumbType: thumbType,
			Updated: updated,
		}); err != nil {
			return err
		}
		return tx.TrimPaintings(ctx, q.TrimPaintingsParams{PersonID: personID, PersonID_2: personID, Limit: MaxPaintings})
	})
	return stickers.Painting{ID: id, Updated: updated}, err
}

// Part is a painting's image or thumbnail (which is "image" or "thumb") with its type; found is false when there is none.
func (g *Gallery) Part(ctx context.Context, personID int64, id, which string) (data []byte, kind string, found bool, err error) {
	qs := q.New(g.DB)
	switch which {
	case "image":
		row, err := qs.PaintingImage(ctx, q.PaintingImageParams{PersonID: personID, ID: id})
		data, kind = row.Image, row.ImageType
		return data, kind, err == nil, notFound(err)
	case "thumb":
		row, err := qs.PaintingThumb(ctx, q.PaintingThumbParams{PersonID: personID, ID: id})
		data, kind = row.Thumb, row.ThumbType
		return data, kind, err == nil, notFound(err)
	}
	return nil, "", false, nil
}

// notFound is nil for "no such row" (not a fault).
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

// Remove deletes a painting; false when the child has none of that id.
func (g *Gallery) Remove(ctx context.Context, personID int64, id string) (bool, error) {
	var removed int64
	err := db.InTx(ctx, g.DB, func(tx *q.Queries) error {
		var err error
		removed, err = tx.DeletePainting(ctx, q.DeletePaintingParams{PersonID: personID, ID: id})
		return err
	})
	return removed > 0, err
}
