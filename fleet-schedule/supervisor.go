package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"time"
)

// Supervisor is balena's own program on the device. Its programming interface is described at
// https://docs.balena.io/reference/supervisor/supervisor-api
type Supervisor struct {
	address, key, app string
	Service, Device   string // our own names
}

func newSupervisor() Supervisor {
	return Supervisor{
		os.Getenv("BALENA_SUPERVISOR_ADDRESS"), os.Getenv("BALENA_SUPERVISOR_API_KEY"), os.Getenv("BALENA_APP_ID"),
		os.Getenv("BALENA_SERVICE_NAME"), os.Getenv("BALENA_DEVICE_UUID"),
	}
}

// Settings returns this service's newest variables from the dashboard.
//
// Normally a changed variable arrives when the service is restarted. But that is an update too,
// so while we hold updates back it would never arrive, and you could not change the schedule.
// The supervisor already knows the new values, so ask it. If it does not answer, use the
// ones it gave last time, or else the variables that we were started with, and say so.
func (s Supervisor) Settings(file string, started func(string) string) (get func(string) string, err error) {
	saved := map[string]string{}
	fallback := started
	if old, err := os.ReadFile(file); err == nil && json.Unmarshal(old, &saved) == nil {
		fallback = func(name string) string { return saved[name] }
	}
	data, err := s.call(http.MethodGet, "/v2/local/target-state", nil)
	var state any
	if err == nil {
		err = json.Unmarshal(data, &state)
	}
	if err != nil {
		return fallback, err
	}
	variables := findService(state, s.Service)
	if variables == nil {
		return fallback, fmt.Errorf("balena did not mention the service %q", s.Service)
	}
	newest := map[string]string{}
	for _, name := range settingNames {
		if text, _ := variables[name].(string); text != "" {
			newest[name] = text
		}
	}
	if !maps.Equal(newest, saved) || len(newest) == 0 {
		_ = writeFile(file, newest) // if this fails, we only lose the memory of it
	}
	return func(name string) string { return newest[name] }, nil
}

// findService looks for a service anywhere in the answer, and returns its variables. Where
// they are is not the same in every version.
func findService(state any, name string) map[string]any {
	switch v := state.(type) {
	case map[string]any:
		if v["serviceName"] == name {
			for _, inside := range []any{v, v["config"]} {
				if m, ok := inside.(map[string]any); ok {
					if variables, ok := m["environment"].(map[string]any); ok {
						return variables
					}
				}
			}
		}
		for _, inside := range v {
			if found := findService(inside, name); found != nil {
				return found
			}
		}
	case []any:
		for _, inside := range v {
			if found := findService(inside, name); found != nil {
				return found
			}
		}
	}
	return nil
}

func (s Supervisor) Reboot() error {
	_, err := s.call(http.MethodPost, "/v1/reboot", map[string]any{})
	return err
}

// Restart starts a service again. The supervisor always starts the newest release it knows, even
// if that one is being held back or is not downloaded yet. So while an update waits, do not ask.
func (s Supervisor) Restart(service string) error {
	update, err := s.update()
	if err != nil {
		return err
	}
	if update.Pending {
		return errUpdateWaiting
	}
	_, err = s.call(http.MethodPost, "/v2/applications/"+s.app+"/restart-service", map[string]any{"serviceName": service})
	return err
}

type update struct {
	Pending    bool `json:"update_pending"`
	Downloaded bool `json:"update_downloaded"`
}

func (s Supervisor) update() (u update, err error) {
	data, err := s.call(http.MethodGet, "/v1/device", nil)
	if err != nil {
		return u, err
	}
	return u, json.Unmarshal(data, &u)
}

// UpdateNow starts an update that was held back. Without it, the supervisor looks again only
// after up to 15 minutes, and a short window could be over by then. "cancel" ends that wait.
// An update that is still downloading is left alone.
func (s Supervisor) UpdateNow() error {
	if update, err := s.update(); err != nil || !update.Downloaded {
		return err
	}
	_, err := s.call(http.MethodPost, "/v1/update", map[string]bool{"force": false, "cancel": true})
	return err
}

func (s Supervisor) SetTag(name, value string) error {
	_, err := s.call(http.MethodPatch, "/v2/device/tags", map[string]string{name: value})
	return err
}

func (s Supervisor) call(method, path string, body any) ([]byte, error) {
	if s.address == "" {
		return nil, fmt.Errorf("add the label io.balena.features.supervisor-api: '1' to this service")
	}
	var content io.Reader
	if body != nil { // the supervisor refuses a GET that has one
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		content = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, s.address+path, content)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.key)
	client := http.Client{Timeout: 10 * time.Second}
	if method == http.MethodPost {
		client.Timeout = 2 * time.Minute // stopping a service can take a while
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	switch {
	case err != nil:
		return nil, err
	case resp.StatusCode == http.StatusLocked:
		return nil, errBusy
	case resp.StatusCode >= 300:
		return nil, fmt.Errorf("balena answered %s: %.150s", resp.Status, answer)
	}
	return answer, nil
}
