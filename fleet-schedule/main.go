// Command fleet-schedule decides when a balena device may be updated, and reboots it or
// restarts services at the times you choose. It runs on the device itself, so it needs no
// API key, uses the device's local time and works without internet.
//
// Start reading here. times.go understands times such as "Mon-Fri 02:00-05:00", settings.go
// reads what you want, lock.go holds updates back, jobs.go does the reboots and restarts,
// and supervisor.go talks to balena's own program on the device.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the world's time zones, because this image has no files for them
)

const (
	lockFile     = "/tmp/balena/updates.lock" // balena looks for this file before it updates
	stateFile    = "/data/done.json"
	settingsFile = "/data/settings.json"
)

func main() {
	log.SetFlags(0) // balena adds its own timestamps
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	supervisor := newSupervisor()
	lock := Lock{lockFile}
	jobs := Jobs{Supervisor: supervisor, Lock: lock, File: stateFile, Uptime: uptime, Waiting: map[string]time.Time{}}
	said := map[string]string{}
	say := func(topic, text string) { // only when it is new
		if text != said[topic] && text != "" {
			log.Print(text)
		}
		said[topic] = text
	}
	log.Print("fleet-schedule started")
	_ = lock.Set(true) // hold first, ask later: after a start, an update could begin at any moment

	wasHeld, failed := false, 0
	for tagged := ""; ; {
		now := time.Now()
		get, err := supervisor.Settings(settingsFile, os.Getenv)
		if err == nil {
			failed = 0
			say("settings", "")
		} else if failed++; failed > 4 { // for a minute: just after a start it is normal
			say("settings", "cannot see the newest settings, so no reboots or restarts for now: "+err.Error())
		}
		s := readSettings(get, supervisor.Service, supervisor.Device)
		if s.Problem != "" {
			say("problem", "a setting is not right: "+s.Problem)
		} else {
			say("problem", "")
		}

		allowed := s.UpdatesAllowed(now)
		if err := lock.Set(!allowed); err != nil {
			say("lock", "cannot hold updates back: "+err.Error())
		} else {
			say("lock", "")
		}
		if allowed && wasHeld {
			_ = supervisor.UpdateNow() // if this fails, it only takes longer
		}
		wasHeld = !allowed
		if err == nil && clockIsSet(now) {
			for _, text := range jobs.Run(s, now) {
				log.Print(text)
			}
			_ = lock.Set(!allowed) // a job may have let go of it
		}

		tag := s.Summary(now)
		say("summary", tag)
		if tag != tagged && supervisor.SetTag("schedule", tag) == nil {
			tagged = tag
		}
		pause := 15 * time.Second
		if !allowed && !lock.Held() {
			pause = time.Second // balena is updating. Take the lock as soon as it lets go
		}
		select {
		case <-ctx.Done():
			return // the lock stays, so that updates are still held back while we are stopped
		case <-time.After(pause):
		}
	}
}

// clockIsSet is false on a board with no clock battery, until it has asked the internet.
func clockIsSet(now time.Time) bool { return now.Year() >= 2026 }

func uptime() time.Duration {
	data, _ := os.ReadFile("/proc/uptime")
	var seconds float64
	_, _ = fmt.Sscan(strings.TrimSpace(string(data)), &seconds)
	return time.Duration(seconds) * time.Second
}
