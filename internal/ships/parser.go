package ships

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	_ "time/tzdata" // the feed's times are at the port, so the zone data must always load

	"noticeboard/internal/localtime"
)

// feedLocation is the time zone of the Port of Tauranga feed's date and time
// columns. The feed gives local times without an offset.
const feedLocation = "Pacific/Auckland"

// feedTimeLayout is the feed's date and time format.
const feedTimeLayout = "02/01/2006 15:04"

// Parse reads the Port of Tauranga shipping CSV feed and returns its ships in
// feed order, with its times in loc, the zone configured for stored timestamps.
// The feed has section titles, repeated header rows and blank lines, which are
// ignored. skipped counts data lines that could not be used; the caller decides
// whether to carry on with the rest.
func Parse(r io.Reader, loc *time.Location) (ships []Ship, skipped int, err error) {
	feed, err := time.LoadLocation(feedLocation)
	if err != nil {
		return nil, 0, fmt.Errorf("load ship time zone: %w", err)
	}

	reader := csv.NewReader(r)
	// The feed does not quote fields that contain commas, so records vary in
	// length and quotes are not to be trusted.
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = false

	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, skipped, fmt.Errorf("read shipping CSV: %w", err)
		}

		// A section title or header row: its first field is not a time.
		updatedAt, ok := parseFeedTime(record[0], feed, loc)
		if !ok || updatedAt == "" {
			continue
		}
		// Date, Vessel Name, IMO, Arrives, Departs, Berth, Agent, Cargo.
		if len(record) < 8 {
			skipped++
			continue
		}
		arrivesAt, ok := parseFeedTime(record[3], feed, loc)
		if !ok {
			skipped++
			continue
		}
		departsAt, ok := parseFeedTime(record[4], feed, loc)
		if !ok {
			skipped++
			continue
		}
		lastPort, nextPort := splitPorts(strings.Join(record[8:], ","))

		ships = append(ships, Ship{
			UpdatedAt: updatedAt,
			ShipName:  strings.TrimSpace(record[1]),
			IMO:       strings.TrimSpace(record[2]),
			ArrivesAt: arrivesAt,
			DepartsAt: departsAt,
			Berth:     strings.TrimSpace(record[5]),
			Agent:     strings.TrimSpace(record[6]),
			Cargo:     strings.TrimSpace(record[7]),
			LastPort:  lastPort,
			NextPort:  nextPort,
		})
	}
	return ships, skipped, nil
}

// parseFeedTime parses a feed time as the port's local time and returns it as
// a wall time in loc. A blank value gives "", true, so an absent time is not an
// error. The second result is false when s is not a feed time.
func parseFeedTime(s string, feed, loc *time.Location) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	t, err := time.ParseInLocation(feedTimeLayout, s, feed)
	if err != nil {
		return "", false
	}
	return localtime.FormatIn(t, loc), true
}

// splitPorts splits the feed's raw "Last Port,Next Port" remainder. The feed
// does not quote ports that contain commas, such as "BINTULU, SARAWAK", so the
// split is at the first comma that is followed by a non-space character:
//
//	"BINTULU, SARAWAK,NAPIER,"  -> "BINTULU, SARAWAK", "NAPIER"
//	"WELLINGTON,PANAMA, CIUDAD DE," -> "WELLINGTON", "PANAMA, CIUDAD DE"
//	"TAURANGA,"                 -> "TAURANGA", ""
func splitPorts(tail string) (last, next string) {
	tail = strings.TrimRight(strings.TrimSpace(tail), ",")
	if tail == "" {
		return "", ""
	}
	for i := 0; i < len(tail); i++ {
		if tail[i] != ',' || i+1 >= len(tail) {
			continue
		}
		if tail[i+1] != ' ' && tail[i+1] != '\t' {
			return strings.TrimSpace(tail[:i]), strings.TrimSpace(tail[i+1:])
		}
	}
	return strings.TrimSpace(tail), ""
}
