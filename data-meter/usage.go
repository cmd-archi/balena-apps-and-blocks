package main

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Usage is everything that must survive a power cut.
type Usage struct {
	Month    time.Time        `json:"month"` // when this month started
	Total    int64            `json:"total"`
	Services map[string]int64 `json:"services"`
	Warned   int              `json:"warned"` // percent we already warned about this month

	BootID   string           `json:"boot_id"`
	Counters map[string]int64 `json:"counters"` // what Linux had counted when we last looked
}

// StartMonth goes back to zero when a new month begins on the given day.
func (u *Usage) StartMonth(now time.Time, day int) {
	now = now.UTC()
	start := time.Date(now.Year(), now.Month(), day, 0, 0, 0, 0, time.UTC)
	if start.After(now) {
		start = start.AddDate(0, -1, 0)
	}
	// Only forward: a board with no clock battery can start in the past.
	if start.After(u.Month) {
		u.Month, u.Total, u.Services, u.Warned = start, 0, map[string]int64{}, 0
	}
}

// AddTotals adds what the network card has sent and received since the last time.
func (u *Usage) AddTotals(counters map[string]int64, bootID, card string) {
	firstRun := u.BootID == ""
	if !firstRun {
		before := u.Counters[card]
		now := counters[card]
		// Linux starts at zero when the device restarts or a modem reconnects.
		if u.BootID != bootID || now < before {
			before = 0
		}
		u.Total += now - before
	}
	u.BootID, u.Counters = bootID, counters
}

// AddServices adds the bytes of each container address to its service.
func (u *Usage) AddServices(bytes map[string]int64, addresses map[string]string) {
	for address, n := range bytes {
		if service := addresses[address]; service != "" {
			u.Services[service] += n
		}
	}
}

// Level is the highest warning level that the use has passed: 100, warnAt, or 0 for none.
func (u *Usage) Level(limit int64, warnAt int) int {
	if limit > 0 {
		for _, level := range []int{100, warnAt} {
			if u.Total*100/limit >= int64(level) {
				return level
			}
		}
	}
	return 0
}

// Warning returns a message when the use has passed a level that nobody was told about
// yet. It keeps returning it until Warned is set, so a warning is not lost while the
// device is offline.
func (u *Usage) Warning(limit int64, warnAt int) string {
	if u.Level(limit, warnAt) <= u.Warned {
		return ""
	}
	return fmt.Sprintf("has used %d%% of its data for this month: %s", u.Total*100/limit, u.Text(limit))
}

// Text gives, for example, "1.2 GB of 5.0 GB (my-app 900 MB, everything else 300 MB)".
func (u *Usage) Text(limit int64) string {
	text := size(u.Total)
	if limit > 0 {
		text += " of " + size(limit)
	}
	names := slices.SortedFunc(maps.Keys(u.Services), func(a, b string) int {
		return int(max(-1, min(1, u.Services[b]-u.Services[a]))) // largest first
	})
	var parts []string
	rest := u.Total
	for i, name := range names {
		if i < 4 {
			parts = append(parts, name+" "+size(u.Services[name]))
			rest -= u.Services[name]
		}
	}
	if len(parts) == 0 {
		return text
	}
	return text + " (" + strings.Join(append(parts, "everything else "+size(max(0, rest))), ", ") + ")"
}

// size uses the units on a SIM card bill: 1 MB is 1,000,000 bytes.
func size(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.0f kB", float64(n)/1e3)
}

func parseSize(text string) (int64, error) {
	text = strings.ToUpper(strings.ReplaceAll(text, " ", ""))
	for unit, bytes := range map[string]float64{"MB": 1e6, "GB": 1e9} {
		if number, ok := strings.CutSuffix(text, unit); ok {
			n, err := strconv.ParseFloat(number, 64)
			if err != nil || !(n > 0 && n < 1e6) {
				return 0, fmt.Errorf("not a size")
			}
			return int64(n * bytes), nil
		}
	}
	return 0, fmt.Errorf("no unit")
}

func load(path string) *Usage {
	u := &Usage{}
	data, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(data, u); err != nil {
			log.Printf("starting again from zero, because %s is damaged: %v", path, err)
			u = &Usage{}
		}
	}
	if u.Services == nil {
		u.Services = map[string]int64{}
	}
	return u
}

// save writes to a second file and then swaps it in, so that a power cut in the
// middle of a write cannot damage it.
func save(path string, u *Usage) {
	data, err := json.Marshal(u)
	if err == nil {
		err = writeAndSync(path+".new", data)
	}
	if err == nil {
		err = os.Rename(path+".new", path)
	}
	if err != nil {
		log.Printf("cannot save: %v", err)
	}
}

func writeAndSync(path string, data []byte) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}
