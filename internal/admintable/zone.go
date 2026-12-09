package admintable

import (
	"context"
	"database/sql"
	"time"

	"noticeboard/internal/settings"
)

// storedZone returns the zone configured for stored timestamps.
func storedZone(ctx context.Context, db *sql.DB) (*time.Location, error) {
	st, err := settings.Get(ctx, db)
	if err != nil {
		return nil, err
	}
	return st.Location()
}
