package main

import (
	"os"
	"strings"
	"time"

	"github.com/getlantern/systray"
)

func cleanUpdates() {
	files, _ := os.ReadDir(join(home, "UpdateCache"))
	for _, f := range files {
		if !f.IsDir() && updateFile.MatchString(f.Name()) {
			os.Remove(join(home, "UpdateCache", f.Name()))
		}
	}
}

// checkUpdates runs in the background. Only the daily check needs a notification,
// because Studio shows the answer to everything else.
func checkUpdates(u *updater, asked bool) {
	if !u.begin("checking", asked) {
		return
	}
	if tag := u.check(); tag != "" && !asked {
		systray.Notify("PlayItBack "+strings.TrimPrefix(tag, "v")+" is available", "Open Studio to install it.", true)
	}
}

// Studio reopens after an update on the page it was closed on.
func rememberPlace(place string) { os.WriteFile(join(home, "reopen.txt"), []byte(place), 0600) }
func takePlace() string {
	path := join(home, "reopen.txt")
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	b, _ := os.ReadFile(path)
	os.Remove(path)
	if time.Since(info.ModTime()) > 10*time.Minute || len(b) > 100 {
		return "" // From an update that never finished.
	}
	return string(b)
}
