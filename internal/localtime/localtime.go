// Package localtime defines the date and time format stored in the database and
// shown in the interface: the server's local wall time, to the minute, such as
// "2026-01-02 15:04". No zone is stored, so a wall time that falls in a
// daylight-saving overlap is ambiguous.
package localtime

import "time"

// Layout is the storage and display format: yyyy-mm-dd hh:mm.
const Layout = "2006-01-02 15:04"

// Format renders t as the server's local wall time, to the minute.
func Format(t time.Time) string {
	return t.In(time.Local).Format(Layout)
}

// Parse reads a stored or typed value as the server's local wall time.
func Parse(s string) (time.Time, error) {
	return time.ParseInLocation(Layout, s, time.Local)
}
