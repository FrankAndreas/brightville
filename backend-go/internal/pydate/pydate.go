// Package pydate is Python's date.fromisoformat (3.11 and later): it takes more than "2026-11-12".
package pydate

import (
	"fmt"
	"time"
)

// FromISO reads a date as date.fromisoformat does: "2026-11-12", "20261112", and the week dates "2026-W46-4",
// "2026W464", "2026-W46", "2026W46" (the Monday of the week). ok is false where Python raises ValueError.
func FromISO(text string) (date time.Time, ok bool) {
	// Only a text of 7, 8 or 10 bytes is looked at
	if n := len(text); n != 7 && n != 8 && n != 10 {
		return time.Time{}, false
	}
	p := 0
	digits := func(count int) (int, bool) {
		if p+count > len(text) {
			return 0, false
		}
		value := 0
		for _, c := range []byte(text[p : p+count]) {
			if c < '0' || c > '9' {
				return 0, false
			}
			value = value*10 + int(c-'0')
		}
		p += count
		return value, true
	}
	year, good := digits(4)
	if !good {
		return time.Time{}, false
	}
	separator := p < len(text) && text[p] == '-'
	if separator {
		p++
	}
	if p < len(text) && text[p] == 'W' {
		p++
		week, good := digits(2)
		if !good {
			return time.Time{}, false
		}
		day := 1
		if p < len(text) {
			if separator {
				if text[p] != '-' {
					return time.Time{}, false
				}
				p++
			}
			if day, good = digits(1); !good {
				return time.Time{}, false
			}
		}
		return fromWeek(year, week, day)
	}
	month, good := digits(2)
	if !good {
		return time.Time{}, false
	}
	if separator {
		if p >= len(text) || text[p] != '-' {
			return time.Time{}, false
		}
		p++
	}
	day, good := digits(2)
	if !good {
		return time.Time{}, false
	}
	if year < 1 || month < 1 || month > 12 || day < 1 {
		return time.Time{}, false
	}
	date = time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if date.Day() != day {
		return time.Time{}, false
	}
	return date, true
}

func fromWeek(year, week, day int) (time.Time, bool) {
	if year < 1 || year > 9999 || day < 1 || day > 7 {
		return time.Time{}, false
	}
	if week < 1 || week > 53 {
		return time.Time{}, false
	}
	january1 := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	if week == 53 {
		// Only the years that begin on a Thursday, or on a Wednesday in a leap year, have a week 53
		leap := year%4 == 0 && (year%100 != 0 || year%400 == 0)
		if first := january1.Weekday(); first != time.Thursday && !(first == time.Wednesday && leap) {
			return time.Time{}, false
		}
	}
	// Week 1 holds January 4th
	january4 := january1.AddDate(0, 0, 3)
	monday := january4.AddDate(0, 0, -(int(january4.Weekday())+6)%7)
	date := monday.AddDate(0, 0, (week-1)*7+day-1)
	if date.Year() < 1 || date.Year() > 9999 {
		return time.Time{}, false
	}
	return date, true
}

// ISO is the date as isoformat writes it: "2026-11-12".
func ISO(date time.Time) string {
	return fmt.Sprintf("%04d-%02d-%02d", date.Year(), int(date.Month()), date.Day())
}
