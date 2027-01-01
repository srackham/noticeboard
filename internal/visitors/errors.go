package visitors

import (
	"errors"
	"sort"
	"strings"
)

// ErrNotFound means no visitor has the given ID.
var ErrNotFound = errors.New("visitor not found")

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
