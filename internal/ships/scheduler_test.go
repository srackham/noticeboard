package ships

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func setSchedule(t *testing.T, u *Updater, schedule string) {
	t.Helper()
	if _, err := u.db.Exec(`UPDATE settings SET ships_schedule = ? WHERE id = 1`, schedule); err != nil {
		t.Fatalf("set schedule: %v", err)
	}
}

// runSchedulerFor starts the scheduler with a short interval and returns a stop
// function that waits for it to finish.
func runSchedulerFor(t *testing.T, u *Updater) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		u.runScheduler(ctx, 10*time.Millisecond)
	}()
	return func() {
		cancel()
		<-done
	}
}

func TestSchedulerRunsDueTime(t *testing.T) {
	sqlDB := newTestDB(t)
	fake := fakeFeed(t, http.StatusOK, feedFixture)
	u := NewWithOptions(sqlDB, Options{
		URL: fake.URL,
		Now: func() time.Time { return time.Date(2024, time.June, 1, 14, 5, 0, 0, time.UTC) },
	})
	setSchedule(t, u, "14:05")
	stop := runSchedulerFor(t, u)
	defer stop()

	deadline := time.Now().Add(2 * time.Second)
	for {
		if n := countShips(t, u); n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduler did not update the ships")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSchedulerSkipsOtherTimes(t *testing.T) {
	sqlDB := newTestDB(t)
	fake := fakeFeed(t, http.StatusOK, feedFixture)
	u := NewWithOptions(sqlDB, Options{
		URL: fake.URL,
		Now: func() time.Time { return time.Date(2024, time.June, 1, 14, 5, 0, 0, time.UTC) },
	})
	setSchedule(t, u, "01:00")
	stop := runSchedulerFor(t, u)
	time.Sleep(100 * time.Millisecond)
	stop()

	if n := countShips(t, u); n != 0 {
		t.Errorf("rows = %d, want none", n)
	}
}
