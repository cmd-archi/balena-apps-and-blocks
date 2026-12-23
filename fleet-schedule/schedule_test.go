package main

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func at(t *testing.T, zone, text string) time.Time {
	t.Helper()
	place, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	when, err := time.ParseInLocation("2006-01-02 15:04", text, place)
	if err != nil {
		t.Fatal(err)
	}
	return when
}

func settings(values map[string]string) Settings {
	return readSettings(func(name string) string { return values[name] }, "fleet-schedule", "device-1")
}

// 4 January 2027 is a Monday.
func TestUpdateWindow(t *testing.T) {
	for _, c := range []struct {
		window, now string
		want        bool
	}{
		{"02:00-05:00", "2027-01-04 01:59", false},
		{"02:00-05:00", "2027-01-04 02:00", true},
		{"02:00-05:00", "2027-01-04 05:00", false},
		{"Mon-Fri 02:00-05:00", "2027-01-09 03:00", false}, // Saturday
		{"Fri-Mon 02:00-05:00", "2027-01-10 03:00", true},  // Sunday, in a range around the weekend
		{"Mon,Thu 02:00-05:00", "2027-01-07 03:00", true},
		{"Fri 22:00-04:00", "2027-01-09 03:00", true}, // began on Friday
		{"Fri 22:00-04:00", "2027-01-08 03:00", false},
		{"00:00-00:00", "2027-01-04 12:00", true}, // the whole day
		{"02:00-03:00; 14:00-15:00", "2027-01-04 14:30", true},
		{"", "2027-01-04 12:00", true},
		{"always", "2027-01-04 12:00", true},
		{"rubbish", "2027-01-04 12:00", false}, // a typing mistake must not let updates through
		{"25:00-26:00", "2027-01-04 12:00", false},
	} {
		s := settings(map[string]string{"UPDATE_WINDOW": c.window})
		if got := s.UpdatesAllowed(at(t, "UTC", c.now)); got != c.want {
			t.Errorf("%q at %s: updates allowed = %v, want %v", c.window, c.now, got, c.want)
		}
	}
}

func TestLocalTimeAndClockChanges(t *testing.T) {
	s := settings(map[string]string{"UPDATE_WINDOW": "02:00-05:00", "TIMEZONE": "America/New_York"})
	if !s.UpdatesAllowed(at(t, "UTC", "2027-01-04 08:00")) || s.UpdatesAllowed(at(t, "UTC", "2027-01-04 03:00")) {
		t.Error("the window is not in local time")
	}
	// In London, 28 March 2027 has no 01:30 and 31 October 2027 has it twice. Once a day, always.
	job := Job{"", Moment{Days{true, true, true, true, true, true, true}, 90}}
	for _, day := range []string{"2027-03-27", "2027-10-30"} {
		times := map[time.Time]bool{}
		start := at(t, "Europe/London", day+" 12:00")
		for m := range 24 * 60 {
			times[job.Last(start.Add(time.Duration(m)*time.Minute))] = true
		}
		if len(times) != 2 { // the day before, and once in this night
			t.Errorf("%s: want one time in the night, got %v", day, times)
		}
	}
	if s := settings(map[string]string{"TIMEZONE": "Mars/Base"}); s.UpdatesAllowed(time.Now()) || s.Problem == "" {
		t.Error("an unknown time zone must hold updates and be reported")
	}
}

func TestHoldAndWrongClock(t *testing.T) {
	s := settings(map[string]string{"HOLD_UPDATES_UNTIL": "2027-01-05 02:00"})
	if s.UpdatesAllowed(at(t, "UTC", "2027-01-05 01:59")) || !s.UpdatesAllowed(at(t, "UTC", "2027-01-05 02:00")) {
		t.Error("updates must start at the time given")
	}
	s = settings(map[string]string{"UPDATE_WINDOW": "00:00-00:00"})
	if s.UpdatesAllowed(at(t, "UTC", "1970-01-01 03:00")) {
		t.Error("a clock that is not set must hold updates")
	}
}

