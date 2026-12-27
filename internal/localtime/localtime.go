// Package localtime defines the date and time formats stored in the database and
// shown in the interface: the server's local wall time, to the minute, such as
// "2026-01-02 15:04", and to the second for scans.timestamp, such as
// "2026-01-02 15:04:05". No zone is stored, so a wall time that falls in a
// daylight-saving overlap is ambiguous.
package localtime

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// Layout is the storage and display format to the minute: yyyy-mm-dd hh:mm.
const Layout = "2006-01-02 15:04"

// LayoutSeconds is the storage and display format to the second:
// yyyy-mm-dd hh:mm:ss.
const LayoutSeconds = "2006-01-02 15:04:05"

// ErrInvalid reports a typed value that is not an accepted date and time.
var ErrInvalid = errors.New("not a date and time")

// Location returns the zone for stored timestamps: the server's local zone when
// name is empty, otherwise the named IANA zone. "Local" is rejected because it
// is not a fixed zone.
func Location(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return time.Local, nil
	}
	if name == "Local" {
		return nil, ErrInvalid
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, ErrInvalid
	}
	return loc, nil
}

// Format renders t as the server's local wall time, to the minute.
func Format(t time.Time) string {
	return FormatIn(t, time.Local)
}

// FormatIn renders t as a wall time in loc, to the minute.
func FormatIn(t time.Time, loc *time.Location) string {
	return t.In(loc).Format(Layout)
}

// FormatSeconds renders t as a wall time, to the second.
func FormatSeconds(t time.Time) string {
	return FormatSecondsIn(t, time.Local)
}

// FormatSecondsIn renders t as a wall time in loc, to the second.
func FormatSecondsIn(t time.Time, loc *time.Location) string {
	return t.In(loc).Format(LayoutSeconds)
}

// Parse reads a stored value as the server's local wall time. Use ParseInput
// for values typed into a form.
func Parse(s string) (time.Time, error) {
	return ParseIn(s, time.Local)
}

// ParseIn reads a stored value as a wall time in loc.
func ParseIn(s string, loc *time.Location) (time.Time, error) {
	return time.ParseInLocation(Layout, s, loc)
}

// ParseSeconds reads a stored value with seconds as a wall time.
func ParseSeconds(s string) (time.Time, error) {
	return ParseSecondsIn(s, time.Local)
}

// ParseSecondsIn reads a stored value with seconds as a wall time in loc.
func ParseSecondsIn(s string, loc *time.Location) (time.Time, error) {
	return time.ParseInLocation(LayoutSeconds, s, loc)
}

// ParseInput parses a date and time typed into a form, using the current time
// for the defaults in the server's local zone. See ParseInputAt for the
// accepted forms.
func ParseInput(s string) (time.Time, error) {
	return ParseInputIn(s, time.Now(), time.Local)
}

// ParseInputAt parses a typed value using now for the defaults in the server's
// local zone.
func ParseInputAt(s string, now time.Time) (time.Time, error) {
	return ParseInputIn(s, now, time.Local)
}

// ParseInputIn parses a date and time typed into a form. The accepted forms are
//
//	[<year>-]<month>-<day>[ <hour>:<minutes>]
//	<day>/<month>[/<year>][ <hour>:<minutes>]
//	<hour>:<minutes>
//	now
//
// The year is four digits, or two digits in now's century. The month, day, hour
// and minute may be one or two digits; a missing year is now's year, a missing
// time is 00:00, and a time without a date is now's date. "now" is now, to the
// minute. now supplies those defaults and the value of "now", which are in loc.
func ParseInputIn(s string, now time.Time, loc *time.Location) (time.Time, error) {
	return parseInput(s, now, loc, false)
}

// ParseInputSecondsIn is like ParseInputIn, but accepts an optional seconds part
// after the minutes, as in "2026-12-09 01:05:30". A missing seconds part is 0,
// and "now" is now to the second.
func ParseInputSecondsIn(s string, now time.Time, loc *time.Location) (time.Time, error) {
	return parseInput(s, now, loc, true)
}

