package main

import (
	"encoding/json"
	"github.com/getlantern/systray"
	"net/http"
	"time"
)

// Check stable releases only. No remote code is run or downloaded.
func checkUpdates() {
	client := http.Client{Timeout: 10 * time.Second}
	r, e := client.Get("https://api.github.com/repos/auezbekovvers123-source/Replay150/releases/latest")
	if e != nil {
		return
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if json.NewDecoder(r.Body).Decode(&release) == nil && newer(release.Tag) {
		systray.Notify("Replay150 update available", "Visit the project's GitHub releases page to review the new version.", true)
	}
}
