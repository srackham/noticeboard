package xrates

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"noticeboard/internal/settings"
)

// fakeOXR serves a latest.json response and checks the request shape.
func fakeOXR(t *testing.T, status int, body, wantSymbols string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest.json" {
			t.Errorf("path = %q, want /latest.json", r.URL.Path)
		}
		if got := r.URL.Query().Get("app_id"); got != "test-app" {
			t.Errorf("app_id = %q, want test-app", got)
		}
		if wantSymbols != "" {
			if got := r.URL.Query().Get("symbols"); got != wantSymbols {
				t.Errorf("symbols = %q, want %q", got, wantSymbols)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func setRatesSettings(t *testing.T, sqlDB *sql.DB, base, codes string) {
	t.Helper()
	if _, err := sqlDB.Exec(
		`UPDATE settings SET base_currency = ?, currency_codes = ?, xrates_schedule = '01:00' WHERE id = 1`,
		base, codes); err != nil {
		t.Fatalf("set rates settings: %v", err)
	}
}

func TestUpdaterStoresConfiguredRates(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	setRatesSettings(t, sqlDB, "NZD", "USD,AUD")
	if err := settings.SetRatesKey(ctx, sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}

	fake := fakeOXR(t, http.StatusOK,
		`{"base":"USD","rates":{"USD":1,"AUD":0.9,"NZD":1.5}}`, "USD,AUD,NZD")
	u := NewWithOptions(sqlDB, Options{
		BaseURL: fake.URL + "/",
		Now:     func() time.Time { return defaultUpdatedAt() },
	})

	updatedAt, err := u.Update(ctx)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !updatedAt.Equal(defaultUpdatedAt()) {
		t.Errorf("updatedAt = %v, want %v", updatedAt, defaultUpdatedAt())
	}

	got, err := AllRates(ctx, sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("rows = %d, want 3", len(got))
	}
	for code, want := range map[string]float64{"USD": 1, "AUD": 0.9, "NZD": 1.5} {
		r, ok := got[code]
		if !ok {
			t.Errorf("missing %s", code)
			continue
		}
		if r.Rate != want {
			t.Errorf("%s rate = %v, want %v", code, r.Rate, want)
		}
		if r.UpdatedAt != localStamp("2024-06-01T14:05:00Z") {
			t.Errorf("%s updated_at = %q, want fetch time", code, r.UpdatedAt)
		}
	}
}

func TestUpdaterNeedsAppID(t *testing.T) {
	sqlDB := newTestDB(t)
	setRatesSettings(t, sqlDB, "NZD", "USD")
	u := New(sqlDB)

	if _, err := u.Update(context.Background()); !errors.Is(err, ErrNoAppID) {
		t.Errorf("Update = %v, want ErrNoAppID", err)
	}
}

func TestUpdaterFailureKeepsOldRates(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	setRatesSettings(t, sqlDB, "NZD", "USD,AUD")
	if err := settings.SetRatesKey(ctx, sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}
	if err := Create(ctx, sqlDB, Values{
		UpdatedAt: localStamp("2024-05-01T00:00:00Z"), Rate: 9, CurrencyCode: "USD",
	}); err != nil {
		t.Fatalf("seed rate: %v", err)
	}

	fake := fakeOXR(t, http.StatusInternalServerError,
		`{"error":true,"status":500,"message":"boom"}`, "")
	u := NewWithOptions(sqlDB, Options{BaseURL: fake.URL + "/"})
	if _, err := u.Update(ctx); err == nil {
		t.Fatal("Update succeeded on an API failure")
	}

	got, err := AllRates(ctx, sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	if r, ok := got["USD"]; !ok || r.Rate != 9 || r.UpdatedAt != localStamp("2024-05-01T00:00:00Z") {
		t.Errorf("old rates changed after failure: %+v", got)
	}
}

func TestUpdaterRejectsInvalidAPIResponses(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{
			name:   "rejected app id",
			status: http.StatusUnauthorized,
			body:   `{"error":true,"status":401,"message":"invalid_app_id"}`,
			want:   "rejected the app ID",
		},
		{
			name:   "wrong base",
			status: http.StatusOK,
			body:   `{"base":"EUR","rates":{"USD":1,"AUD":0.9,"NZD":1.5}}`,
			want:   "want USD",
		},
		{
			name:   "missing rate",
			status: http.StatusOK,
			body:   `{"base":"USD","rates":{"USD":1,"NZD":1.5}}`,
			want:   "no rate for AUD",
		},
		{
			name:   "no rates",
			status: http.StatusOK,
			body:   `{"base":"USD"}`,
			want:   "no rates",
		},
		{
			name:   "not json",
			status: http.StatusOK,
			body:   `<html>oops</html>`,
			want:   "read Open Exchange Rates response",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB := newTestDB(t)
			ctx := t.Context()
			setRatesSettings(t, sqlDB, "NZD", "USD,AUD")
			if err := settings.SetRatesKey(ctx, sqlDB, "test-app"); err != nil {
				t.Fatalf("SetRatesKey: %v", err)
			}
			fake := fakeOXR(t, tt.status, tt.body, "")
			u := NewWithOptions(sqlDB, Options{BaseURL: fake.URL + "/"})
			_, err := u.Update(ctx)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Update error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestUpdaterBusy(t *testing.T) {
	sqlDB := newTestDB(t)
	u := New(sqlDB)
	u.mu.Lock()
	defer u.mu.Unlock()

	if _, err := u.Update(context.Background()); !errors.Is(err, ErrBusy) {
		t.Errorf("Update = %v, want ErrBusy", err)
	}
}
