package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"unicode"
)

// Details stay outside the MP4. Titles never change the validated file name.
type clipInfo struct {
	Game, Title string
	Seconds     int
	Favorite    bool
}

// Owned by the recorder process, shared by the event loop and the save worker.
type clipIndex struct {
	sync.Mutex
	path   string
	clips  map[string]clipInfo
	loaded bool
}

func (x *clipIndex) load() error {
	if x.loaded {
		return nil
	}
	clips := map[string]clipInfo{}
	b, err := os.ReadFile(x.path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && (json.Unmarshal(b, &clips) != nil || clips == nil) {
		// Never overwrite: the file may still list favorites.
		return fmt.Errorf("The clip details file is damaged. Move clips.json out of the app folder to start again.")
	}
	x.clips, x.loaded = clips, true
	return nil
}
func (x *clipIndex) all() map[string]clipInfo {
	x.Lock()
	defer x.Unlock()
	out := map[string]clipInfo{}
	if x.load() == nil {
		for k, v := range x.clips {
			out[k] = v
		}
	}
	return out
}

// An unreadable index protects everything from automatic cleanup.
func (x *clipIndex) protected(name string) bool {
	x.Lock()
	defer x.Unlock()
	return x.load() != nil || x.clips[name].Favorite
}
func (x *clipIndex) update(name string, edit func(*clipInfo)) error {
	x.Lock()
	defer x.Unlock()
	if err := x.load(); err != nil {
		return err
	}
	before, had := x.clips[name]
	next := before
	edit(&next)
	if next == before {
		return nil
	}
	x.clips[name] = next
	data, err := json.Marshal(x.clips)
	if err == nil {
		err = os.WriteFile(x.path+".tmp", data, 0600)
	}
	if err == nil {
		err = os.Rename(x.path+".tmp", x.path)
	}
	if err != nil {
		if had {
			x.clips[name] = before
		} else {
			delete(x.clips, name)
		}
	}
	return err
}

func cleanTitle(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
	if r := []rune(s); len(r) > 80 {
		s = strings.TrimSpace(string(r[:80]))
	}
	return s
}

var trimSuffix = regexp.MustCompile(`(-trim-[0-9]+)+\.mp4$`)

// A trimmed copy without its own details shows its source's game and title.
func clipDetails(all map[string]clipInfo, name string) clipInfo {
	if v, ok := all[name]; ok && v.Game != "" {
		return v
	}
	own := all[name]
	if source := trimSuffix.ReplaceAllString(name, ".mp4"); source != name {
		own.Game = all[source].Game
		if own.Title == "" {
			own.Title = all[source].Title
		}
	}
	return own
}

const allClips, favoriteClips = "All Clips", "Favorites"

func clipMatches(v clipInfo, filter string) bool {
	switch filter {
	case "", allClips:
		return true
	case favoriteClips:
		return v.Favorite
	}
	return v.Game == filter
}

var knownGames = map[string]string{
	"valorant":          "VALORANT",
	"cs2":               "Counter-Strike 2",
	"r5apex":            "Apex Legends",
	"fortniteclient":    "Fortnite",
	"rocketleague":      "Rocket League",
	"league of legends": "League of Legends",
	"gta5":              "GTA V",
	"robloxplayerbeta":  "Roblox",
	"overwatch":         "Overwatch",
	"minecraft.windows": "Minecraft",
}

// gameLabel turns a normalized executable path into a short display name.
func gameLabel(path string) string {
	name := path[strings.LastIndexAny(path, `\/`)+1:]
	name = strings.TrimSuffix(strings.ToLower(name), ".exe")
	name = strings.TrimSuffix(name, "-win64-shipping")
	if known := knownGames[name]; known != "" {
		return known
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == ' ' })
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// Apps that are never a sensible one-click choice. The shortcut still allows them.
var notGames = map[string]bool{}

func init() {
	for _, n := range strings.Fields("explorer replay150 replay150-benchmark applicationframehost textinputhost systemsettings taskmgr searchhost shellexperiencehost startmenuexperiencehost lockapp cmd powershell pwsh windowsterminal conhost notepad code devenv chrome msedge firefox opera opera_gx brave vivaldi discord telegram whatsapp slack teams ms-teams zoom skype spotify obs64 steam steamwebhelper epicgameslauncher battle.net riotclientux riotclientservices eadesktop upc galaxyclient leagueclientux nvcontainer radeonsoftware") {
		notGames[n+".exe"] = true
	}
}

func pickable(path string) bool {
	name := path[strings.LastIndexAny(path, `\/`)+1:]
	return strings.HasSuffix(name, ".exe") && !notGames[name]
}
