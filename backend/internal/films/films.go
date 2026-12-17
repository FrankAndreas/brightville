// Package films is the Cinema's films: YouTube films the parents chose, one list per level (Kindergarten, Oberstufe)
// (films.py).
package films

import (
	"context"
	"database/sql"

	"github.com/frankandreas/brightville/backend-go/internal/db"
	"github.com/frankandreas/brightville/backend-go/internal/db/q"
	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

// MaxFilms is how many films a level's list holds.
const MaxFilms = 30

// Refused is a film that can't be added; Code says why: not_youtube, already_there or too_many.
type Refused struct{ Code string }

func (r *Refused) Error() string { return r.Code }

// Film is on a level's list. The JSON is what the page reads.
type Film struct {
	ID        int64  `json:"id"`
	YoutubeID string `json:"youtube_id"`
	Title     string `json:"title"`
	Level     string `json:"level"`
}

// Films is the list of the database.
type Films struct{ DB *sql.DB }

// Listing is every film, in the order they were added.
func (f *Films) Listing(ctx context.Context) ([]Film, error) {
	rows, err := q.New(f.DB).FilmList(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]Film, 0, len(rows))
	for _, r := range rows {
		list = append(list, Film{r.ID, r.YoutubeID, r.Title, r.Level})
	}
	return list, nil
}

// Add puts a film on the list of one level; the same film may be on both lists. The link is read before the transaction.
func (f *Films) Add(ctx context.Context, url, title, level string) (Film, error) {
	id, ok := YoutubeID(url)
	if !ok {
		return Film{}, &Refused{"not_youtube"}
	}
	title = pytext.Strip(title)
	film := Film{YoutubeID: id, Title: title, Level: level}
	err := db.InTx(ctx, f.DB, func(tx *q.Queries) error {
		listed, err := tx.FilmIsListed(ctx, q.FilmIsListedParams{YoutubeID: id, Level: level})
		if err != nil {
			return err
		}
		if listed {
			return &Refused{"already_there"}
		}
		count, err := tx.FilmCount(ctx, level)
		if err != nil {
			return err
		}
		if count >= MaxFilms {
			return &Refused{"too_many"}
		}
		film.ID, err = tx.InsertFilm(ctx, q.InsertFilmParams{YoutubeID: id, Title: title, Level: level})
		return err
	})
	return film, err
}

// Remove takes a film off its list; false when there is none of that id.
func (f *Films) Remove(ctx context.Context, id int64) (bool, error) {
	var removed int64
	err := db.InTx(ctx, f.DB, func(tx *q.Queries) error {
		var err error
		removed, err = tx.DeleteFilm(ctx, id)
		return err
	})
	return removed > 0, err
}
