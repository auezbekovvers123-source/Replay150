package main

import (
	"encoding/json"
	"github.com/getlantern/systray"
	"io"
	"os"
	"time"
)

func cleanUpdates() {
	files, _ := os.ReadDir(join(home, "UpdateCache"))
	for _, f := range files {
		if !f.IsDir() && updateFile.MatchString(f.Name()) {
			os.Remove(join(home, "UpdateCache", f.Name()))
		}
	}
}

func checkUpdates(manual bool, item *systray.MenuItem, ready chan<- string) {
	if manual {
		item.Disable()
		item.SetTitle("Checking GitHub...")
		defer func() { item.SetTitle("Check for updates..."); item.Enable() }()
	}
	body, err := fetch("https://api.github.com/repos/"+repository+"/releases?per_page=30", 15*time.Second)
	var releases []releaseInfo
	if err == nil {
		defer body.Close()
		err = json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&releases)
	}
	if err != nil {
		if manual {
			ask("Could not check GitHub for updates. "+err.Error(), 16)
		}
		return
	}
	best := releaseInfo{Tag: currentVersion}
	for _, r := range releases {
		if !r.Draft && later(r.Tag, best.Tag) {
			best = r
		}
	}
	if best.Tag == currentVersion {
		if manual {
			ask("Replay150 "+currentVersion+" is up to date.", 64)
		}
		return
	}
	if !manual {
		systray.Notify("Replay150 "+best.Tag+" available", "Choose Check for updates in the tray to install.", true)
		return
	}
	if !ask("Download Replay150 "+best.Tag+" from GitHub? You can keep playing during the download.", 36) {
		return
	}
	item.SetTitle("Downloading " + best.Tag + "...")
	path, err := download(best, join(home, "UpdateCache"))
	if err != nil {
		ask(err.Error(), 16)
		return
	}
	if !ask("Install "+best.Tag+" and restart Replay150 now?\n\nUnsaved replay history will be cleared. Settings, saved clips and sign-in preferences stay unchanged.", 0x124) {
		os.Remove(path)
		return
	}
	ready <- path
}
