package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

const (
	missed    = 5 * time.Minute  // a job that is later than this was missed, for example while the power was off
	patience  = time.Hour        // how long to wait for a service that says it is busy
	minUptime = 10 * time.Minute // never reboot sooner after a start, whatever the settings say
)

// These two mean: try again later.
var (
	errBusy          = errors.New("a service on this device is busy")
	errUpdateWaiting = errors.New("an update is waiting, and a restart would let part of it through")
)

// Doer does what a job asks for.
type Doer interface {
	Reboot() error
	Restart(service string) error
}

type Jobs struct {
	Supervisor Doer
	Lock       Lock
	File       string // remembers what was done, so that a reboot does not lead to another one
	Uptime     func() time.Duration
	Waiting    map[string]time.Time // jobs to try again, and their time
}

// Run does the jobs that are due, and says what happened.
func (j Jobs) Run(s Settings, now time.Time) (said []string) {
	done := j.load()
	for _, job := range s.Jobs {
		name := fmt.Sprintf("%s %v %d", job, job.Days, job.Minute)
		due := s.last(job, now)
		waiting := j.Waiting[name].Equal(due)
		if !due.After(done[name]) || now.Sub(due) > patience || (now.Sub(due) > missed && !waiting) {
			delete(j.Waiting, name)
			continue
		}
		if job.Service == "" && j.Uptime() < minUptime {
			said = append(said, "skipping this reboot, because the device has only just started")
			done[name] = due
			_ = j.save(done)
			continue
		}
		// Write it down first. If that fails, do nothing: better no reboot than one after another.
		before := done[name]
		done[name] = due
		if err := j.save(done); err != nil {
			said = append(said, fmt.Sprintf("not doing %s: cannot write to /data: %v", job, err))
			continue
		}
		err := j.do(job)
		switch {
		case errors.Is(err, errBusy), errors.Is(err, errUpdateWaiting):
			if !waiting {
				said = append(said, fmt.Sprintf("%s: %v. Trying again for up to an hour", job, err))
			}
			j.Waiting[name] = due
			done[name] = before
			_ = j.save(done)
		case err != nil:
			said = append(said, fmt.Sprintf("%s did not work: %v", job, err))
		default:
			said = append(said, fmt.Sprintf("%s: done", job))
		}
	}
	return said
}

// do lets go of our own lock for a moment, because balena respects it for reboots and restarts
// too. A lock that one of your services holds still counts.
func (j Jobs) do(job Job) error {
	if err := j.Lock.Set(false); err != nil {
		return err
	}
	if job.Service == "" {
		return j.Supervisor.Reboot()
	}
	return j.Supervisor.Restart(job.Service)
}

func (j Jobs) load() map[string]time.Time {
	done := map[string]time.Time{}
	if data, err := os.ReadFile(j.File); err == nil {
		_ = json.Unmarshal(data, &done)
	}
	if done == nil {
		done = map[string]time.Time{}
	}
	return done
}

func (j Jobs) save(done map[string]time.Time) error {
	for name, t := range done {
		if time.Since(t) > 60*24*time.Hour {
			delete(done, name) // from settings of long ago
		}
	}
	return writeFile(j.File, done)
}

// writeFile writes to a second file and then swaps it in, so that a power cut in the middle
// of a write cannot damage it.
func writeFile(name string, content any) error {
	data, err := json.Marshal(content)
	if err != nil {
		return err
	}
	file, err := os.Create(name + ".new")
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	return os.Rename(name+".new", name)
}
