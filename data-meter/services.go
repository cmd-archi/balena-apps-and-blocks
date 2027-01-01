package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var containerID = regexp.MustCompile(`[0-9a-f]{64}`)

// serviceAddresses returns the address of every service on this device, except those that
// share the device's own network. For example {"172.18.0.3": "my-app"}.
func serviceAddresses() map[string]string {
	names := serviceNames()
	own := localAddresses("/proc/self")
	found := map[string]string{}
	seen := map[string]bool{}
	// Every program on the device has a folder in /proc. It says which container the
	// program is in, and which addresses that container has.
	folders, _ := filepath.Glob("/proc/[0-9]*")
	for _, folder := range folders {
		groups, _ := os.ReadFile(folder + "/cgroup")
		id := containerID.FindString(string(groups))
		if id == "" || seen[id] {
			continue
		}
		addresses := localAddresses(folder)
		if len(addresses) == 0 || slices.Equal(addresses, own) {
			continue
		}
		seen[id] = true
		name := names[id]
		if name == "" {
			continue // balena's own containers
		}
		for _, address := range addresses {
			found[address] = name
		}
	}
	return found
}

func localAddresses(folder string) []string {
	data, _ := os.ReadFile(folder + "/net/fib_trie")
	return parseLocal(string(data))
}

func parseLocal(text string) []string {
	var found []string
	address := ""
	for line := range strings.Lines(text) {
		// An address is on one line, and what it is on the next:
		//    |-- 172.18.0.3
		//       /32 host LOCAL
		if _, after, ok := strings.Cut(line, "|-- "); ok {
			address = strings.TrimSpace(after)
		} else if strings.Contains(line, "host LOCAL") && !strings.HasPrefix(address, "127.") {
			found = append(found, address)
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// serviceNames asks the balena supervisor which container belongs to which service.
func serviceNames() map[string]string {
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(os.Getenv("BALENA_SUPERVISOR_ADDRESS") + "/v2/containerId?apikey=" +
		os.Getenv("BALENA_SUPERVISOR_API_KEY"))
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var answer struct{ Services map[string]string }
	if json.NewDecoder(resp.Body).Decode(&answer) != nil {
		return nil
	}
	names := map[string]string{}
	for name, id := range answer.Services {
		names[id] = name
	}
	return names
}