func parseInput(s string, now time.Time, loc *time.Location, withSeconds bool) (time.Time, error) {
	s = strings.TrimSpace(s)
	localNow := now.In(loc)
	if strings.EqualFold(s, "now") {
		if withSeconds {
			return localNow.Truncate(time.Second), nil
		}
		return localNow.Truncate(time.Minute), nil
	}

	datePart, timePart := splitInput(s)
	if datePart == "" && timePart == "" {
		return time.Time{}, ErrInvalid
	}
	hour, minute, second, err := parseClock(timePart, withSeconds)
	if err != nil {
		return time.Time{}, err
	}
	year, month, day := localNow.Date()
	if datePart != "" {
		year, month, day, err = parseDate(datePart, localNow.Year())
		if err != nil {
			return time.Time{}, err
		}
	}

	t := time.Date(year, month, day, hour, minute, second, 0, loc)
	if t.Year() != year || t.Month() != month || t.Day() != day {
		return time.Time{}, ErrInvalid // the components did not name a real date
	}
	return t, nil
}

// splitInput splits a typed value into its date and time parts. An absent time
// is 00:00; a value with neither a date nor a time gives two empty parts.
func splitInput(s string) (datePart, timePart string) {
	fields := strings.Fields(s)
	switch len(fields) {
	case 1:
		if strings.Contains(fields[0], ":") {
			return "", fields[0]
		}
		return fields[0], "00:00"
	case 2:
		return fields[0], fields[1]
	}
	return "", ""
}

// parseClock parses an hour and minute, such as "1:5" or "01:05", and
// optionally seconds, such as "1:5:30".
func parseClock(s string, withSeconds bool) (hour, minute, second int, err error) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 && !(withSeconds && len(parts) == 3) {
		return 0, 0, 0, ErrInvalid
	}
	hour, ok := smallNumber(parts[0], 0, 23)
	if !ok {
		return 0, 0, 0, ErrInvalid
	}
	minute, ok = smallNumber(parts[1], 0, 59)
	if !ok {
		return 0, 0, 0, ErrInvalid
	}
	if len(parts) == 3 {
		second, ok = smallNumber(parts[2], 0, 59)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
	}
	return hour, minute, second, nil
}

// parseDate parses the date part in either of the accepted orders.
func parseDate(s string, thisYear int) (year int, month time.Month, day int, err error) {
	if strings.Contains(s, "/") {
		return parseSlashDate(s, thisYear)
	}
	return parseDashDate(s, thisYear)
}

// parseDashDate parses [<year>-]<month>-<day>.
func parseDashDate(s string, thisYear int) (int, time.Month, int, error) {
	parts := strings.Split(s, "-")
	var year, month, day int
	var ok bool
	switch len(parts) {
	case 2:
		year = thisYear
		month, ok = smallNumber(parts[0], 1, 12)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
		day, ok = smallNumber(parts[1], 1, 31)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
	case 3:
		year, ok = yearNumber(parts[0], thisYear)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
		month, ok = smallNumber(parts[1], 1, 12)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
		day, ok = smallNumber(parts[2], 1, 31)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
	default:
		return 0, 0, 0, ErrInvalid
	}
	return year, time.Month(month), day, nil
}

// parseSlashDate parses <day>/<month>[/<year>].
func parseSlashDate(s string, thisYear int) (int, time.Month, int, error) {
	parts := strings.Split(s, "/")
	var year, month, day int
	var ok bool
	switch len(parts) {
	case 2:
		year = thisYear
		day, ok = smallNumber(parts[0], 1, 31)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
		month, ok = smallNumber(parts[1], 1, 12)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
	case 3:
		day, ok = smallNumber(parts[0], 1, 31)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
		month, ok = smallNumber(parts[1], 1, 12)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
		year, ok = yearNumber(parts[2], thisYear)
		if !ok {
			return 0, 0, 0, ErrInvalid
		}
	default:
		return 0, 0, 0, ErrInvalid
	}
	return year, time.Month(month), day, nil
}

// smallNumber parses a one- or two-digit number within the range.
func smallNumber(field string, min, max int) (int, bool) {
	if len(field) < 1 || len(field) > 2 || !digits(field) {
		return 0, false
	}
	n, err := strconv.Atoi(field)
	if err != nil || n < min || n > max {
		return 0, false
	}
	return n, true
}

// yearNumber parses a four-digit year, or a two-digit year in this year's
// century.
func yearNumber(field string, thisYear int) (int, bool) {
	if (len(field) != 2 && len(field) != 4) || !digits(field) {
		return 0, false
	}
	n, err := strconv.Atoi(field)
	if err != nil {
		return 0, false
	}
	if len(field) == 2 {
		return thisYear/100*100 + n, true
	}
	return n, true
}

// digits reports whether s is one or more ASCII digits.
func digits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
