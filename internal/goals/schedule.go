package goals

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// ParseNextCheck interprets a model-supplied next_check value relative to now
// (in loc). Accepted forms: "" (none), durations ("90m", "2h", "1d"),
// "HH:MM" (next occurrence), "tomorrow", "tomorrow HH:MM", and RFC 3339
// timestamps. ok is false when the value is empty or unparseable.
func ParseNextCheck(raw string, now time.Time, loc *time.Location) (time.Time, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return time.Time{}, false
	}
	if loc == nil {
		loc = time.Local
	}
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw)); err == nil {
		return t.UTC(), true
	}
	if d, err := ParseInterval(strings.TrimPrefix(s, "in ")); err == nil && d > 0 {
		return now.Add(d), true
	}
	local := now.In(loc)
	if strings.HasPrefix(s, "tomorrow") {
		rest := strings.TrimSpace(strings.TrimPrefix(s, "tomorrow"))
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "at"))
		h, m := 9, 0
		if rest != "" {
			hh, mm, ok := parseClock(rest)
			if !ok {
				return time.Time{}, false
			}
			h, m = hh, mm
		}
		d := local.AddDate(0, 0, 1)
		return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, loc).UTC(), true
	}
	if h, m, ok := parseClock(strings.TrimPrefix(s, "at ")); ok {
		t := time.Date(local.Year(), local.Month(), local.Day(), h, m, 0, 0, loc)
		if !t.After(local) {
			t = t.AddDate(0, 0, 1)
		}
		return t.UTC(), true
	}
	return time.Time{}, false
}

func parseClock(s string) (int, int, bool) {
	for _, layout := range []string{"15:04", "3:04pm", "3pm", "3:04 pm", "3 pm"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Hour(), t.Minute(), true
		}
	}
	return 0, 0, false
}

// Daily checks use the daemon's wall clock. After a late check the next run
// returns to the original local time, including across daylight saving time.
func DailyTime(clock string, now time.Time, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.Local
	}
	c, err := time.Parse("15:04", clock)
	if err != nil || c.Format("15:04") != clock {
		return time.Time{}, false
	}
	local := now.In(loc)
	for offset := 0; offset <= 1; offset++ {
		day := local.AddDate(0, 0, offset)
		at := time.Date(day.Year(), day.Month(), day.Day(), c.Hour(), c.Minute(), 0, 0, loc)
		// A missing hour in spring moves forward to the first valid minute.
		for at.Format("15:04") < clock && at.Day() == day.Day() {
			at = at.Add(time.Minute)
		}
		if at.After(now) {
			return at.UTC(), true
		}
	}
	return time.Time{}, false
}

// NextRun computes the next run time from an optional model request, clamped
// to the goal's [MinInterval, MaxInterval] window.
func NextRun(g Goal, requested string, now time.Time, loc *time.Location) time.Time {
	if at, ok := DailyTime(g.DailyAt, now, loc); ok {
		return at
	}
	minAt := now.Add(g.MinInterval.D())
	maxAt := now.Add(g.MaxInterval.D())
	t, ok := ParseNextCheck(requested, now, loc)
	if !ok {
		return minAt
	}
	if t.Before(minAt) {
		return minAt
	}
	if t.After(maxAt) {
		return maxAt
	}
	return t
}

// ErrorBackoff returns the delay after the n-th consecutive error:
// MinInterval doubled per error, capped at MaxInterval, at least 5 minutes.
func ErrorBackoff(g Goal, n int) time.Duration {
	d := max(g.MinInterval.D(), FloorInterval)
	for i := 1; i < n && d < g.MaxInterval.D(); i++ {
		d *= 2
	}
	return min(d, max(g.MaxInterval.D(), FloorInterval))
}

// SummaryHash normalizes a summary for duplicate detection.
func SummaryHash(s string) string {
	norm := strings.Join(strings.Fields(strings.ToLower(s)), " ")
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:8])
}
