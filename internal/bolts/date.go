package bolts

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// A Date is a calendar day with no time and no zone, written YYYY-MM-DD.
//
// The register keeps two different kinds of time apart, and the distinction is
// the point of this type existing:
//
//   - RecordedAt is a time.Time taken from this machine's clock when the entry
//     was appended. Nobody types it and nothing can change it.
//   - EventDate is a Date, and it is what somebody asserts happened — the day
//     the bolt came in, the day the cloth was cut. It is their claim, it is
//     labelled as their claim in the UI and in every export, and it never
//     decides the order anything is replayed in.
//
// Keeping them in two different Go types means the two can never be quietly
// swapped for one another in a struct literal.
type Date struct {
	Year  int
	Month int
	Day   int
}

// Today is the calendar day of the clock passed in.
func Today(now time.Time) Date {
	y, m, d := now.Date()
	return Date{Year: y, Month: int(m), Day: d}
}

// DateOf is the calendar day of an arbitrary instant, in its own location.
func DateOf(t time.Time) Date { return Today(t) }

// ParseDate reads YYYY-MM-DD and refuses anything else, including a day that
// does not exist in that month.
func ParseDate(s string) (Date, error) {
	text := strings.TrimSpace(s)
	if text == "" {
		return Date{}, fmt.Errorf("no date given")
	}
	t, err := time.Parse("2006-01-02", text)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in YYYY-MM-DD form", s)
	}
	return Today(t), nil
}

// IsZero reports whether no date is set at all, which is a different thing
// from any particular date.
func (d Date) IsZero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// String is the YYYY-MM-DD form, or an empty string when no date is set.
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// Time is midnight on this date in UTC, for day arithmetic only.
func (d Date) Time() time.Time {
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
}

// Before reports whether d falls earlier than other.
func (d Date) Before(other Date) bool { return d.Time().Before(other.Time()) }

// After reports whether d falls later than other.
func (d Date) After(other Date) bool { return other.Before(d) }

// DaysUntil is the whole days from d to other, negative if other is earlier.
func (d Date) DaysUntil(other Date) int {
	return int(other.Time().Sub(d.Time()).Hours() / 24)
}

// AddDays moves the date by n days, rolling months and years correctly.
func (d Date) AddDays(n int) Date { return Today(d.Time().AddDate(0, 0, n)) }

// MarshalJSON writes the date as "YYYY-MM-DD", or null when unset.
func (d Date) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(d.String())
}

// UnmarshalJSON reads "YYYY-MM-DD", null or "" back.
func (d *Date) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*d = Date{}
		return nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		*d = Date{}
		return nil
	}
	parsed, err := ParseDate(text)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
