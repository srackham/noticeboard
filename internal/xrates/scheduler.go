package xrates

import (
	"context"
	"errors"
	"log"
	"time"

	"noticeboard/internal/settings"
)

// RunScheduler updates the rates at the configured local times. It checks
// immediately and then every 20 seconds, so a schedule change takes effect
// without a restart. A minute is run at most once.
func (u *Updater) RunScheduler(ctx context.Context) {
	u.runScheduler(ctx, 20*time.Second)
}

// runScheduler is RunScheduler with a testable interval.
func (u *Updater) runScheduler(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var last string
	check := func() {
		if ctx.Err() != nil {
			return
		}
		now := u.now()
		st, err := settings.Get(ctx, u.db)
		if err != nil {
			log.Printf("xrates scheduler: %v", err)
			return
		}
		times, err := st.ScheduleList()
		if err != nil {
			log.Printf("xrates scheduler: %v", err)
			return
		}
		hhmm := now.Format("15:04")
		if !contains(times, hhmm) {
			return
		}
		key := now.Format("2006-01-02") + " " + hhmm
		if key == last {
			return
		}
		last = key

		updateCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		_, err = u.Update(updateCtx)
		cancel()
		if err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
			log.Printf("xrates scheduler: update: %v", err)
		}
	}

	check()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}
