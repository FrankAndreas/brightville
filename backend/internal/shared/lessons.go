package shared

// Ladder is one of the School's Lehrplan 21 ladders: its window (two visits' worth of answers) and the misses allowed in
// it. The page reads the same file, so the device and the server never move a child differently.
type Ladder struct {
	ID     string
	Window int
	Misses int
}

// Boxes is the table of the vocabulary trainer: the days until a word is due again, by the box it moves into, and the last
// box.
type Boxes struct {
	Days   []int
	MaxBox int
}

func loadLadders(file string) ([]Ladder, error) {
	var list []struct {
		ID     *string  `json:"id"`
		Window *float64 `json:"window"`
		Misses *float64 `json:"misses"`
	}
	if err := read(file, &list); err != nil {
		return nil, err
	}
	found := make([]Ladder, 0, len(list))
	for i, l := range list {
		switch {
		case l.ID == nil:
			return nil, broken(file, i, "id")
		case l.Window == nil:
			return nil, broken(file, i, "window")
		case l.Misses == nil:
			return nil, broken(file, i, "misses")
		}
		found = append(found, Ladder{ID: *l.ID, Window: int(*l.Window), Misses: int(*l.Misses)})
	}
	return found, nil
}

func loadBoxes(file string) (Boxes, error) {
	var boxes struct {
		Days   []float64 `json:"days"`
		MaxBox *float64  `json:"maxBox"`
	}
	if err := read(file, &boxes); err != nil {
		return Boxes{}, err
	}
	if boxes.MaxBox == nil {
		return Boxes{}, broken(file, 0, "maxBox")
	}
	// next_box reads the days up to the last box's
	if len(boxes.Days) <= int(*boxes.MaxBox) {
		return Boxes{}, broken(file, 0, "days for every box")
	}
	out := Boxes{MaxBox: int(*boxes.MaxBox)}
	for _, d := range boxes.Days {
		out.Days = append(out.Days, int(d))
	}
	return out, nil
}