func TestSummary(t *testing.T) {
	s := settings(map[string]string{
		"UPDATE_WINDOW": "Sat 02:00-05:00", "TIMEZONE": "Europe/London",
		"REBOOT_AT": "Sun 03:00", "RESTART_AT": "my-app 04:00",
	})
	want := "updates wait until Sat 9 Jan 02:00, next reboot Sun 10 Jan 03:00, next restart my-app Tue 5 Jan 04:00 (Europe/London)"
	if got := s.Summary(at(t, "Europe/London", "2027-01-04 12:00")); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	for name, value := range map[string]string{
		"REBOOT_AT": "3am", "RESTART_AT": "my-app", "SPREAD": "a lot", "HOLD_UPDATES_UNTIL": "tomorrow", "UPDATE_WINDOW": "Mon",
	} {
		s := settings(map[string]string{name: value})
		if !strings.Contains(s.Summary(time.Now()), "NOT RIGHT: "+name) {
			t.Errorf("%s=%s is not reported: %s", name, value, s.Summary(time.Now()))
		}
	}
	if s := settings(map[string]string{"RESTART_AT": "fleet-schedule 04:00"}); len(s.Jobs) != 0 || s.Problem == "" {
		t.Error("it must refuse to restart itself")
	}
}

func TestSpread(t *testing.T) {
	seen := map[time.Duration]bool{}
	for _, device := range []string{"a", "b", "c", "d"} {
		s := readSettings(func(name string) string { return map[string]string{"SPREAD": "1h"}[name] }, "", device)
		if s.Spread < 0 || s.Spread >= time.Hour {
			t.Errorf("spread %v is outside the hour", s.Spread)
		}
		seen[s.Spread] = true
	}
	if len(seen) != 4 {
		t.Error("devices must not all go at once")
	}
}

// pretend stands in for the supervisor, and looks whether our lock is out of the way.
type pretend struct {
	lock   Lock
	did    []string
	answer error
}

func (p *pretend) act(what string) error {
	if _, err := os.Stat(p.lock.path); err == nil {
		return errors.New("our own lock is in the way")
	}
	if p.answer == nil {
		p.did = append(p.did, what)
	}
	return p.answer
}
func (p *pretend) Reboot() error                { return p.act("reboot") }
func (p *pretend) Restart(service string) error { return p.act("restart " + service) }

func newJobs(t *testing.T, up time.Duration) (Jobs, *pretend) {
	lock := Lock{filepath.Join(t.TempDir(), "updates.lock")}
	if err := lock.Set(true); err != nil {
		t.Fatal(err)
	}
	p := &pretend{lock: lock}
	return Jobs{p, lock, filepath.Join(t.TempDir(), "state.json"), func() time.Duration { return up }, map[string]time.Time{}}, p
}

func TestJobsRunOnce(t *testing.T) {
	jobs, p := newJobs(t, time.Hour)
	s := settings(map[string]string{"REBOOT_AT": "03:00", "RESTART_AT": "my-app 03:01"})
	start := at(t, "UTC", time.Now().AddDate(0, 0, 1).Format("2006-01-02")+" 02:58")
	for i := range 60 { // 15 minutes
		jobs.Run(s, start.Add(time.Duration(i)*15*time.Second))
		if i%5 == 0 { // the device starts again: only the file is left
			jobs.Waiting = map[string]time.Time{}
		}
	}
	if got := strings.Join(p.did, ", "); got != "reboot, restart my-app" {
		t.Errorf("did %q, want each once", got)
	}
	jobs.Run(s, start.Add(24*time.Hour+3*time.Minute))
	if len(p.did) != 4 {
		t.Errorf("the next day: did %q", p.did)
	}
}

func TestJobsThatMustNotRun(t *testing.T) {
	s := settings(map[string]string{"REBOOT_AT": "03:00"})
	day := time.Now().AddDate(0, 0, 1).Format("2006-01-02")

	jobs, p := newJobs(t, time.Hour)
	jobs.Run(s, at(t, "UTC", day+" 03:20"))
	if len(p.did) != 0 {
		t.Error("a missed reboot must not happen later")
	}
	jobs, p = newJobs(t, time.Minute)
	jobs.Run(s, at(t, "UTC", day+" 03:01"))
	if len(p.did) != 0 {
		t.Error("must not reboot just after a start")
	}
	jobs, p = newJobs(t, time.Hour)
	jobs.File = "/no/such/folder/state.json"
	jobs.Run(s, at(t, "UTC", day+" 03:01"))
	if len(p.did) != 0 {
		t.Error("must not reboot if it cannot remember it")
	}
}

