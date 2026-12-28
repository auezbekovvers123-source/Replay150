package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The tray label packs every detail into one line. Studio shows the details in
// their own rows, so its headline only says what is happening.
func statusLine(label string) string {
	parts := strings.Split(label, " | ")
	head := parts[0]
	switch head {
	case "":
		return "Starting recorder…"
	case "Game + audio", "Game only":
		head = map[string]string{"Game + audio": "Recording game and sound", "Game only": "Recording game"}[head]
		for _, p := range parts[1:] {
			if strings.HasPrefix(p, "Adaptive ") || p == "Battery saver" {
				head += "  ·  " + p
			}
		}
		return head
	case "Game unfocused":
		head = "Game in the background"
	}
	if head == "Capture stopped" || head == "Capture failed" {
		// The reason comes from the recorder. The full text is in capture.log.
		return strings.Join(parts, ". ")
	}
	if len(parts) > 1 && parts[1] != "" {
		head += ". " + strings.ToUpper(parts[1][:1]) + parts[1][1:]
	}
	return head
}

var savedName = regexp.MustCompile(`^Saved (\d{4}-\d\d-\d\d \d\d-\d\d)-\d\d\.\d{3}( test)?\.mp4 in (\d+) ms$`)

func saveLine(last string) string {
	m := savedName.FindStringSubmatch(last)
	if m == nil {
		return last
	}
	at, err := time.Parse("2006-01-02 15-04", m[1])
	if err != nil {
		return last
	}
	prefix := "Saved"
	if m[2] != "" {
		prefix = "Test clip saved"
	}
	ms, _ := strconv.Atoi(m[3])
	return fmt.Sprintf("%s %s in %.1f s", prefix, at.Format("2 Jan at 15:04"), float64(ms)/1000)
}

// fitScale lowers the window's scale until it fits a work area with its title bar.
func fitScale(dpi, width, height int) int {
	return max(min(dpi, (width-16)*96/900, (height-40)*96/600), 72)
}

// audioLine tidies the level text: "Peak   ·   Playback -12 dB".
func audioLine(levels string) string {
	head, rest, ok := strings.Cut(levels, "   ·   ")
	if !ok {
		return levels
	}
	if head == "Last peak" {
		return "Last heard: " + rest
	}
	return rest
}
