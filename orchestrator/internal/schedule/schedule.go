// Package schedule works out when a schedule starts. Times are wall-clock
// times in the schedule's timezone, so "07:30" stays 07:30 across
// daylight-saving changes.
package schedule

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Spec is when a schedule starts: on the listed weekdays, or on one date,
// at each of the listed times.
type Spec struct {
	Days     []string // mon..sun; all seven means every day
	Times    []string // HH:MM, 24-hour
	OnceDate string   // YYYY-MM-DD; when set, Days is ignored
}

var (
	timePattern = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	dayOrder    = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
	dayNames    = map[string]string{"mon": "Mon", "tue": "Tue", "wed": "Wed", "thu": "Thu", "fri": "Fri", "sat": "Sat", "sun": "Sun"}
	weekdayKey  = map[time.Weekday]string{time.Monday: "mon", time.Tuesday: "tue", time.Wednesday: "wed", time.Thursday: "thu", time.Friday: "fri", time.Saturday: "sat", time.Sunday: "sun"}
)

// MinGap is the least time allowed between two starts on one day.
const MinGap = time.Hour

// Normalize checks a spec and returns it with days and times in order and
// without duplicates.
func Normalize(s Spec) (Spec, error) {
	out := Spec{OnceDate: strings.TrimSpace(s.OnceDate)}
	seen := map[string]bool{}
	for _, t := range s.Times {
		t = strings.TrimSpace(t)
		if !timePattern.MatchString(t) {
			return out, fmt.Errorf("%q is not a time like 07:30", t)
		}
		if !seen[t] {
			seen[t] = true
			out.Times = append(out.Times, t)
		}
	}
	if len(out.Times) == 0 {
		return out, fmt.Errorf("give at least one time of day")
	}
	if len(out.Times) > 12 {
		return out, fmt.Errorf("at most 12 times a day")
	}
	sort.Strings(out.Times)
	for i := 1; i < len(out.Times); i++ {
		a, _ := time.Parse("15:04", out.Times[i-1])
		b, _ := time.Parse("15:04", out.Times[i])
		if b.Sub(a) < MinGap {
			return out, fmt.Errorf("%s and %s are less than an hour apart", out.Times[i-1], out.Times[i])
		}
	}
	if out.OnceDate != "" {
		if _, err := time.Parse("2006-01-02", out.OnceDate); err != nil {
			return out, fmt.Errorf("%q is not a date like 2026-11-27", out.OnceDate)
		}
		return out, nil
	}
	want := map[string]bool{}
	for _, d := range s.Days {
		d = strings.ToLower(strings.TrimSpace(d))
		if len(d) > 3 {
			d = d[:3]
		}
		if _, ok := dayNames[d]; !ok {
			return out, fmt.Errorf("%q is not a day of the week", d)
		}
		want[d] = true
	}
	for _, d := range dayOrder {
		if want[d] {
			out.Days = append(out.Days, d)
		}
	}
	if len(out.Days) == 0 {
		return out, fmt.Errorf("choose at least one day, or a date")
	}
	return out, nil
}

// Next returns the first start strictly after `after`, and false when there
// is none (a one-time schedule whose date has passed).
func Next(s Spec, loc *time.Location, after time.Time) (time.Time, bool) {
	local := after.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	for i := 0; i < 400; i++ {
		d := day.AddDate(0, 0, i) // calendar arithmetic, never +24h
		if s.OnceDate != "" {
			if d.Format("2006-01-02") > s.OnceDate {
				return time.Time{}, false
			}
			if d.Format("2006-01-02") != s.OnceDate {
				continue
			}
		} else if !contains(s.Days, weekdayKey[d.Weekday()]) {
			continue
		}
		for _, hm := range s.Times {
			t, _ := time.Parse("15:04", hm)
			// A time inside a spring-forward gap lands on the first valid
			// instant after it; an ambiguous autumn time is used once.
			at := time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if at.After(after) {
				return at, true
			}
		}
	}
	return time.Time{}, false
}

// Upcoming lists the next n starts after `after`.
func Upcoming(s Spec, loc *time.Location, after time.Time, n int) []time.Time {
	var out []time.Time
	for len(out) < n {
		t, ok := Next(s, loc, after)
		if !ok {
			break
		}
		out = append(out, t)
		after = t
	}
	return out
}

// Sentence says the spec in words: "Every Mon, Tue at 07:30 and 13:00".
func Sentence(s Spec) string {
	times := strings.Join(s.Times, ", ")
	if i := strings.LastIndex(times, ", "); i >= 0 {
		times = times[:i] + " and " + times[i+2:]
	}
	if s.OnceDate != "" {
		if d, err := time.Parse("2006-01-02", s.OnceDate); err == nil {
			return "Once, on " + d.Format("Mon 2 Jan 2006") + " at " + times
		}
	}
	switch strings.Join(s.Days, ",") {
	case "mon,tue,wed,thu,fri,sat,sun":
		return "Every day at " + times
	case "mon,tue,wed,thu,fri":
		return "Every weekday at " + times
	}
	names := make([]string, len(s.Days))
	for i, d := range s.Days {
		names[i] = dayNames[d]
	}
	return "Every " + strings.Join(names, ", ") + " at " + times
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
