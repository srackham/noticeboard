package ships

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeFeed serves a shipping CSV body and counts the requests.
func fakeFeed(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(ts.Close)
	return ts
}

func countShips(t *testing.T, u *Updater) int {
	t.Helper()
	page, err := ListPage(context.Background(), u.db, 1, 1000, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	return page.Total
}

func TestUpdaterStoresShips(t *testing.T) {
	sqlDB := newTestDB(t)
	fake := fakeFeed(t, http.StatusOK, feedFixture)
	u := NewWithOptions(sqlDB, Options{URL: fake.URL})

	updatedAt, err := u.Update(t.Context())
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if want := time.Date(2026, time.December, 5, 4, 56, 0, 0, time.UTC); !updatedAt.Equal(want) {
		t.Errorf("updatedAt = %v, want %v", updatedAt, want)
	}
	if n := countShips(t, u); n != 5 {
		t.Errorf("rows = %d, want 5", n)
	}

	page, err := ListPage(t.Context(), sqlDB, 1, 1000, "TAIHUA", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if len(page.Ships) != 1 {
		t.Fatalf("TAIHUA rows = %d, want 1", len(page.Ships))
	}
	if got := page.Ships[0]; got.LastPort != "BINTULU, SARAWAK" || got.NextPort != "NAPIER" {
		t.Errorf("ports = %q, %q; want BINTULU, SARAWAK and NAPIER", got.LastPort, got.NextPort)
	}
}

func TestUpdaterReplacesPreviousShips(t *testing.T) {
	sqlDB := newTestDB(t)
	if err := Create(t.Context(), sqlDB, sampleValues()); err != nil {
		t.Fatalf("Create: %v", err)
	}
	fake := fakeFeed(t, http.StatusOK, feedFixture)
	u := NewWithOptions(sqlDB, Options{URL: fake.URL})
	if _, err := u.Update(t.Context()); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if n := countShips(t, u); n != 5 {
		t.Errorf("rows = %d, want the feed's 5 and none from before", n)
	}
}

func TestUpdaterKeepsShipsOnFailure(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "HTTP error", status: http.StatusInternalServerError, body: "boom"},
		{name: "no data rows", status: http.StatusOK, body: "In Port\nDate,Vessel Name,IMO,Arrives,Departs,Berth,Agent,Cargo,Last Port,Next Port,\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB := newTestDB(t)
			if err := Create(t.Context(), sqlDB, sampleValues()); err != nil {
				t.Fatalf("Create: %v", err)
			}
			fake := fakeFeed(t, tt.status, tt.body)
			u := NewWithOptions(sqlDB, Options{URL: fake.URL})
			if _, err := u.Update(t.Context()); err == nil {
				t.Fatal("Update succeeded, want an error")
			}
			if n := countShips(t, u); n != 1 {
				t.Errorf("rows = %d, want the previous 1", n)
			}
		})
	}
}
