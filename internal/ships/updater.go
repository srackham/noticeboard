package ships

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"noticeboard/internal/localtime"
)

// DefaultURL is the Port of Tauranga shipping schedule CSV feed.
const DefaultURL = "http://www.port-tauranga.co.nz/shippingcsv.php"

// Updater fetches the shipping CSV feed and replaces the ships table.
type Updater struct {
	db     *sql.DB
	client *http.Client
	url    string
	now    func() time.Time
	mu     sync.Mutex
}

// Options are the Updater's injectable dependencies. A zero field keeps its
// default. Tests use them to replace the network and the clock.
type Options struct {
	Client *http.Client
	URL    string
	Now    func() time.Time
}

// New returns an Updater for db.
func New(db *sql.DB) *Updater {
	return NewWithOptions(db, Options{})
}

// NewWithOptions returns an Updater for db with the given dependencies.
func NewWithOptions(db *sql.DB, opts Options) *Updater {
	u := &Updater{
		db:     db,
		client: &http.Client{Timeout: 20 * time.Second},
		url:    DefaultURL,
		now:    time.Now,
	}
	if opts.Client != nil {
		u.client = opts.Client
	}
	if opts.URL != "" {
		u.url = opts.URL
	}
	if opts.Now != nil {
		u.now = opts.Now
	}
	return u
}

// Update fetches the feed and replaces the stored ships. It returns the feed's
// generation time, which is the time of its Date column. The previous ships
// are left in place when anything fails.
func (u *Updater) Update(ctx context.Context) (time.Time, error) {
	if !u.mu.TryLock() {
		return time.Time{}, ErrBusy
	}
	defer u.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.url, nil)
	if err != nil {
		return time.Time{}, fmt.Errorf("shipping CSV request: %w", err)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return time.Time{}, fmt.Errorf("fetch shipping CSV: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return time.Time{}, fmt.Errorf("read shipping CSV: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("shipping CSV returned HTTP %s", resp.Status)
	}

	loc, err := storedZone(ctx, u.db)
	if err != nil {
		return time.Time{}, err
	}
	rows, skipped, err := Parse(bytes.NewReader(body), loc)
	if err != nil {
		return time.Time{}, err
	}
	if len(rows) == 0 {
		return time.Time{}, fmt.Errorf("shipping CSV returned no ships")
	}
	if skipped > 0 {
		log.Printf("ships updater: skipped %d unreadable CSV rows", skipped)
	}
	if err := Replace(ctx, u.db, rows); err != nil {
		return time.Time{}, err
	}
	updatedAt, err := localtime.ParseIn(rows[0].UpdatedAt, loc)
	if err != nil {
		return time.Time{}, fmt.Errorf("shipping CSV date: %w", err)
	}
	return updatedAt, nil
}
