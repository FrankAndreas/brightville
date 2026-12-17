// Package shared is the data the game's page and the backend both read, the files of the repository's shared/ folder
// (buildings.json, stickers.json, outfits.json, furniture.json). The image has the folder at /srv/shared, next to the
// working directory /srv/backend, as the Python image does. It is read once at the start; a file that is missing or
// broken refuses the start.
package shared

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Dir is where the files are, seen from the working directory.
const Dir = "../shared"

// Building is what a building is (buildings.py).
type Building struct {
	ID string
	// Kind is "earn", "play" or "free" (neither earns nor sells)
	Kind string
	// MaxStars is the most one earning visit gives
	MaxStars int
	// Cost is the Stars for one round of play
	Cost int
	// MinSecondsPerStar: an earning visit takes at least this long per Star it brings (the cool-down)
	MinSecondsPerStar float64
	// Oberstufe: open at Oberstufe (it has an "oberstufe" entry); without one its door says "Bald" there
	Oberstufe bool
	// OberstufeMaxStars is the most one earning visit gives at Oberstufe, when it differs
	OberstufeMaxStars *int
	// OberstufeMinSecondsPerStar is the pace at Oberstufe, when it differs
	OberstufeMinSecondsPerStar *float64
}

// Rule is what earns a sticker: exactly one of its fields counts (stickers.earned looks for them in this order).
type Rule struct {
	Visits    *int     `json:"visits"`
	Buildings []string `json:"buildings"`
	Different *int     `json:"different"`
	Streak    *int     `json:"streak"`
	GoalDays  *int     `json:"goalDays"`
	Stars     *int     `json:"stars"`
}

// Sticker is a rare milestone a child works toward.
type Sticker struct {
	ID    string `json:"id"`
	Emoji string `json:"emoji"`
	Name  string `json:"name"`
	// Says is what it is for, said when tapped
	Says string `json:"for"`
	Rule Rule   `json:"rule"`
}

// Outfit is an add-on for a child's character: sold on a shelf, or given with a sticker.
type Outfit struct {
	ID    string
	Name  string
	Emoji string
	Place string
	// Shelf is 1, 2 or 3 for the sold ones
	Shelf *int
	Price *int
	// Sticker is the sticker that brings a gift; a gift is never sold
	Sticker *string
	// Level is whose range it is: hers, or his ("oberstufe")
	Level string
}

// Piece is a piece of furniture, sold on a shelf and standing on its own spot.
type Piece struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
	Spot  string `json:"spot"`
	Shelf int    `json:"shelf"`
	Price int    `json:"price"`
}

// Data is all of it.
type Data struct {
	// Buildings by id
	Buildings map[string]Building
	// Stickers in the catalogue's order
	Stickers  []Sticker
	Outfits   []Outfit
	Furniture []Piece
	// Ladders are the School's, in the file's order (ladders.json)
	Ladders []Ladder
	// Boxes is the vocabulary trainer's table (vocab/boxes.json)
	Boxes Boxes
}

// Load reads the files of dir.
func Load(dir string) (*Data, error) {
	data := &Data{}
	var err error
	if data.Buildings, err = loadBuildings(filepath.Join(dir, "buildings.json")); err != nil {
		return nil, err
	}
	if data.Stickers, err = loadStickers(filepath.Join(dir, "stickers.json")); err != nil {
		return nil, err
	}
	if data.Outfits, err = loadOutfits(filepath.Join(dir, "outfits.json")); err != nil {
		return nil, err
	}
	if data.Furniture, err = loadFurniture(filepath.Join(dir, "furniture.json")); err != nil {
		return nil, err
	}
	if data.Ladders, err = loadLadders(filepath.Join(dir, "ladders.json")); err != nil {
		return nil, err
	}
	if data.Boxes, err = loadBoxes(filepath.Join(dir, "vocab", "boxes.json")); err != nil {
		return nil, err
	}
	return data, nil
}

// Find is the shared folder in dir or the nearest folder above it: for tests, which run in their package's folder.
func Find(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		found := filepath.Join(dir, "shared")
		if _, err := os.Stat(filepath.Join(found, "buildings.json")); err == nil {
			return found, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("shared: no shared/ folder above the working directory")
		}
		dir = parent
	}
}

// read decodes the file's JSON list into out; a file that is missing or not what it should be is the error.
func read(file string, out any) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("shared: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("shared: %s is broken: %w", filepath.Base(file), err)
	}
	if decoder.More() {
		return fmt.Errorf("shared: %s is broken: more than one value", filepath.Base(file))
	}
	return nil
}

func broken(file string, index int, what string) error {
	return fmt.Errorf("shared: %s is broken: entry %d has no %s", filepath.Base(file), index, what)
}

