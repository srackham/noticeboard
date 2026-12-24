package web

import (
	"context"

	"noticeboard/internal/hints"
	"noticeboard/internal/settings"
)

// settingsHintFields are the settings form fields that show a hint.
var settingsHintFields = []string{
	settings.FieldLoginTimeout,
	settings.FieldLocalTimeZone,
	settings.FieldTitle,
	settings.FieldRefreshSeconds,
	settings.FieldBaseCurrency,
	settings.FieldCurrencyCodes,
	settings.FieldXratesSchedule,
	settings.FieldShipsSchedule,
	settings.FieldTablePageSize,
	settings.FieldTablePollSeconds,
}

// hintsFor returns the stored hints for form keyed by field.
func (s *Server) hintsFor(ctx context.Context, form string) (map[string]string, error) {
	return hints.ForForm(ctx, s.db, form)
}

// settingsHints returns the settings form's hints, using the field name when a
// field has no row in the hints table.
func (s *Server) settingsHints(ctx context.Context) (map[string]string, error) {
	stored, err := s.hintsFor(ctx, "settings")
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(settingsHintFields))
	for _, field := range settingsHintFields {
		if h, ok := stored[field]; ok {
			out[field] = h
		} else {
			out[field] = field
		}
	}
	return out, nil
}
