package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type panelRequest struct {
	ProfileBase, ProfileNext videoProfile
	Action, Name             string
	Base, Next               settings
	Start, End               float64
	Clip                     clipInfo
	reply                    chan panelState
}
type panelState struct {
	Profiles                                   profileMap
	Effective                                  settings
	EffectiveFPS                               int
	Levels                                     string
	Testing                                    bool
	Config                                     settings
	Status, Last, Game, Error, Folder, Encoder string
	Games                                      []string
	PID, CapturePID, Seconds, Bytes, Pending   int
	Paused, Startup                            bool
	Clips                                      map[string]clipInfo `json:",omitempty"` // Sent only on request.
	Check                                      *checkReport        `json:",omitempty"`
	Update                                     updateState
	Resume                                     string `json:",omitempty"` // Where Studio was before an update.
	Grab                                       string `json:",omitempty"` // How whole-screen capture is doing.
	Stretched                                  bool   // The game's screen is stretched now.
}

var desktopRequests = make(chan panelRequest)

func servePanel(in io.Reader, out io.Writer, requests chan<- panelRequest, closed <-chan struct{}) {
	d := json.NewDecoder(in)
	e := json.NewEncoder(out)
	for {
		var q panelRequest
		if d.Decode(&q) != nil {
			return
		}
		q.reply = make(chan panelState, 1)
		select {
		case requests <- q:
		case <-closed:
			return
		}
		select {
		case state := <-q.reply:
			if e.Encode(state) != nil {
				return
			}
		case <-closed:
			return
		}
	}
}

func (q panelRequest) apply(current settings, save func(settings) error) error {
	c := q.Next
	if !c.valid() || c.Mic == 1 && c.AudioKbps == 0 {
		return fmt.Errorf("Choose a valid recording profile. Microphone capture requires audio.")
	}
	if c.Folder != "" && (!filepath.IsAbs(c.Folder) || strings.HasPrefix(c.Folder, "\u005c\u005c") || strings.HasPrefix(c.Folder, "//")) {
		return fmt.Errorf("Choose an absolute local folder path.")
	}
	return (request{base: q.Base, cfg: c}).commit(current, save)
}

func panelClip(dir, name string) (string, error) {
	if !clipName.MatchString(name) {
		return "", fmt.Errorf("Select a replay.")
	}
	path := filepath.Join(dir, name)
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("This clip was moved or deleted. Open Clips again to update the list.")
	}
	return path, nil
}
func (q panelRequest) trim(dir string) error {
	path, e := panelClip(dir, q.Name)
	if e != nil {
		return e
	}
	if math.IsNaN(q.Start+q.End) || q.Start < 0 || q.End <= q.Start || q.End > 310 {
		return fmt.Errorf("Enter start and end times in seconds.")
	}
	select {
	case trimBusy <- true:
		defer func() { <-trimBusy }()
	default:
		return fmt.Errorf("Another trim or update is in progress.")
	}
	out := strings.TrimSuffix(path, ".mp4") + fmt.Sprintf("-trim-%d.mp4", time.Now().UnixMilli())
	return trimMP4(path, out, q.Start, q.End, remuxCommand)
}

func nativeFields(c *settings) []*int {
	return append(c.fields(), &c.Codec, &c.Source, &c.Mic, &c.BufferMB, &c.Notice, &c.SaveKey, &c.GameKey, &c.Adaptive, &c.SaveSound, &c.Shape, &c.Grab)
}
func nativeChoices(i int) []int {
	if i < len(choices) {
		return choices[i]
	}
	switch i {
	case 7, 8, 9, 14, 17:
		return []int{0, 1}
	case 15:
		return []int{0, 1, 2, 3, 4}
	case 10:
		return []int{0, 128, 256, 512, 1024}
	case 11:
		return []int{0, 1, 2}
	case 16:
		return []int{autoShape, 0, 1, 2}
	case 12, 13:
		return []int{1, 2, 3, 5, 6, 7, 8, 9, 10, 11, 12}
	}
	return nil
}
func nativeOption(i, v int) string {
	switch i {
	case 7:
		return []string{"H.264", "HEVC (H.265)"}[v]
	case 8:
		return []string{"Desktop", "Game only (beta)"}[v]
	case 9:
		return []string{"Off", "Separate track"}[v]
	case 10:
		if v == 0 {
			return "Automatic"
		}
		return fmt.Sprintf("%d MB", v)
	case 11:
		return []string{"Off", "Windows default", "Silent"}[v]
	case 12:
		return fmt.Sprintf("Alt + F%d", v)
	case 14:
		return []string{"Off (fixed FPS)", "On (adaptive FPS)"}[v]
	case 15:
		return soundNames[v]
	case 16:
		return []string{"Original", "Stretch to 16:9", "Stretch to 16:10", "Automatic"}[v]
	case 17:
		return []string{"Game window", "Whole screen (beta)"}[v]
	case 13:
		return fmt.Sprintf("Ctrl + Alt + F%d", v)
	}
	return optionName(i, v)
}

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

var qualityPresets = []struct {
	name, hint string
	values     [3]int // Resolution, frame rate and bitrate.
}{
	{"Performance", "720p, 30 FPS, 4 Mbps. Smallest files and least recording work.", [3]int{720, 30, 4}},
	{"Balanced", "720p, 60 FPS, 8 Mbps. Smooth motion with moderate files.", [3]int{720, 60, 8}},
	{"Quality", "1080p, 60 FPS, 12 Mbps. Sharpest preset and the most GPU work.", [3]int{1080, 60, 12}},
}
