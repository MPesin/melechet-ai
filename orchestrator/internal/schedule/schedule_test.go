package schedule

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestNextSeveralTimesADay(t *testing.T) {
	loc := mustLoc(t, "Asia/Jerusalem")
	s, err := Normalize(Spec{Days: []string{"Mon", "tue", "wed", "thu", "fri", "sat", "sun"}, Times: []string{"18:00", "09:00", "13:00"}})
	if err != nil {
		t.Fatal(err)
	}
	after := time.Date(2026, 11, 22, 10, 0, 0, 0, loc)
	got := Upcoming(s, loc, after, 4)
	want := []string{"2026-11-22 13:00", "2026-11-22 18:00", "2026-11-23 09:00", "2026-11-23 13:00"}
	for i, w := range want {
		if g := got[i].In(loc).Format("2006-01-02 15:04"); g != w {
			t.Errorf("start %d = %s, want %s", i, g, w)
		}
	}
	if Sentence(s) != "Every day at 09:00, 13:00 and 18:00" {
		t.Errorf("sentence = %q", Sentence(s))
	}
}

func TestNextWeekdaysSkipWeekend(t *testing.T) {
	loc := mustLoc(t, "Europe/Berlin")
	s, _ := Normalize(Spec{Days: []string{"mon", "tue", "wed", "thu", "fri"}, Times: []string{"07:30"}})
	after := time.Date(2026, 11, 20, 8, 0, 0, 0, loc) // a Friday, after 07:30
	got, ok := Next(s, loc, after)
	if !ok || got.In(loc).Format("Mon 2006-01-02 15:04") != "Mon 2026-11-23 07:30" {
		t.Errorf("next = %v %v", got.In(loc), ok)
	}
}

func TestNextKeepsWallClockAcrossDST(t *testing.T) {
	loc := mustLoc(t, "Europe/Berlin")
	s, _ := Normalize(Spec{Days: []string{"sat", "sun", "mon"}, Times: []string{"07:30"}})
	// Clocks go forward on Sun 29 Mar 2026: the day is 23 hours long.
	after := time.Date(2026, 3, 28, 7, 30, 0, 0, loc)
	got := Upcoming(s, loc, after, 2)
	for i, w := range []string{"2026-03-29 07:30", "2026-03-30 07:30"} {
		if g := got[i].In(loc).Format("2006-01-02 15:04"); g != w {
			t.Errorf("start %d = %s, want %s", i, g, w)
		}
	}
	if d := got[0].Sub(after); d != 23*time.Hour {
		t.Errorf("gap across the change = %v, want 23h", d)
	}
}

func TestOnce(t *testing.T) {
	loc := mustLoc(t, "UTC")
	s, _ := Normalize(Spec{OnceDate: "2026-11-27", Times: []string{"09:00"}})
	got, ok := Next(s, loc, time.Date(2026, 11, 22, 0, 0, 0, 0, loc))
	if !ok || got.Format("2006-01-02 15:04") != "2026-11-27 09:00" {
		t.Errorf("next = %v %v", got, ok)
	}
	if _, ok := Next(s, loc, got); ok {
		t.Error("a one-time schedule must not start twice")
	}
}

func TestNormalizeRejects(t *testing.T) {
	for name, s := range map[string]Spec{
		"no times":  {Days: []string{"mon"}},
		"bad time":  {Days: []string{"mon"}, Times: []string{"7:30"}},
		"too close": {Days: []string{"mon"}, Times: []string{"09:00", "09:30"}},
		"no days":   {Times: []string{"09:00"}},
		"bad day":   {Days: []string{"someday"}, Times: []string{"09:00"}},
		"bad date":  {OnceDate: "27/11/2026", Times: []string{"09:00"}},
	} {
		if _, err := Normalize(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
