package agenda

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
)

type event struct {
	uid, title, rule      string
	seq                   int
	start, end, instance  time.Time
	excluded              []time.Time
	canceled, bad, allDay bool
}

func dateTime(spec, value string) (time.Time, error) {
	loc := time.Local
	for _, part := range strings.Split(spec, ";") {
		if strings.HasPrefix(part, "TZID=") {
			var err error
			loc, err = time.LoadLocation(strings.Trim(strings.TrimPrefix(part, "TZID="), "\""))
			if err != nil {
				return time.Time{}, err
			}
		}
	}
	if strings.HasSuffix(value, "Z") {
		return time.Parse("20060102T150405Z", value)
	}
	if len(value) == 8 {
		return time.ParseInLocation("20060102", value, loc)
	}
	return time.ParseInLocation("20060102T150405", value, loc)
}

func parseEvent(lines []string) event {
	var e event
	for _, l := range lines {
		spec, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		key, _, _ := strings.Cut(spec, ";")
		var err error
		switch key {
		case "UID":
			e.uid = v
		case "SUMMARY":
			e.title = strings.NewReplacer("\\,", ",", "\\n", " ", "\\;", ";").Replace(v)
		case "SEQUENCE":
			e.seq, err = strconv.Atoi(v)
		case "DTSTART":
			e.allDay = len(v) == 8
			e.start, err = dateTime(spec, v)
		case "DTEND":
			e.end, err = dateTime(spec, v)
		case "RECURRENCE-ID":
			e.instance, err = dateTime(spec, v)
			if strings.Contains(spec, "RANGE=") {
				e.bad = true
			}
		case "STATUS":
			e.canceled = v == "CANCELLED"
		case "RRULE":
			e.rule = v
		case "RDATE", "EXRULE":
			e.bad = true
		case "EXDATE":
			for _, d := range strings.Split(v, ",") {
				t, er := dateTime(spec, d)
				if er != nil {
					e.bad = true
				}
				e.excluded = append(e.excluded, t)
			}
		}
		if err != nil {
			e.bad = true
		}
	}
	return e
}

// Expand supported rules in the organizer's location, preserving wall time
// through daylight saving changes. Never silently drop unknown rule parts.
func instances(e event, until time.Time) ([]time.Time, error) {
	if e.rule == "" {
		return []time.Time{e.start}, nil
	}
	step, count := 1, 0
	freq, days := "", ""
	var stop time.Time
	var err error
	bad := errors.New("unsupported recurrence")
	for _, field := range strings.Split(e.rule, ";") {
		key, value, _ := strings.Cut(field, "=")
		switch key {
		case "FREQ":
			freq = value
		case "INTERVAL":
			step, err = strconv.Atoi(value)
			if step < 1 {
				return nil, bad
			}
		case "COUNT":
			count, err = strconv.Atoi(value)
			if count < 1 {
				return nil, bad
			}
		case "UNTIL":
			stop, err = dateTime("", value)
		case "BYDAY":
			days = value
		case "WKST":
			if value != "MO" {
				return nil, bad
			}
		default:
			return nil, bad
		}
		if err != nil {
			return nil, bad
		}
	}
	if freq != "DAILY" && freq != "WEEKLY" {
		return nil, bad
	}
	weekdays := []string{"SU", "MO", "TU", "WE", "TH", "FR", "SA"}
	accepted := map[string]bool{}
	if days != "" {
		for _, day := range strings.Split(days, ",") {
			if len(day) != 2 || !strings.Contains(",SU,MO,TU,WE,TH,FR,SA,", ","+day+",") {
				return nil, bad
			}
			accepted[day] = true
		}
	} else if freq == "WEEKLY" {
		accepted[weekdays[e.start.Weekday()]] = true
	}
	var out []time.Time
	for i, t := 0, e.start; t.Before(until); i, t = i+1, t.AddDate(0, 0, 1) {
		if i > 36525 {
			return nil, bad
		}
		if !stop.IsZero() && t.After(stop) {
			break
		}
		period := i
		if freq == "WEEKLY" {
			period = (i + (int(e.start.Weekday())+6)%7) / 7
		}
		if period%step != 0 || len(accepted) > 0 && !accepted[weekdays[t.Weekday()]] {
			continue
		}
		out = append(out, t)
		if count != 0 && len(out) >= count {
			break
		}
	}
	return out, nil
}
func calendar(path string, now time.Time) ([]Meeting, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := bounded(f, 4<<20)
	if err != nil {
		return nil, err
	}
	data := strings.ReplaceAll(string(b), "\r\n", "\n")
	if !strings.Contains(data, "BEGIN:VCALENDAR") || !strings.Contains(data, "END:VCALENDAR") {
		return nil, errors.New("incomplete calendar")
	}
	data = strings.NewReplacer("\n ", "", "\n\t", "").Replace(data)
	events := map[string]event{}
	skipped := 0
	key := func(uid string, t time.Time) string { return briefing.Key(uid, t.UTC()) }
	var rows []string
	inside, alarm := false, false
	for _, line := range strings.Split(data, "\n") {
		switch line {
		case "BEGIN:VEVENT":
			inside = true
			rows = nil
		case "END:VEVENT":
			e := parseEvent(rows)
			inside = false
			if e.uid == "" {
				skipped++
				continue
			}
			k := key(e.uid, e.instance)
			if prev, ok := events[k]; !ok || e.seq >= prev.seq {
				events[k] = e
			}
		case "BEGIN:VALARM":
			alarm = true
		case "END:VALARM":
			alarm = false
		default:
			if inside && !alarm {
				rows = append(rows, line)
			}
		}
	}
	if inside {
		skipped++
	}
	var out []Meeting
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	through := from.AddDate(0, 0, 7)
	for _, e := range events {
		if e.bad {
			skipped++
			continue
		}
		if parent, ok := events[key(e.uid, time.Time{})]; ok && parent.canceled {
			continue
		}
		if e.canceled {
			continue
		}
		if e.start.IsZero() {
			skipped++
			continue
		}
		dates, err := instances(e, through)
		if err != nil {
			skipped++
			continue
		}
		for _, t := range dates {
			if t.Before(from) || !t.Before(through) {
				continue
			}
			origin := e.instance
			if e.rule != "" {
				origin = t
			}
			if e.instance.IsZero() && !origin.IsZero() {
				if _, overridden := events[key(e.uid, origin)]; overridden {
					continue
				}
			}
			excluded := false
			for _, d := range e.excluded {
				if t.Equal(d) {
					excluded = true
				}
			}
			if excluded {
				continue
			}
			m := Meeting{AllDay: e.allDay, ID: key(e.uid, origin), Title: e.title, Start: t}
			if e.end.After(e.start) {
				end := t.Add(e.end.Sub(e.start))
				m.End = &end
			}
			if m.Title == "" {
				m.Title = "Untitled meeting"
			}
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	if skipped > 0 {
		return out, fmt.Errorf("%d invalid or unsupported events omitted", skipped)
	}
	return out, nil
}
