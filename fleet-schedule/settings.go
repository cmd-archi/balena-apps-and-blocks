package main

import (
	"fmt"
	"hash/fnv"
	"strings"
	"time"
)

// Settings is what you asked for in the balena dashboard.
type Settings struct {
	Zone    *time.Location
	Windows []Window  // when updates are allowed. None: always
	Hold    time.Time // no updates before this
	Jobs    []Job
	Spread  time.Duration // how much later this device does its jobs than the first one

	Broken  bool   // the update settings make no sense, so hold updates until they do
	Problem string // what is wrong, for the dashboard
}

var settingNames = []string{"TIMEZONE", "UPDATE_WINDOW", "HOLD_UPDATES_UNTIL", "REBOOT_AT", "RESTART_AT", "SPREAD"}

// Job is something to do at a repeating time.
type Job struct {
	Service string // restart this service, or empty to reboot the device
	Moment
}

func (j Job) String() string {
	if j.Service == "" {
		return "reboot"
	}
	return "restart " + j.Service
}

func readSettings(get func(string) string, ownService, device string) Settings {
	s := Settings{Zone: time.UTC}
	problem := func(name string, err error) {
		if s.Problem == "" {
			s.Problem = name + ": " + err.Error()
		}
	}
	updates := func(name string, err error) { problem(name, err); s.Broken = true }

	if name := get("TIMEZONE"); name != "" {
		zone, err := time.LoadLocation(name)
		if err != nil || name == "Local" {
			updates("TIMEZONE", fmt.Errorf("%q is not known. Write it like Europe/London", name))
			zone = nil
		}
		if s.Zone = zone; zone == nil {
			s.Zone = time.UTC
			return s // every other time would be wrong
		}
	}
	if text := strings.TrimSpace(get("UPDATE_WINDOW")); text != "" && !strings.EqualFold(text, "always") {
		for _, part := range list(text) {
			w, err := parseWindow(part)
			if err != nil {
				updates("UPDATE_WINDOW", err)
				continue
			}
			s.Windows = append(s.Windows, w)
		}
	}
	if text := strings.TrimSpace(get("HOLD_UPDATES_UNTIL")); text != "" {
		t, err := time.ParseInLocation("2006-01-02 15:04", text, s.Zone)
		if err != nil {
			updates("HOLD_UPDATES_UNTIL", fmt.Errorf("%q must look like 2027-01-05 02:00", text))
		}
		s.Hold = t
	}
	for _, part := range list(get("REBOOT_AT")) {
		m, err := parseMoment(part)
		if err != nil {
			problem("REBOOT_AT", err)
			continue
		}
		s.Jobs = append(s.Jobs, Job{"", m})
	}
	for _, part := range list(get("RESTART_AT")) {
		service, when, _ := strings.Cut(part, " ")
		m, err := parseMoment(when)
		switch {
		case err != nil:
			problem("RESTART_AT", fmt.Errorf("%q must look like my-app 04:00 or my-app Sun 04:00", part))
		case service == ownService:
			problem("RESTART_AT", fmt.Errorf("%s cannot restart itself", service))
		default:
			s.Jobs = append(s.Jobs, Job{service, m})
		}
	}
	if text := get("SPREAD"); text != "" {
		most, err := time.ParseDuration(text)
		if err != nil || most < 0 || most > 6*time.Hour {
			problem("SPREAD", fmt.Errorf("%q must be from 0m to 6h, such as 30m", text))
		} else if most > 0 {
			// Always the same for one device, but different for each.
			hash := fnv.New32a()
			_, _ = hash.Write([]byte(device))
			s.Spread = (time.Duration(hash.Sum32()) * time.Millisecond) % most
		}
	}
	return s
}

// list splits "a; b" into its parts.
func list(text string) []string {
	var parts []string
	for part := range strings.SplitSeq(text, ";") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

func (s Settings) UpdatesAllowed(now time.Time) bool {
	if s.Broken {
		return false
	}
	if s.Hold.IsZero() && len(s.Windows) == 0 {
		return true
	}
	if !clockIsSet(now) || now.Before(s.Hold) {
		return false
	}
	now = now.In(s.Zone)
	for _, w := range s.Windows {
		if w.Open(now) {
			return true
		}
	}
	return len(s.Windows) == 0
}

// nextUpdates is when updates are allowed again.
func (s Settings) nextUpdates(now time.Time) time.Time {
	from := now.In(s.Zone)
	if from.Before(s.Hold) {
		from = s.Hold
		if s.UpdatesAllowed(from) {
			return from
		}
	}
	var first time.Time
	for _, w := range s.Windows {
		if t := w.Next(from); first.IsZero() || t.Before(first) {
			first = t
		}
	}
	return first
}

// Summary gives, for example, "updates wait until Sat 2 Jan 02:00, next reboot Sun 3 Jan 03:00
// (Europe/London)".
func (s Settings) Summary(now time.Time) string {
	const format = "Mon 2 Jan 15:04"
	if !clockIsSet(now) {
		return "waiting for the right time"
	}
	var parts []string
	if s.Problem != "" {
		parts = append(parts, "NOT RIGHT: "+s.Problem)
	}
	switch {
	case s.Broken:
		parts = append(parts, "updates wait until this is fixed")
	case s.UpdatesAllowed(now):
		parts = append(parts, "updates allowed")
	default:
		parts = append(parts, "updates wait until "+s.nextUpdates(now).Format(format))
	}
	next := map[string]time.Time{}
	var order []string
	for _, j := range s.Jobs {
		name, t := j.String(), s.next(j, now)
		if next[name].IsZero() {
			order = append(order, name)
		}
		if next[name].IsZero() || t.Before(next[name]) {
			next[name] = t
		}
	}
	for _, name := range order {
		parts = append(parts, "next "+name+" "+next[name].Format(format))
	}
	return strings.Join(parts, ", ") + " (" + s.Zone.String() + ")"
}

// last and next give a job's times on this device.
func (s Settings) last(j Job, now time.Time) time.Time {
	return j.Last(now.In(s.Zone).Add(-s.Spread)).Add(s.Spread)
}
func (s Settings) next(j Job, now time.Time) time.Time {
	return j.Next(now.In(s.Zone).Add(-s.Spread)).Add(s.Spread)
}
