// Package settings reads, validates and updates the settings singleton, which
// holds the clock display, exchange rate and administration configuration
// (DESIGN.md section 3.2).
package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"noticeboard/internal/localtime"
)

// Limits for the title, refresh interval, table page size, table poll interval
// and login timeout.
const (
	MaxTitleLength   = 80
	MinRefresh       = 1
	MaxRefresh       = 60
	MinTablePageSize = 5
	MaxTablePageSize = 100
	MinTablePoll     = 1 // seconds
	MaxTablePoll     = 59
	MinLoginTimeout  = 0.1  // minutes
	MaxLoginTimeout  = 1440 // minutes, one day
)

// Settings is the clock display and administration configuration. Colours are "#rrggbb".
type Settings struct {
	Title            string
	RefreshSeconds   int
	ColourBackground string
	ColourLabel      string
	ColourClock      string
	ColourUTC        string
	TablePageSize    int     // rows per page in the administration table pages
	TablePollSeconds int     // how often the table pages poll for changes, in seconds
	LoginTimeout     float64 // minutes without user activity before the admin pages sign out
	BaseCurrency     string  // ISO 4217 code the exchange rates are calculated against
	CurrencyCodes    string  // comma-separated codes, in display order
	XratesSchedule   string  // comma-separated HH:MM times; empty disables automatic updates
	ShipsSchedule    string  // comma-separated HH:MM times; empty disables automatic updates
	LocalTimeZone    string  // IANA zone of stored timestamps; empty means the server's zone
	RatesKey         string  // Open Exchange Rates app ID; set from the CLI only
}

// LoginTimeoutSeconds returns the login timeout in whole seconds, as the admin
// pages need it for their data-idle-timeout attribute.
func (s Settings) LoginTimeoutSeconds() int {
	return int(math.Round(s.LoginTimeout * 60))
}

// Location returns the zone of stored timestamps: the server's local zone when
// LocalTimeZone is empty, otherwise the configured IANA zone.
func (s Settings) Location() (*time.Location, error) {
	return localtime.Location(s.LocalTimeZone)
}

// Field names used as keys in Errors. They match the form field names.
const (
	FieldTitle            = "title"
	FieldRefreshSeconds   = "refresh_seconds"
	FieldColourBackground = "colour_background"
	FieldColourLabel      = "colour_label"
	FieldColourClock      = "colour_clock"
	FieldColourUTC        = "colour_utc"
	FieldTablePageSize    = "table_page_size"
	FieldTablePollSeconds = "table_poll_seconds"
	FieldLoginTimeout     = "login_timeout"
	FieldBaseCurrency     = "base_currency"
	FieldCurrencyCodes    = "currency_codes"
	FieldXratesSchedule   = "xrates_schedule"
	FieldShipsSchedule    = "ships_schedule"
	FieldLocalTimeZone    = "local_timezone"
)

// Errors maps a field name to a message for the user. It is returned as an
// error when input is invalid.
type Errors map[string]string

// Error joins the messages in field-name order.
func (e Errors) Error() string {
	fields := make([]string, 0, len(e))
	for field := range e {
		fields = append(fields, field)
	}
	sort.Strings(fields)

	msgs := make([]string, 0, len(e))
	for _, field := range fields {
		msgs = append(msgs, e[field])
	}
	return strings.Join(msgs, " ")
}

var colourPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Validate trims and normalises s and checks each field. The returned
// Settings holds the normalised values even when errors are reported. The
// Errors value is nil when s is valid.
func Validate(s Settings) (Settings, Errors) {
	var errs Errors
	fail := func(field, msg string) {
		if errs == nil {
			errs = Errors{}
		}
		errs[field] = msg
	}

	s.Title = strings.TrimSpace(s.Title)
	if utf8.RuneCountInString(s.Title) > MaxTitleLength {
		fail(FieldTitle, fmt.Sprintf("Title must be %d characters or fewer.", MaxTitleLength))
	}

	if s.RefreshSeconds < MinRefresh || s.RefreshSeconds > MaxRefresh {
		fail(FieldRefreshSeconds, refreshMessage())
	}

	if s.TablePageSize < MinTablePageSize || s.TablePageSize > MaxTablePageSize {
		fail(FieldTablePageSize, tablePageSizeMessage())
	}

	if s.TablePollSeconds < MinTablePoll || s.TablePollSeconds > MaxTablePoll {
		fail(FieldTablePollSeconds, tablePollMessage())
	}

	if math.IsNaN(s.LoginTimeout) || math.IsInf(s.LoginTimeout, 0) ||
		s.LoginTimeout < MinLoginTimeout || s.LoginTimeout > MaxLoginTimeout {
		fail(FieldLoginTimeout, loginTimeoutMessage())
	}

	s.BaseCurrency = strings.ToUpper(strings.TrimSpace(s.BaseCurrency))
	if s.BaseCurrency == "" {
		fail(FieldBaseCurrency, "Base currency is required.")
	}

	if codes, err := ParseCurrencyCodes(s.CurrencyCodes); err != nil {
		fail(FieldCurrencyCodes, err.Error())
	} else {
		s.CurrencyCodes = strings.Join(codes, ",")
	}

	if times, err := ParseSchedule(s.XratesSchedule); err != nil {
		fail(FieldXratesSchedule, err.Error())
	} else {
		s.XratesSchedule = strings.Join(times, ",")
	}

	if times, err := ParseSchedule(s.ShipsSchedule); err != nil {
		fail(FieldShipsSchedule, err.Error())
	} else {
		s.ShipsSchedule = strings.Join(times, ",")
	}

	s.LocalTimeZone = strings.TrimSpace(s.LocalTimeZone)
	if _, err := localtime.Location(s.LocalTimeZone); err != nil {
		fail(FieldLocalTimeZone, "Local time zone must be an IANA zone name, such as Australia/Sydney, or blank for the server's zone.")
	}

	colours := []struct {
		field string
		label string
		value *string
	}{
		{FieldColourBackground, "Background colour", &s.ColourBackground},
		{FieldColourLabel, "Label colour", &s.ColourLabel},
		{FieldColourClock, "Clock colour", &s.ColourClock},
		{FieldColourUTC, "UTC colour", &s.ColourUTC},
	}
	for _, c := range colours {
		v := strings.TrimSpace(*c.value)
		if !colourPattern.MatchString(v) {
			fail(c.field, c.label+" must be # followed by six hex digits, such as #1a2b3c.")
			continue
		}
		*c.value = strings.ToLower(v)
	}

	return s, errs
}

// Get returns the settings row.
func Get(ctx context.Context, db *sql.DB) (Settings, error) {
	var s Settings
	err := db.QueryRowContext(ctx, `
		SELECT title, refresh_seconds, colour_background, colour_label, colour_clock, colour_utc,
		       table_page_size, login_timeout, base_currency, currency_codes, xrates_schedule, rates_key,
		       ships_schedule, local_timezone, table_poll_seconds
		FROM settings WHERE id = 1`).Scan(
		&s.Title, &s.RefreshSeconds, &s.ColourBackground, &s.ColourLabel, &s.ColourClock, &s.ColourUTC,
		&s.TablePageSize, &s.LoginTimeout, &s.BaseCurrency, &s.CurrencyCodes, &s.XratesSchedule, &s.RatesKey,
		&s.ShipsSchedule, &s.LocalTimeZone, &s.TablePollSeconds,
	)
	if err != nil {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}
	return s, nil
}

// Update validates s and, if it is valid, stores it. On invalid input it
// returns Errors and leaves the stored row unchanged. On success it returns the
// stored, normalised settings.
func Update(ctx context.Context, db *sql.DB, s Settings) (Settings, error) {
	clean, errs := Validate(s)
	if len(errs) > 0 {
		return s, errs
	}
	_, err := db.ExecContext(ctx, `
		UPDATE settings SET
			title = ?, refresh_seconds = ?, colour_background = ?,
			colour_label = ?, colour_clock = ?, colour_utc = ?, table_page_size = ?,
			login_timeout = ?, base_currency = ?, currency_codes = ?, xrates_schedule = ?,
			ships_schedule = ?, local_timezone = ?, table_poll_seconds = ?
		WHERE id = 1`,
		clean.Title, clean.RefreshSeconds, clean.ColourBackground,
		clean.ColourLabel, clean.ColourClock, clean.ColourUTC, clean.TablePageSize,
		clean.LoginTimeout, clean.BaseCurrency, clean.CurrencyCodes, clean.XratesSchedule,
		clean.ShipsSchedule, clean.LocalTimeZone, clean.TablePollSeconds,
	)
	if err != nil {
		return s, fmt.Errorf("update settings: %w", err)
	}
	return clean, nil
}

// SetRatesKey stores the Open Exchange Rates app ID. An empty key clears it.
func SetRatesKey(ctx context.Context, db *sql.DB, key string) error {
	_, err := db.ExecContext(ctx, `UPDATE settings SET rates_key = ? WHERE id = 1`, key)
	if err != nil {
		return fmt.Errorf("set rates key: %w", err)
	}
	return nil
}

// Input holds the settings as typed in the form. Every value is a string, so
// that a rejected submission can be shown again exactly as it was typed.
type Input struct {
	Title            string
	RefreshSeconds   string
	ColourBackground string
	ColourLabel      string
	ColourClock      string
	ColourUTC        string
	TablePageSize    string
	TablePollSeconds string
	LoginTimeout     string
	BaseCurrency     string
	CurrencyCodes    string
	XratesSchedule   string
	ShipsSchedule    string
	LocalTimeZone    string
}

