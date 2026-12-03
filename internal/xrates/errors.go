package xrates

import (
	"errors"
	"sort"
	"strings"
)

// Errors that callers test with errors.Is.
var (
	// ErrNotFound means no rate has the given ID.
	ErrNotFound = errors.New("exchange rate not found")
	// ErrNoAppID means no Open Exchange Rates app ID is configured.
	ErrNoAppID = errors.New("no Open Exchange Rates app ID is set; run: noticeboard set rates-key RATES_KEY")
	// ErrBusy means an update is already in progress.
	ErrBusy = errors.New("an exchange rate update is already in progress")
)

// FieldErrors maps a form field name to a message for the user.
type FieldErrors map[string]string

// Error joins the messages in field-name order.
func (e FieldErrors) Error() string {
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
