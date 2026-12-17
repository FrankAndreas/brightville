package vocab_test

import (
	"testing"
	"time"

	"github.com/frankandreas/brightville/backend-go/internal/apitest"
	"github.com/frankandreas/brightville/backend-go/internal/vocab"
)

// tests/test_vocab.py: test_next_box_follows_the_table
func TestNextBoxFollowsTheTable(t *testing.T) {
	v := &vocab.Vocab{Boxes: apitest.Shared(t).Boxes}
	today := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		box   int64
		right bool
		want  int64
		due   string
	}{
		{0, true, 1, "2026-11-13"},
		{1, true, 2, "2026-11-14"},
		{2, true, 3, "2026-11-16"},
		{3, true, 4, "2026-11-20"},
		{4, true, 5, "2026-11-28"},
		{5, true, 5, "2026-12-14"},
		{4, false, 1, "2026-11-13"},
		{0, false, 1, "2026-11-13"},
	} {
		if box, due := v.NextBox(c.box, c.right, today); box != c.want || due != c.due {
			t.Errorf("box %d right %v: (%d, %s), want (%d, %s)", c.box, c.right, box, due, c.want, c.due)
		}
	}
}
