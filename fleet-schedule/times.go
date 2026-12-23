package main

import (
	"fmt"
	"strings"
	"time"
)

// Days says on which days of the week something happens.
type Days [7]bool // Sunday is 0, as in Go

var dayNames = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// Moment is a repeating time, such as "Sun 03:00".
type Moment struct {
	Days   Days
	Minute int // after midnight
}

// Window is a repeating period, such as "Mon-Fri 02:00-05:00". If it goes past midnight, the
// day is the one on which it starts.
type Window struct {
	Moment
	Length time.Duration
}

// parseDays reads "Mon", "Mon-Fri", "Mon,Thu", "daily" or a mix with commas.
func parseDays(text string) (days Days, err error) {
	if strings.EqualFold(text, "daily") {
		return Days{true, true, true, true, true, true, true}, nil
	}
	for part := range strings.SplitSeq(text, ",") {
		first, last, isRange := strings.Cut(part, "-")
		from, ok1 := dayNumber(first)
		to, ok2 := from, true
		if isRange {
			to, ok2 = dayNumber(last)
		}
		if !ok1 || !ok2 {
			return days, fmt.Errorf("%q is not a day. Use Mon, Tue, Wed, Thu, Fri, Sat, Sun or daily", part)
		}
		for d := from; ; d = (d + 1) % 7 {
			days[d] = true
			if d == to {
				break
			}
		}
	}
	return days, nil
}

func dayNumber(text string) (int, bool) {
	for i, name := range dayNames {
		if strings.EqualFold(text, name) {
			return i, true
		}
	}
	return 0, false
}

func parseClock(text string) (minute int, err error) {
	t, err := time.Parse("15:04", text)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time. Write it like 03:00 or 17:30", text)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// splitDays takes "Sun 03:00" apart. Without days it means every day.
func splitDays(text string) (Days, string, error) {
	f := strings.Fields(text)
	switch len(f) {
	case 1:
		days, _ := parseDays("daily")
		return days, f[0], nil
	case 2:
		days, err := parseDays(f[0])
		return days, f[1], err
	}
	return Days{}, "", fmt.Errorf("%q must look like 03:00 or Sun 03:00", text)
}

func parseMoment(text string) (m Moment, err error) {
	var clock string
	if m.Days, clock, err = splitDays(text); err != nil {
		return m, err
	}
	m.Minute, err = parseClock(clock)
	return m, err
}

func parseWindow(text string) (w Window, err error) {
	var clocks string
	if w.Days, clocks, err = splitDays(text); err != nil {
		return w, err
	}
	first, last, ok := strings.Cut(clocks, "-")
	if !ok {
		return w, fmt.Errorf("%q must have a start and an end, like 02:00-05:00", text)
	}
	if w.Minute, err = parseClock(first); err != nil {
		return w, err
	}
	end, err := parseClock(last)
	if err != nil {
		return w, err
	}
	if end <= w.Minute {
		end += 24 * 60 // past midnight
	}
	w.Length = time.Duration(end-w.Minute) * time.Minute
	return w, nil
}

// on gives the moment on one date. Go works out what to do when the clocks change.
func (m Moment) on(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, m.Minute, 0, 0, day.Location())
}

// Last is the newest time that is not after now.
func (m Moment) Last(now time.Time) time.Time {
	for back := 0; back <= 8; back++ {
		t := m.on(now.AddDate(0, 0, -back))
		if m.Days[t.Weekday()] && !t.After(now) {
			return t
		}
	}
	return time.Time{} // never: there is always a day in the week
}

// Next is the first time after now.
func (m Moment) Next(now time.Time) time.Time {
	for ahead := 0; ahead <= 8; ahead++ {
		t := m.on(now.AddDate(0, 0, ahead))
		if m.Days[t.Weekday()] && t.After(now) {
			return t
		}
	}
	return time.Time{}
}

// end is when a window that opened at this time closes, on the clock on the wall.
func (w Window) end(start time.Time) time.Time {
	return time.Date(start.Year(), start.Month(), start.Day(), 0, w.Minute+int(w.Length.Minutes()), 0, 0, start.Location())
}

func (w Window) Open(now time.Time) bool { return now.Before(w.end(w.Last(now))) }
