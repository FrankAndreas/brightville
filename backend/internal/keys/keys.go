// Package keys is what the lessons keep of the keys of the results a page sends: a result counts once (by its key), the key
// is remembered for 60 days, and the latest ones are named back so a device can let its copies go.
package keys

import (
	"github.com/frankandreas/brightville/backend-go/internal/pydate"
)

const (
	// KeepDays is how long a key is kept: a device away from the server longer sends nothing anyone remembers
	KeepDays = 60
	// Seen is how many of the latest keys are named back: more than a device keeps waiting
	Seen = 50
)

// ForgetBefore is the day before which today's keys are forgotten: the keys of earlier days go.
func ForgetBefore(today string) string {
	now, _ := pydate.FromISO(today)
	return pydate.ISO(now.AddDate(0, 0, -KeepDays))
}