// ParseInput parses and validates a form submission. It returns the normalised
// Settings and, when any field is wrong, Errors. A refresh value or page size
// that is not a whole number, or a login timeout that is not a number, is
// reported as an error for that field.
func ParseInput(in Input) (Settings, Errors) {
	s := Settings{
		Title:            in.Title,
		ColourBackground: in.ColourBackground,
		ColourLabel:      in.ColourLabel,
		ColourClock:      in.ColourClock,
		ColourUTC:        in.ColourUTC,
		BaseCurrency:     in.BaseCurrency,
		CurrencyCodes:    in.CurrencyCodes,
		XratesSchedule:   in.XratesSchedule,
		ShipsSchedule:    in.ShipsSchedule,
		LocalTimeZone:    in.LocalTimeZone,
	}
	var errs Errors
	fail := func(field, msg string) {
		if errs == nil {
			errs = Errors{}
		}
		errs[field] = msg
	}

	if n, err := strconv.Atoi(strings.TrimSpace(in.RefreshSeconds)); err == nil {
		s.RefreshSeconds = n
	} else {
		fail(FieldRefreshSeconds, refreshMessage())
	}
	if n, err := strconv.Atoi(strings.TrimSpace(in.TablePageSize)); err == nil {
		s.TablePageSize = n
	} else {
		fail(FieldTablePageSize, tablePageSizeMessage())
	}
	if n, err := strconv.Atoi(strings.TrimSpace(in.TablePollSeconds)); err == nil {
		s.TablePollSeconds = n
	} else {
		fail(FieldTablePollSeconds, tablePollMessage())
	}
	if n, err := strconv.ParseFloat(strings.TrimSpace(in.LoginTimeout), 64); err == nil {
		s.LoginTimeout = n
	} else {
		fail(FieldLoginTimeout, loginTimeoutMessage())
	}

	clean, verrs := Validate(s)
	for field, msg := range verrs {
		if errs == nil {
			errs = Errors{}
		}
		if _, dup := errs[field]; !dup {
			errs[field] = msg
		}
	}
	return clean, errs
}

// ParseCurrencyCodes splits a comma-separated list, trims and uppercases each
// code, drops empty entries and duplicates, and keeps the entered order. The
// Open Exchange Rates response is the authority on whether a code exists.
func ParseCurrencyCodes(s string) ([]string, error) {
	var codes []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(s, ",") {
		code := strings.ToUpper(strings.TrimSpace(part))
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		return nil, errors.New("Currencies must list at least one currency code.")
	}
	return codes, nil
}

// ParseSchedule splits a comma-separated list of HH:MM times, normalises them,
// drops duplicates and sorts them. An empty list is allowed and disables
// automatic updates.
func ParseSchedule(s string) ([]string, error) {
	var times []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		t, err := time.Parse("15:04", part)
		if err != nil {
			return nil, errors.New("Schedule must be a comma-separated list of times in HH:MM format.")
		}
		hhmm := t.Format("15:04")
		if seen[hhmm] {
			continue
		}
		seen[hhmm] = true
		times = append(times, hhmm)
	}
	sort.Strings(times)
	return times, nil
}

// CurrencyCodeList returns the stored currency codes in display order.
func (s Settings) CurrencyCodeList() ([]string, error) {
	return ParseCurrencyCodes(s.CurrencyCodes)
}

// ScheduleList returns the stored automatic exchange rate update times.
func (s Settings) ScheduleList() ([]string, error) {
	return ParseSchedule(s.XratesSchedule)
}

// ShipsScheduleList returns the stored automatic ship schedule update times.
func (s Settings) ShipsScheduleList() ([]string, error) {
	return ParseSchedule(s.ShipsSchedule)
}

// refreshMessage is the message for an invalid refresh interval.
func refreshMessage() string {
	return fmt.Sprintf("Refresh must be a whole number of seconds from %d to %d.", MinRefresh, MaxRefresh)
}

// tablePageSizeMessage is the message for an invalid table page size.
func tablePageSizeMessage() string {
	return fmt.Sprintf("Rows per page must be a whole number from %d to %d.", MinTablePageSize, MaxTablePageSize)
}

// tablePollMessage is the message for an invalid table poll interval.
func tablePollMessage() string {
	return fmt.Sprintf("Polling interval must be a whole number of seconds from %d to %d.", MinTablePoll, MaxTablePoll)
}

// loginTimeoutMessage is the message for an invalid login timeout.
func loginTimeoutMessage() string {
	return fmt.Sprintf("Login timeout must be a number of minutes from %v to %v.", MinLoginTimeout, MaxLoginTimeout)
}
