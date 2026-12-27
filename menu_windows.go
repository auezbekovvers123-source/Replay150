package main

import (
	"fmt"
	"github.com/getlantern/systray"
)

type edit func(*settings)

func optionName(i, n int) string {
	switch i {
	case 0:
		if n == 0 {
			return "Source"
		}
	case 3:
		return fmt.Sprintf("%d:%02d", n/60, n%60)
	case 4:
		if n == 0 {
			return "Off"
		}
	case 6:
		return encoderNames[n]
	case 5:
		if n == 0 {
			return "Hidden"
		}
		return "Visible"
	}
	return fmt.Sprintf([]string{"%dp", "%d FPS", "%d Mbps", "", "%d kbps"}[i], n)
}
func settingsMenu(cfg settings) (chan edit, func(settings)) {
	root := systray.AddMenuItem("Settings", "")
	events := make(chan edit, 8)
	var refresh []func(settings)
	bind := func(m *systray.MenuItem, fn edit) {
		go func() {
			for range m.ClickedCh {
				events <- fn
			}
		}()
	}
	for idx, values := range choices {
		i := idx
		title := []string{"Resolution", "Frame rate", "Video bitrate", "Replay length", "Desktop audio", "Mouse cursor", "Encoder"}[i]
		group := root.AddSubMenuItem(title, "")
		refresh = append(refresh, func(c settings) { group.SetTitle(title + "    " + optionName(i, *c.fields()[i])) })
		for _, value := range values {
			n := value
			m := group.AddSubMenuItemCheckbox(optionName(i, n), "", *cfg.fields()[i] == n)
			bind(m, func(c *settings) { *c.fields()[i] = n })
			refresh = append(refresh, func(c settings) {
				if *c.fields()[i] == n {
					m.Check()
				} else {
					m.Uncheck()
				}
			})
		}
	}
	estimate := root.AddSubMenuItem("Estimated clip size", "")
	estimate.Disable()
	reset := root.AddSubMenuItem("Restore defaults", "")
	go func() {
		for range reset.ClickedCh {
			if ask("Restore recording defaults?\n\nThis enables desktop audio, including calls and notifications, and turns off the microphone. It also resets shortcuts, quality and the clips folder. Your encoder and saved clips stay unchanged.", 0x124) {
				events <- func(c *settings) { encoder := c.Encoder; *c = defaults; c.Encoder = encoder }
			}
		}
	}()
	update := func(c settings) {
		for _, fn := range refresh {
			fn(c)
		}
		estimate.SetTitle(fmt.Sprintf("Full clip about %.0f MB", float64(c.bytesPerSecond()*c.Seconds)/1e6))
	}
	update(cfg)
	return events, update
}
