package xrates

import (
	"context"
	"net/http"
	"testing"
	"time"

	"noticeboard/internal/settings"
)

func TestSchedulerRunsDueTime(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	setRatesSettings(t, sqlDB, "NZD", "USD")
	if _, err := sqlDB.Exec(`UPDATE settings SET xrates_schedule = '14:05' WHERE id = 1`); err != nil {
		t.Fatalf("set schedule: %v", err)
	}
	if err := settings.SetRatesKey(ctx, sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}

	fake := fakeOXR(t, http.StatusOK,
		`{"base":"USD","rates":{"USD":1,"NZD":1.5}}`, "USD,NZD")
	u := NewWithOptions(sqlDB, Options{
		BaseURL: fake.URL + "/",
		Now:     func() time.Time { return defaultUpdatedAt() },
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		u.runScheduler(ctx, 10*time.Millisecond)
	}()
	defer func() {
		cancel()
		<-done
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		rates, err := AllRates(ctx, sqlDB)
		if err != nil {
			t.Fatalf("AllRates: %v", err)
		}
		if len(rates) == 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduler did not update; rows = %d", len(rates))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSchedulerSkipsOtherTimes(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	setRatesSettings(t, sqlDB, "NZD", "USD")
	if _, err := sqlDB.Exec(`UPDATE settings SET xrates_schedule = '01:00' WHERE id = 1`); err != nil {
		t.Fatalf("set schedule: %v", err)
	}
	if err := settings.SetRatesKey(ctx, sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}

	fake := fakeOXR(t, http.StatusOK,
		`{"base":"USD","rates":{"USD":1,"NZD":1.5}}`, "USD,NZD")
	u := NewWithOptions(sqlDB, Options{
		BaseURL: fake.URL + "/",
		Now:     func() time.Time { return defaultUpdatedAt() },
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		u.runScheduler(ctx, 10*time.Millisecond)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	<-done

	rates, err := AllRates(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	if len(rates) != 0 {
		t.Errorf("scheduler ran outside its schedule: %d rows", len(rates))
	}
}