func TestBusyService(t *testing.T) {
	jobs, p := newJobs(t, time.Hour)
	p.answer = errBusy
	s := settings(map[string]string{"REBOOT_AT": "03:00"})
	start := at(t, "UTC", time.Now().AddDate(0, 0, 1).Format("2006-01-02")+" 03:00")
	said := jobs.Run(s, start)
	said = append(said, jobs.Run(s, start.Add(20*time.Minute))...)
	if len(said) != 1 || !strings.Contains(said[0], "busy") {
		t.Errorf("want one message about a busy service, got %q", said)
	}
	p.answer = nil
	jobs.Run(s, start.Add(30*time.Minute))
	jobs.Run(s, start.Add(31*time.Minute))
	if len(p.did) != 1 {
		t.Errorf("want one reboot once the service is free, got %q", p.did)
	}
}

func TestLock(t *testing.T) {
	lock := Lock{filepath.Join(t.TempDir(), "updates.lock")}
	for _, held := range []bool{false, true, true, false, false} {
		if err := lock.Set(held); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(lock.path); (err == nil) != held {
			t.Errorf("held = %v, but the file says %v", held, err)
		}
		if lock.Held() != held {
			t.Errorf("Held() = %v, want %v", lock.Held(), held)
		}
	}
}

func TestSupervisor(t *testing.T) {
	var asked string
	status, answer := 200, `{"state":{"local":{"apps":{"1":{"services":[
		{"serviceName":"other","environment":{"REBOOT_AT":"01:00"}},
		{"serviceName":"fleet-schedule","config":{"environment":{"REBOOT_AT":"05:00"}}}]}}}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, _ := io.ReadAll(r.Body); r.Method == http.MethodGet && len(body) > 0 {
			t.Errorf("a GET must have no body, got %q", body)
		}
		asked = r.Method + " " + r.URL.String() + " " + r.Header.Get("Authorization")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer server.Close()
	s := Supervisor{server.URL, "key", "7", "fleet-schedule", "device"}
	file := filepath.Join(t.TempDir(), "settings.json")
	old := func(string) string { return "old" }

	setting := func(name string) string { get, _ := s.Settings(file, old); return get(name) }
	if got := setting("REBOOT_AT"); got != "05:00" {
		t.Errorf("newest setting: got %q", got)
	}
	if got := setting("UPDATE_WINDOW"); got != "" {
		t.Errorf("a variable that was deleted: got %q", got)
	}
	if err := s.Restart("my-app"); err != nil || asked != "POST /v2/applications/7/restart-service Bearer key" {
		t.Errorf("asked %q, %v", asked, err)
	}
	answer = `{"update_pending":true}`
	if err := s.Restart("my-app"); !errors.Is(err, errUpdateWaiting) || asked != "GET /v1/device Bearer key" {
		t.Errorf("a restart would start a release that is held back: asked %q, %v", asked, err)
	}
	if err := s.UpdateNow(); err != nil || asked != "GET /v1/device Bearer key" {
		t.Errorf("must not disturb a download: asked %q, %v", asked, err)
	}
	answer = `{"update_pending":true,"update_downloaded":true}`
	if err := s.UpdateNow(); err != nil || asked != "POST /v1/update Bearer key" {
		t.Errorf("must start an update that was held: asked %q, %v", asked, err)
	}
	answer = "{}"
	if get, _ := s.Settings(file+".none", old); get("REBOOT_AT") != "old" {
		t.Error("with nothing remembered, use the variables we were started with")
	}
	if get, err := s.Settings(file, old); get("REBOOT_AT") != "05:00" || err == nil {
		t.Errorf("no answer about us: got %q, %v", get("REBOOT_AT"), err)
	}
	status = http.StatusLocked
	if err := s.Reboot(); !errors.Is(err, errBusy) {
		t.Errorf("a lock must mean busy, got %v", err)
	}
}
