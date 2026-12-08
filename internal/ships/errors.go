package ships

import (
	"errors"
	"sort"
	"strings"
)

// Errors that callers test with errors.Is.
var (
	// ErrNotFound means no ship has the given ID.
	ErrNotFound = errors.New("ship not found")
	// ErrBusy means an update is already in progress.
	ErrBusy = errors.New("a ship schedule update is already in progress")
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
