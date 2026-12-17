// Package clock is the time at home (clock.py). Tests put a fixed moment in Now's place with Set.
package clock

import (
	"fmt"
	"sync"
	"time"
	_ "time/tzdata" // the family's time zone, also where the system has none (the image has no zoneinfo)

	"github.com/frankandreas/brightville/backend-go/internal/config"
)

var (
	mu     sync.Mutex
	nowFn  = time.Now
	loaded = map[string]*time.Location{}
)

// Zone is the time zone of TZ (Europe/Zurich by default). An unknown name is an error: Check says so at the start.
func Zone() (*time.Location, error) {
	name := config.TZ()
	mu.Lock()
	defer mu.Unlock()
	if zone, ok := loaded[name]; ok {
		return zone, nil
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("TZ %q is no time zone: %w", name, err)
	}
	loaded[name] = zone
	return zone, nil
}

// Check says whether TZ names a time zone, for the start.
func Check() error {
	_, err := Zone()
	return err
}

// Now is the moment at home.
func Now() time.Time {
	mu.Lock()
	fn := nowFn
	mu.Unlock()
	at := fn()
	if zone, err := Zone(); err == nil {
		return at.In(zone)
	}
	return at
}

// Today is the calendar day at home, "YYYY-MM-DD": the daily goal and the play time start over when it changes.
func Today() string { return Now().Format("2006-01-02") }

// Stamp is Now as Python's isoformat(timespec="seconds") writes it, "2026-11-12T10:00:00+01:00": what the tables keep
// as the time of an event, a sticker, a purchase.
func Stamp() string { return Now().Format("2006-01-02T15:04:05-07:00") }

// Set puts a fixed clock in Now's place (tests); the returned function puts the real one back.
func Set(fn func() time.Time) (restore func()) {
	mu.Lock()
	old := nowFn
	nowFn = fn
	mu.Unlock()
	return func() {
		mu.Lock()
		nowFn = old
		mu.Unlock()
	}
}
