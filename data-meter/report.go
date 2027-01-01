package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"time"
)

// report tells the log and the balena dashboard.
func report(u *Usage, limit int64) {
	text := u.Text(limit)
	log.Printf("used since %s: %s", u.Month.Format("2 Jan"), text)
	setTags(map[string]string{"data_this_month": text})
}

// warn tells the log and, if set, a chat webhook. It returns false if that did not work.
func warn(webhook, text string) bool {
	log.Printf("WARNING: this device %s", text)
	if webhook == "" {
		return true
	}
	// Slack's format. Discord accepts it too, if you add /slack to its URL.
	message := map[string]string{"text": os.Getenv("BALENA_DEVICE_NAME_AT_INIT") + " " + text}
	if err := send(http.MethodPost, webhook, message); err != nil {
		log.Printf("the warning was not sent, trying again in %s: %v", retryEvery, err)
		return false
	}
	return true
}

// setTags hands the tags to the balena supervisor on this device, which keeps
// retrying until balenaCloud has them. No API key is needed.
func setTags(tags map[string]string) {
	address, key := os.Getenv("BALENA_SUPERVISOR_ADDRESS"), os.Getenv("BALENA_SUPERVISOR_API_KEY")
	if address == "" {
		log.Print("no dashboard tags: add the label io.balena.features.supervisor-api: '1' to this service")
		return
	}
	if err := send(http.MethodPatch, address+"/v2/device/tags?apikey="+key, tags); err != nil {
		log.Printf("could not set dashboard tags, trying again at the next report. This needs supervisor 17.8 or newer: %v", err)
	}
}

func send(method, address string, body any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, address, bytes.NewReader(data))
	if err != nil {
		return errors.New("the address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		var e *url.Error
		if errors.As(err, &e) {
			return e.Err // without the address, which can hold a secret
		}
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("answered %s", resp.Status)
	}
	return nil
}
