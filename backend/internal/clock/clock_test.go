package clock

import (
	"testing"
	"time"
)

func TestTheDayAtHomeFollowsTheTimeZone(t *testing.T) {
	// 23:30 UTC on the 12th is already the 13th in Zurich (winter: +1)
	restore := Set(func() time.Time { return time.Date(2026, 11, 12, 23, 30, 0, 0, time.UTC) })
	defer restore()
	if got := Today(); got != "2026-11-13" {
		t.Errorf("Today() = %s, want 2026-11-13", got)
	}
	t.Setenv("TZ", "UTC")
	if got := Today(); got != "2026-11-12" {
		t.Errorf("Today() with TZ=UTC = %s, want 2026-11-12", got)
	}
}

func TestAnUnknownTimeZoneIsRefusedAtTheStart(t *testing.T) {
	t.Setenv("TZ", "Mars/Olympus")
	if Check() == nil {
		t.Error("Check accepted Mars/Olympus")
	}
	t.Setenv("TZ", "")
	if err := Check(); err != nil {
		t.Errorf("the default zone: %v", err)
	}
}
