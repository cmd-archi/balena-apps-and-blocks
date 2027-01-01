// Command data-meter counts how much internet data a balena device uses, and which
// service used it. It writes the answer to the device's tags in the balena dashboard,
// and warns you before a SIM card's limit is reached.
//
// Start reading here. watch.go looks at the traffic, services.go finds out which
// service it belongs to, usage.go adds it up, and report.go tells you about it.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

const stateFile = "/data/data-meter.json"

// How long to wait after a warning could not be sent. Each try uses a little data too.
const retryEvery = 10 * time.Minute

type Settings struct {
	Interface   string // empty: whichever one leads to the internet
	Limit       int64  // bytes a month, 0 for none
	WarnAt      int    // percent of Limit
	MonthStarts int    // day of the month
	ReportEvery time.Duration
	Webhook     string
}

func main() {
	log.SetFlags(0) // balena adds its own timestamps
	s := settings()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	usage := load(stateFile)
	watcher, err := newWatcher()
	if err != nil {
		log.Printf("counting only the total, not each service: %v", err)
	}
	log.Printf("data-meter started: reporting every %s", s.ReportEvery)

	addresses := map[string]string{} // address -> service
	var reported, tried time.Time
	for {
		card := s.Interface
		if card == "" {
			card = internetCard(routes())
		}
		for address, service := range serviceAddresses() {
			addresses[address] = service
		}
		usage.StartMonth(time.Now(), s.MonthStarts)
		usage.AddTotals(readCounters(), bootID(), card)
		usage.AddServices(watcher.Take(), addresses)
		watcher.Watch(card)
		save(stateFile, usage)

		if warning := usage.Warning(s.Limit, s.WarnAt); warning != "" && time.Since(tried) >= retryEvery {
			tried = time.Now()
			if warn(s.Webhook, warning) {
				usage.Warned = usage.Level(s.Limit, s.WarnAt)
				save(stateFile, usage)
			}
			reported = time.Time{} // update the dashboard now
		}
		if time.Since(reported) >= s.ReportEvery {
			report(usage, s.Limit)
			reported = time.Now()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
	}
}

func settings() Settings {
	s := Settings{
		Interface:   os.Getenv("INTERFACE"),
		WarnAt:      number("WARN_AT", 80, 1, 100),
		MonthStarts: number("MONTH_STARTS_ON", 1, 1, 28),
		ReportEvery: time.Hour,
		Webhook:     os.Getenv("WEBHOOK_URL"),
	}
	if text := os.Getenv("MONTHLY_LIMIT"); text != "" {
		limit, err := parseSize(text)
		if err != nil {
			log.Fatalf("MONTHLY_LIMIT=%q must be a size such as 500MB or 5GB", text)
		}
		s.Limit = limit
	}
	if text := os.Getenv("REPORT_EVERY"); text != "" {
		d, err := time.ParseDuration(text)
		if err != nil || d < time.Minute {
			log.Fatalf("REPORT_EVERY=%q must be at least 1m, such as 30m or 6h", text)
		}
		s.ReportEvery = d
	}
	return s
}

func number(name string, fallback, low, high int) int {
	text := os.Getenv(name)
	if text == "" {
		return fallback
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < low || n > high {
		log.Fatalf("%s=%q must be a whole number from %d to %d", name, text, low, high)
	}
	return n
}
