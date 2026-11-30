package xrates

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"noticeboard/internal/settings"
)

// DefaultBaseURL is the Open Exchange Rates API endpoint.
const DefaultBaseURL = "https://openexchangerates.org/api/"

// Updater fetches Open Exchange Rates data and replaces the xrates table.
type Updater struct {
	db      *sql.DB
	client  *http.Client
	baseURL string
	now     func() time.Time
	mu      sync.Mutex
}

// Options are the Updater's injectable dependencies. A zero field keeps its
// default. Tests use them to replace the network and the clock.
type Options struct {
	Client  *http.Client
	BaseURL string
	Now     func() time.Time
}

// New returns an Updater for db.
func New(db *sql.DB) *Updater {
	return NewWithOptions(db, Options{})
}

// NewWithOptions returns an Updater for db with the given dependencies.
func NewWithOptions(db *sql.DB, opts Options) *Updater {
	u := &Updater{
		db:      db,
		client:  &http.Client{Timeout: 20 * time.Second},
		baseURL: DefaultBaseURL,
		now:     time.Now,
	}
	if opts.Client != nil {
		u.client = opts.Client
	}
	if opts.BaseURL != "" {
		u.baseURL = opts.BaseURL
	}
	if opts.Now != nil {
		u.now = opts.Now
	}
	return u
}

// Update fetches the configured currencies and base currency, then replaces the
// stored rates. The previous rates are left in place when anything fails.
func (u *Updater) Update(ctx context.Context) (time.Time, error) {
	if !u.mu.TryLock() {
		return time.Time{}, ErrBusy
	}
	defer u.mu.Unlock()

	st, err := settings.Get(ctx, u.db)
	if err != nil {
		return time.Time{}, err
	}
	appID := strings.TrimSpace(st.RatesKey)
	if appID == "" {
		return time.Time{}, ErrNoAppID
	}
	codes, err := st.CurrencyCodeList()
	if err != nil {
		return time.Time{}, err
	}

	base := strings.ToUpper(strings.TrimSpace(st.BaseCurrency))
	required := make([]string, 0, len(codes)+1)
	required = append(required, codes...)
	if !contains(required, base) {
		required = append(required, base)
	}

	rates, err := u.fetch(ctx, appID, required)
	if err != nil {
		return time.Time{}, err
	}
	updatedAt := u.now().UTC()
	if err := Replace(ctx, u.db, updatedAt, rates, codes, base); err != nil {
		return time.Time{}, err
	}
	return updatedAt, nil
}

// latestResponse is the part of Open Exchange Rates' latest.json response the
// application uses.
type latestResponse struct {
	Base        string             `json:"base"`
	Rates       map[string]float64 `json:"rates"`
	Error       bool               `json:"error"`
	Status      int                `json:"status"`
	Message     string             `json:"message"`
	Description string             `json:"description"`
}

// fetch requests the required symbols. The app ID is never included in an
// error message.
func (u *Updater) fetch(ctx context.Context, appID string, symbols []string) (map[string]float64, error) {
	endpoint, err := url.Parse(strings.TrimRight(u.baseURL, "/") + "/latest.json")
	if err != nil {
		return nil, fmt.Errorf("Open Exchange Rates URL: %w", err)
	}
	q := endpoint.Query()
	q.Set("app_id", appID)
	q.Set("symbols", strings.Join(symbols, ","))
	endpoint.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("Open Exchange Rates request: %w", err)
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch Open Exchange Rates: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read Open Exchange Rates response: %w", err)
	}

	var latest latestResponse
	if err := json.Unmarshal(body, &latest); err != nil {
		return nil, fmt.Errorf("read Open Exchange Rates response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || latest.Error {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden ||
			latest.Status == http.StatusUnauthorized || latest.Status == http.StatusForbidden {
			return nil, errors.New("Open Exchange Rates rejected the app ID")
		}
		msg := strings.TrimSpace(latest.Description)
		if msg == "" {
			msg = strings.TrimSpace(latest.Message)
		}
		if msg != "" {
			return nil, fmt.Errorf("Open Exchange Rates: %s", msg)
		}
		return nil, fmt.Errorf("Open Exchange Rates returned HTTP %s", resp.Status)
	}
	if latest.Base != "USD" {
		return nil, fmt.Errorf("Open Exchange Rates returned base %q, want USD", latest.Base)
	}
	if latest.Rates == nil {
		return nil, errors.New("Open Exchange Rates returned no rates")
	}
	for _, code := range symbols {
		rate, ok := latest.Rates[code]
		if !ok || rate <= 0 {
			return nil, fmt.Errorf("Open Exchange Rates returned no rate for %s", code)
		}
	}
	return latest.Rates, nil
}

// contains reports whether values holds want.
func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