func loadBuildings(file string) (map[string]Building, error) {
	var list []struct {
		ID                *string `json:"id"`
		Kind              *string `json:"kind"`
		MaxStars          float64 `json:"maxStars"`
		Cost              float64 `json:"cost"`
		MinSecondsPerStar float64 `json:"minSecondsPerStar"`
		Oberstufe         *struct {
			MaxStars          *float64 `json:"maxStars"`
			MinSecondsPerStar *float64 `json:"minSecondsPerStar"`
		} `json:"oberstufe"`
	}
	if err := read(file, &list); err != nil {
		return nil, err
	}
	found := map[string]Building{}
	for i, b := range list {
		if b.ID == nil {
			return nil, broken(file, i, "id")
		}
		if b.Kind == nil {
			return nil, broken(file, i, "kind")
		}
		building := Building{
			ID: *b.ID, Kind: *b.Kind, MaxStars: int(b.MaxStars), Cost: int(b.Cost),
			MinSecondsPerStar: b.MinSecondsPerStar, Oberstufe: b.Oberstufe != nil,
		}
		if b.Oberstufe != nil {
			if m := b.Oberstufe.MaxStars; m != nil {
				stars := int(*m)
				building.OberstufeMaxStars = &stars
			}
			building.OberstufeMinSecondsPerStar = b.Oberstufe.MinSecondsPerStar
		}
		found[building.ID] = building
	}
	return found, nil
}

func loadStickers(file string) ([]Sticker, error) {
	var list []struct {
		ID    *string `json:"id"`
		Emoji *string `json:"emoji"`
		Name  *string `json:"name"`
		For   *string `json:"for"`
		Rule  *Rule   `json:"rule"`
	}
	if err := read(file, &list); err != nil {
		return nil, err
	}
	found := make([]Sticker, 0, len(list))
	for i, s := range list {
		switch {
		case s.ID == nil:
			return nil, broken(file, i, "id")
		case s.Emoji == nil:
			return nil, broken(file, i, "emoji")
		case s.Name == nil:
			return nil, broken(file, i, "name")
		case s.For == nil:
			return nil, broken(file, i, "for")
		case s.Rule == nil:
			return nil, broken(file, i, "rule")
		case s.Rule.Visits != nil && s.Rule.Buildings == nil:
			return nil, broken(file, i, "rule.buildings")
		}
		found = append(found, Sticker{*s.ID, *s.Emoji, *s.Name, *s.For, *s.Rule})
	}
	return found, nil
}

func loadOutfits(file string) ([]Outfit, error) {
	var list []struct {
		ID      *string `json:"id"`
		Name    *string `json:"name"`
		Emoji   *string `json:"emoji"`
		Place   *string `json:"place"`
		Shelf   *int    `json:"shelf"`
		Price   *int    `json:"price"`
		Sticker *string `json:"sticker"`
		Level   *string `json:"level"`
	}
	if err := read(file, &list); err != nil {
		return nil, err
	}
	found := make([]Outfit, 0, len(list))
	for i, o := range list {
		switch {
		case o.ID == nil:
			return nil, broken(file, i, "id")
		case o.Name == nil:
			return nil, broken(file, i, "name")
		case o.Emoji == nil:
			return nil, broken(file, i, "emoji")
		case o.Place == nil:
			return nil, broken(file, i, "place")
		}
		level := "kindergarten"
		if o.Level != nil {
			level = *o.Level
		}
		found = append(found, Outfit{*o.ID, *o.Name, *o.Emoji, *o.Place, o.Shelf, o.Price, o.Sticker, level})
	}
	return found, nil
}

func loadFurniture(file string) ([]Piece, error) {
	var list []struct {
		ID    *string `json:"id"`
		Name  *string `json:"name"`
		Emoji *string `json:"emoji"`
		Spot  *string `json:"spot"`
		Shelf *int    `json:"shelf"`
		Price *int    `json:"price"`
	}
	if err := read(file, &list); err != nil {
		return nil, err
	}
	found := make([]Piece, 0, len(list))
	for i, p := range list {
		switch {
		case p.ID == nil:
			return nil, broken(file, i, "id")
		case p.Name == nil:
			return nil, broken(file, i, "name")
		case p.Emoji == nil:
			return nil, broken(file, i, "emoji")
		case p.Spot == nil:
			return nil, broken(file, i, "spot")
		case p.Shelf == nil:
			return nil, broken(file, i, "shelf")
		case p.Price == nil:
			return nil, broken(file, i, "price")
		}
		found = append(found, Piece{*p.ID, *p.Name, *p.Emoji, *p.Spot, *p.Shelf, *p.Price})
	}
	return found, nil
}

// Outfit is the add-on with this id (nil if the catalogue has none).
func (d *Data) Outfit(id string) *Outfit {
	for i := range d.Outfits {
		if d.Outfits[i].ID == id {
			return &d.Outfits[i]
		}
	}
	return nil
}

// GiftFor is the add-on a sticker brings (nil if none).
func (d *Data) GiftFor(stickerID string) *Outfit {
	for i := range d.Outfits {
		if d.Outfits[i].Sticker != nil && *d.Outfits[i].Sticker == stickerID {
			return &d.Outfits[i]
		}
	}
	return nil
}

// Piece is the furniture with this id (nil if the catalogue has none).
func (d *Data) Piece(id string) *Piece {
	for i := range d.Furniture {
		if d.Furniture[i].ID == id {
			return &d.Furniture[i]
		}
	}
	return nil
}

// The places of the character's add-ons and the spots of her room.
var (
	Places = []string{"head", "neck", "body", "back"}
	Spots  = []string{"bild", "vorhang", "lampe", "bett", "teppich", "pflanze", "spielzeug"}
)

// In tells whether list has item.
func In(list []string, item string) bool {
	for _, x := range list {
		if x == item {
			return true
		}
	}
	return false
}
