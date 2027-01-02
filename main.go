package main

import (
	_ "embed"
	"errors"
	"fmt"
	"github.com/getlantern/systray"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var join = filepath.Join
var home = join(os.Getenv("LOCALAPPDATA"), "Replay150")
var installed = join(home, "Replay150.exe")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var user = syscall.NewLazyDLL("user32.dll")

func ask(s string, flags uintptr) bool {
	r, _, _ := user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(s))), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("PlayItBack"))), flags)
	return r == 6
}
func exists(p string) bool { _, e := os.Stat(p); return e == nil }
func check(e error) {
	if e != nil {
		ask(e.Error(), 16)
		os.Exit(1)
	}
}
func cmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(join(os.Getenv("SystemRoot"), "System32", name+".exe"), args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}

const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func startup(on bool) error {
	if on {
		return cmd("reg", "add", key, "/v", "Replay150", "/d", `"`+installed+`"`, "/f").Run()
	}
	return cmd("reg", "delete", key, "/v", "Replay150", "/f").Run()
}

//go:embed live.ico
var live []byte

//go:embed idle.ico
var idle []byte
var engine = join(home, "ffmpeg.exe")
var clips = join(os.Getenv("USERPROFILE"), "Videos", "Replay150")
var hot = make(chan bool, 4)

func requestSave() {
	select {
	case hot <- true:
	default:
		systray.Notify("Replay queue full", "Wait for a save to finish and try again.", false)
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--native-studio" {
		nativeStudio()
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--screen" {
		answerScreen(os.Args[2])
		return
	}
	if len(os.Args) > 1 && strings.HasPrefix(os.Args[1], "--benchmark") {
		labMain(os.Args[1:])
		return
	}
	mutex, _, e := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Local\\Replay150Solo"))))
	if mutex == 0 {
		check(fmt.Errorf("Cannot check for another recorder: %v", e))
		return
	}
	defer syscall.CloseHandle(syscall.Handle(mutex))
	if e == syscall.Errno(183) {
		wakePanel()
		return
	}
	exe, err := os.Executable()
	check(err)
	if exe != installed {
		if !ask("Install PlayItBack and start automatically at every sign-in?\n\nIn each game press Ctrl+Alt+F9 once to remember its executable. On battery or AC, focused games are buffered in RAM. Defaults include all desktop sound, calls included, mic off and Alt+F10 to save. Updates keep existing settings.\n\nRadeon users should select Settings > Encoder > AMD Radeon (AMF) in the tray.", 36) {
			return
		}
		check(os.MkdirAll(home, 0755))
		for _, file := range []string{"ffmpeg.exe", "Replay150.exe"} {
			src := join(filepath.Dir(exe), file)
			if file == "Replay150.exe" {
				src = exe
			}
			data, err := os.ReadFile(src)
			check(err)
			check(os.WriteFile(join(home, file), data, 0755))
		}
		check(startup(true))
	}
	check(os.MkdirAll(clips, 0755))
	keepCrash(join(home, "recorder-crash.txt"))
	writeLog("PlayItBack %s started", currentVersion)

	systray.Run(ready, func() {})
}

func windowSize(hwnd uintptr) (size [2]int32) {
	var rect [4]int32
	if ok, _, _ := user.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&rect[0]))); ok != 0 {
		size = [2]int32{rect[2] - rect[0], rect[3] - rect[1]}
	}
	return
}

// capturedHeight is in real pixels. GetWindowRect can report scaled ones.
func capturedHeight(hwnd uintptr) int {
	var r [4]int32
	p := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
	if p.Find() == nil {
		if hr, _, _ := p.Call(hwnd, 9, uintptr(unsafe.Pointer(&r)), 16); int32(hr) >= 0 && r[3]-r[1] >= 240 {
			return int(r[3]-r[1]) / 2 * 2
		}
	}
	if h := int(windowSize(hwnd)[1]); h >= 240 {
		return h / 2 * 2
	}
	return 1080
}

var powerStatus = kernel.NewProc("GetSystemPowerStatus")
var monitorWindow = user.NewProc("MonitorFromWindow")

func battery(previous bool) bool {
	var status [12]byte
	ok, _, _ := powerStatus.Call(uintptr(unsafe.Pointer(&status[0])))
	if ok == 0 || status[0] > 1 {
		return previous
	}
	return status[0] == 0
}
func displayFor(h uintptr) uintptr {
	display, _, _ := monitorWindow.Call(h, 2)
	return display
}

type session struct {
	display uintptr
	ceiling int

	fps        int
	changeRate bool
	meter      peakMeter
	dimensions [2]int32
	encoder    int
	*ring
	game                string
	baseline            int64
	probe               chan error
	verified, probing   bool
	checkAfter          time.Time
	c                   *exec.Cmd
	done                chan bool
	eased               chan error // Set when the graphics priority was asked for.
	muted               chan bool
	quiet               bool
	health              chan string
	nextScan, rateStart time.Time
	rateCount           int64
	warning             string
	lag                 bool
	lastSample          string
	staticSamples       int
	clean               int // Consecutive healthy checks.
	lastScan            time.Time
	said                tail // What FFmpeg printed.
	reasonLock          sync.Mutex
	reason              string
	begun               time.Time
	screen              [2]int // Shape of the stretched screen this was started for.
	desk                desk
}

// end records why this capture stopped. The first reason is the real one.
func (s *session) end(reason string) {
	s.reasonLock.Lock()
	if s.reason == "" {
		s.reason = reason
	}
	s.reasonLock.Unlock()
}
func (s *session) kill(reason string) {
	s.end(reason)
	if s.c != nil && s.c.Process != nil {
		s.c.Process.Kill()
	}
}
func (s *session) ended() string {
	s.reasonLock.Lock()
	defer s.reasonLock.Unlock()
	return s.reason
}

func begin(hwnd uintptr, cfg settings, game string, history *ring) *session {
	s := &session{done: make(chan bool), muted: make(chan bool, 2), begun: time.Now()}
	s.game, s.screen, s.desk = game, cfg.screen, cfg.desk
	s.display = displayFor(hwnd)
	s.ceiling = cfg.FPS
	s.encoder = cfg.Encoder
	if cfg.Height == 0 {
		s.dimensions = windowSize(hwnd)
		if cfg.stretch()[0] != 0 && !cfg.desk.on {
			cfg.Height = capturedHeight(hwnd)
		}
	}
	s.health = make(chan string, 1)
	s.nextScan = time.Now().Add(25 * time.Second)
	s.probe = make(chan error, 1)
	if history == nil {
		history = &ring{limit: cfg.BufferMB * 1000000, seconds: cfg.Seconds, chunkBytes: cfg.bytesPerSecond() * 9 / 8}
	}
	s.ring = history
	history.rate.slow, history.rate.steady = 0, 0
	cfg.FPS = history.rate.fps(cfg)
	s.fps = cfg.FPS
	_, _, s.baseline, _ = history.stats()

	// Audio and video both count from this moment.
	start, origin := time.Now(), qpcNow()
	c := exec.Command(engine, history.captureArgs(cfg, hwnd, start)...)
	c.Dir = home
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	s.c = c
	c.Stderr = &s.said
	var in io.WriteCloser
	var e error
	if cfg.AudioKbps > 0 {
		in, e = c.StdinPipe()
		check(e)
	}
	out, e := c.StdoutPipe()
	check(e)
	if e = c.Start(); e != nil {
		s.end("FFmpeg did not start: " + e.Error())
		if in != nil {
			in.Close()
		}
		out.Close()
		close(s.done)
		return s
	}
	if handle, err := syscall.OpenProcess(0x200, false, uint32(c.Process.Pid)); err == nil {
		kernel.NewProc("SetPriorityClass").Call(uintptr(handle), 0x4000)
		syscall.CloseHandle(handle)
	}
	if cfg.gentle {
		s.eased = make(chan error, 1)
		go func() {
			err := ease(c.Process.Pid)
			if err != nil {
				writeLog("graphics priority: %v", err)
			}
			s.eased <- err
		}()
	}
	if in != nil {
		go func() {
			// A lost PCM clock must not leave a live stream with an ended audio track.
			if err := feedAudio(in, s.muted, hwnd, cfg, &s.meter, start, origin); err != nil {
				s.kill(err.Error())
			}
		}()
	}
	go func() {
		err := s.read(out)
		if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
			// FFmpeg ended by itself, so its exit code says more.
			if err = c.Wait(); err != nil {
				s.end("FFmpeg ended: " + err.Error())
			} else {
				s.end("FFmpeg ended by itself")
			}
		} else {
			s.kill("unreadable video from FFmpeg: " + err.Error())
			c.Wait()
		}
		close(s.done)
	}()
	return s
}
func ready() {
	listenPanel()
	var window panelHost
	defer window.close()
	systray.SetIcon(idle)
	state := systray.AddMenuItem("Starting capture...", "")
	state.Disable()
	last := systray.AddMenuItem("No clips saved this session", "")
	last.Disable()
	lastText := "No clips saved this session"
	setLast := func(text string) { lastText = text; last.SetTitle(text) }
	var lastGame, lastProblem string
	var started time.Time
	native := systray.AddMenuItem("Open PlayItBack", "")
	save := systray.AddMenuItem("Save replay     Alt+F10", "")
	folder := systray.AddMenuItem("Open clips", "")
	pause := systray.AddMenuItem("Pause and clear buffer", "")
	settingsPath := join(home, "settings.json")
	cfg := loadSettings(settingsPath)
	go keys(cfg)
	cleanUpdates()
	updateItem := systray.AddMenuItem("Check for updates...", "")
	updates := &updater{dir: join(home, "UpdateCache")}
	place := takePlace()
	if place != "" {
		signalPanel()
	}
	if cfg.Updates {
		go checkUpdates(updates, false)
	}
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	saveTitle := func() string { return fmt.Sprintf("Save replay     Alt+F%d", cfg.SaveKey) }
	save.SetTitle(saveTitle())
	changes, updateMenu := settingsMenu(cfg)
	encoders := encoderPlan(cfg)
	index := 0
	var retry time.Time
	var attempts int
	auto := cmd("reg", "query", key, "/v", "Replay150").Run() == nil
	toggle := systray.AddMenuItemCheckbox("Start at sign-in", "", auto)
	logs := systray.AddMenuItem("Open app folder and log", "")

	games := loadGames()
	library := &clipIndex{path: join(home, "clips.json")}
	profilePath := join(home, "profiles.json")
	profiles := readProfiles(profilePath, games)
	var plannedGame string
	forgetProfile := func(name string) {
		if p, ok := profiles[name]; ok {
			var err error
			profiles, err = profiles.change(profilePath, name, p, videoProfile{})
			if err != nil {
				systray.Notify("Profile not removed", "Could not update profiles.json. Check the app folder.", false)
			}
		}
		if plannedGame == name {
			plannedGame = ""
		}
	}
	forget := systray.AddMenuItem("Forget all games", "")
	forgetAll := make(chan bool, 1)
	quit := systray.AddMenuItem("Quit PlayItBack", "")
	var s *session
	var target, failed uintptr
	var recent *session
	var expires time.Time
	paused := false
	previous, shown := "", ""
	show := func(label string) { // Every change goes through Windows' taskbar, so only when it says something new.
		if label != shown {
			shown = label
			state.SetTitle(label)
			systray.SetTooltip("PlayItBack | " + label)
		}
	}
	stop := func() {
		if s != nil {
			s.kill("stopped by PlayItBack")
			<-s.done
			writeLog("capture stopped after %.1f s, %d s buffered", time.Since(s.begun).Seconds(), s.buffered())
			s = nil
		}
	}
	defer stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	pending := 0
	jobs := make(chan saveJob, 3)
	result := make(chan saveResult, 3)
	go saveWorker(jobs, result)
	defer close(jobs)
	var lastStamp time.Time
	var events []string
	// Shortcuts run over a fullscreen game, so report without taking focus.
	tell := func(title, text string, wav []byte) {
		signal(cfg, wav)
		if r := []rune(text); len(r) > 220 {
			text = string(r[:220]) + "…"
		}
		systray.Notify(title, text, cfg.SaveSound > 0)
	}
	addGame := func(path string) error {
		if games[path] {
			return nil
		}
		games[path] = true
		if err := saveGames(games); err != nil {
			delete(games, path)
			return err
		}
		setLast("Added " + gameLabel(path))
		return nil
	}
	removeGame := func(path string) error {
		if !games[path] {
			return nil
		}
		delete(games, path)
		if err := saveGames(games); err != nil {
			games[path] = true
			return err
		}
		forgetProfile(path)
		if recent != nil && recent.game == path {
			recent = nil
		}
		if s != nil && s.game == path {
			stop()
			target = 0
		}
		setLast("Removed " + gameLabel(path))
		return nil
	}
	var why string // The last capture failure.
	logEvent := func(event string) {
		writeLog("%s", event)
		if len(events) >= 40 {
			events = events[1:]
		}
		events = append(events, time.Now().UTC().Format(time.RFC3339)+" "+event)
	}
	var lastTick int64
	var unplugged bool
	cleanupEvents := make(chan string, 8)

	var test *clipTest
	var report *checkReport // The last recording check, until Studio has shown it.
	var checkedLoad checkLoad
	var checkedPace float64
	var checkedConfig settings
	reports := make(chan *checkReport, 1)
	endTest := func() {
		if test != nil && test.load != nil {
			checkedLoad = test.load()
		}
		test = nil
	}
	cancelTest := func(reason string) {
		if test != nil {
			endTest()
			report = nil
			setLast(reason)
		}
	}
	failTest := func(line checkLine) {
		endTest()
		report = &checkReport{Stage: "failed", Lines: []checkLine{line}}
		writeLog("recording check failed: %s", line.Title)
		tell("Recording check: "+line.Title, line.Text, failedTone())
	}
	// Set when a game is on a stretched screen. Reading it asks the display driver, which can
	// hold up a game, so only after the window or the display has changed and once more after.
	var screen [2]int
	var screenView view
	var screenRead time.Time
	var screenSure bool
	var unsettled int
	var look glance
	// Whole-screen capture, when chosen and possible.
	var grab, plannedGrab desk
	var grabNote string
	refused := map[string]refusal{} // After three its window is captured, until the game is opened again.
	var viewGame string             // The game that screenView was read for.
	var returning bool              // The game came back, rather than changed while recording.
	queue := func(a *session, sample bool) (saved string) {
		if pending >= cap(jobs) {
			tell("Replay queue full", "Three saves in progress. Try again shortly.", failedTone())
			setLast("Save skipped | queue full")
			return ""
		}
		stamp := time.Now().Truncate(time.Millisecond)
		if !stamp.After(lastStamp) {
			stamp = lastStamp.Add(time.Millisecond)
		}
		lastStamp = stamp
		name := stamp.Format("2006-01-02 15-04-05.000")
		length := a.buffered()
		want := min(testSeconds, cfg.Seconds)
		if sample && length > want {
			length = want
		}
		details := func(c *clipInfo) { c.Game, c.Seconds = gameLabel(a.game), length }
		tail := 0
		if sample {
			name += " test"
			tail = want
		}
		name += ".mp4"
		pending++
		dir, limit := clipFolder(cfg), cfg.StorageGB
		write := a.snapshotTail(join(dir, name), remuxCommand, tail)
		jobs <- saveJob{name, func() error {
			if err := write(); err != nil {
				return err
			}
			// Missing details only affect how the library labels this clip.
			library.update(name, details)
			if limit > 0 {
				removed, err := maintainClips(join(home, "managed-clips.json"), dir, name, int64(limit)*1000000000, func() bool {
					current := loadSettings(settingsPath)
					return current.StorageGB == limit && clipFolder(current) == dir
				}, library.protected)
				msg := ""
				if err != nil {
					msg = "Clip saved. Automatic cleanup could not finish."
				} else if removed > 0 {
					msg = fmt.Sprintf("Removed %d old managed clips", removed)
				}
				if msg != "" {
					select {
					case cleanupEvents <- msg:
					default:
					}
				}
			}
			return nil
		}}
		setLast(fmt.Sprintf("Saving %s  ·  %d pending", name, pending))
		save.SetTitle(fmt.Sprintf("Saving %d...", pending))
		return name
	}
	finish := func(res saveResult) {
		pending--
		if pending == 0 {
			save.SetTitle(saveTitle())
		} else {
			save.SetTitle(fmt.Sprintf("Saving %d clips...", pending))
		}
		if res.err != nil {
			setLast("Save failed. " + res.err.Error())
			logEvent("save failed")
			if report != nil && report.Clip == res.name {
				failTest(checkLine{checkBad, "The clip could not be saved", res.err.Error(), ""})
				return
			}
			tell("Replay not saved", res.err.Error(), failedTone())
			return
		}
		logEvent(fmt.Sprintf("save completed in %d ms", res.elapsed.Milliseconds()))
		setLast(fmt.Sprintf("Saved %s in %d ms", res.name, res.elapsed.Milliseconds()))
		if report != nil && report.Clip == res.name {
			go func(path string, c settings, load checkLoad, pace float64, stretched bool) {
				done := &checkReport{Stage: "done", Clip: res.name}
				found, err := inspect(path, healthCommand)
				if err != nil {
					done.Lines = []checkLine{{checkBad, "The clip cannot be read", err.Error(), encoderFix(c)}}
				} else {
					done.Lines = judge(found, c, load, pace, stretched)
				}
				reports <- done
			}(join(clipFolder(cfg), res.name), checkedConfig, checkedLoad, checkedPace, screen[0] != 0)
			return
		}
		signal(cfg, savedTone(cfg.SaveSound))
		if cfg.Notice != 0 {
			systray.Notify("Replay saved", res.name, cfg.Notice == 2 || cfg.SaveSound > 0)
		}
	}
	active := false
	setConfig := func(next settings) error {
		if cfg == next {
			return nil
		}
		if err := os.MkdirAll(clipFolder(next), 0755); err != nil {
			return err
		}
		rebind := next.SaveKey != cfg.SaveKey || next.GameKey != cfg.GameKey
		if rebind {
			if err := updateKeys(next); err != nil {
				return err
			}
		}
		if err := next.store(settingsPath); err != nil {
			if rebind {
				if rollback := updateKeys(cfg); rollback != nil {
					return fmt.Errorf("%v. Shortcut rollback failed: %v", err, rollback)
				}
			}
			return err
		}
		reset := cfg.recording() != next.recording()
		if next.Updates && !cfg.Updates {
			go checkUpdates(updates, false)
		}
		cfg = next
		save.SetTitle(saveTitle())
		updateMenu(cfg)
		if !reset {
			return nil
		}
		cancelTest("Test cancelled after recording settings changed")
		recent = nil
		clear(refused)
		screenView, grab, grabNote = view{}, desk{}, ""
		stop()
		plannedGame = ""
		encoders = encoderPlan(cfg)
		index = 0
		target = 0
		failed = 0
		attempts = 0
		lastProblem = ""
		return nil
	}
	togglePause := func() {
		paused = !paused
		if paused {
			cancelTest("Test cancelled while paused")
			lastProblem = ""
			stop()
			target = 0
			failed = 0
			recent = nil
			pause.SetTitle("Resume capture")

		} else {
			pause.SetTitle("Pause and clear buffer")
		}
	}
	changeStartup := func() error {
		if startup(!auto) != nil {
			return fmt.Errorf("Windows could not change startup.")
		}
		auto = !auto
		if auto {
			toggle.Check()
		} else {
			toggle.Uncheck()
		}
		return nil
	}
	sleeping := false
	var idleStatus string
	for {
		idleNow := paused || len(games) == 0
		if idleNow {
			if !sleeping {
				tick.Stop()
				sleeping = true
			}
			cancelTest("Test cancelled")
			if paused {
				previous = "Paused"
			} else {
				previous = fmt.Sprintf("Add a game with Ctrl+Alt+F%d", cfg.GameKey)
			}
			if idleStatus != previous {
				idleStatus = previous
				show(previous)
			}
			if active {
				systray.SetIcon(idle)
				active = false
			}
		} else if sleeping {
			idleStatus = ""
			tick.Reset(time.Second)
			sleeping = false
		}
		select {
		case msg := <-cleanupEvents:
			logEvent(msg)
			systray.Notify("PlayItBack storage", msg, true)
		case done := <-reports:
			report = done
			for _, l := range done.Lines {
				writeLog("recording check: %s. %s", l.Title, l.Text)
			}
			tell("Recording check: "+done.headline(), "Open Studio to see the result.", savedTone(max(cfg.SaveSound, 1)))
		case <-updateItem.ClickedCh:
			go checkUpdates(updates, true)
			signalPanel()
		case <-daily.C:
			if cfg.Updates {
				go checkUpdates(updates, false)
			}
		case <-native.ClickedCh:
			signalPanel()
		case <-showPanel:
			if err := window.open(); err != nil {
				go ask(err.Error(), 16)
			}
		case q := <-desktopRequests:
			var problem error
			switch q.Action {
			case "diagnostics":
				seconds, fps := 0, 0
				if s != nil {
					seconds = s.buffered()
					fps = s.fps
				}
				data, err := diagnostics(cfg, captureName(encoders[index]), fps, seconds, attempts, paused, active, events)
				if err == nil {
					err = os.WriteFile(join(home, "Replay150-diagnostics.json"), data, 0600)
				}
				problem = err
			case "apply":
				problem = q.apply(cfg, setConfig)
			case "save":
				requestSave()
			case "test":
				if paused || len(games) == 0 {
					problem = fmt.Errorf("Resume capture and register a game before testing.")
				} else if test == nil && (report == nil || report.Stage == "done" || report.Stage == "failed") {
					test = &clipTest{deadline: time.Now().Add(3 * time.Minute), length: min(testSeconds, cfg.Seconds)}
					report = &checkReport{Stage: "waiting", Of: test.length}
				}
			case "cancelTest":
				endTest()
				if report != nil && report.Stage != "reading" {
					report = nil
				}
			case "update":
				go checkUpdates(updates, true)
			case "updateSeen":
				updates.set(func(s *updateState) { s.Asked = false })
			case "download":
				if updates.begin("downloading", false) {
					go updates.get()
				}
			case "stopDownload":
				updates.stop()
			case "install":
				path, at := updates.path, updates.look()
				if at.Stage != "ready" {
					break
				}
				select {
				case trimBusy <- true:
				default:
					problem = fmt.Errorf("A trim is still running. Try again in a moment.")
				}
				if problem != nil {
					break
				}
				// Setup waits until this app has closed.
				if err := exec.Command(path, "/UPDATE").Start(); err != nil {
					<-trimBusy
					problem = fmt.Errorf("Setup could not start. %v", err)
					break
				}
				rememberPlace(q.Name)
				at.Stage = "installing"
				q.reply <- panelState{Config: cfg, Update: at}
				stop()
				for pending > 0 {
					finish(<-result)
				}
				window.close()
				systray.Quit()
				return
			case "benchmark":
				if q.Name != "game" && q.Name != "scene" && q.Name != "hook" {
					break
				}
				select {
				case trimBusy <- true:
				default:
					problem = fmt.Errorf("A trim is still running. Try again in a moment.")
				}
				if problem != nil {
					break
				}
				// It waits until this app has closed, and opens it again at the end.
				if err := exec.Command(installed, "--benchmark", q.Name).Start(); err != nil {
					<-trimBusy
					problem = fmt.Errorf("The benchmark could not start. %v", err)
					break
				}
				q.reply <- panelState{Config: cfg}
				stop()
				for pending > 0 {
					finish(<-result)
				}
				window.close()
				systray.Quit()
				return
			case "pause":
				togglePause()
			case "startup":
				problem = changeStartup()
			case "profile":
				if !games[q.Name] || q.Base != cfg {
					problem = fmt.Errorf("Game or settings changed. Reload Games.")
					break
				}
				before := profiles.effective(q.Name, cfg)
				profiles, problem = profiles.change(profilePath, q.Name, q.ProfileBase, q.ProfileNext)
				if problem == nil && profiles.effective(q.Name, cfg) != before {
					if recent != nil && recent.game == q.Name {
						recent = nil
					}
					if s != nil && s.game == q.Name {
						cancelTest("Test cancelled after profile change")
						stop()
						target = 0
					}
					if plannedGame == q.Name {
						plannedGame, viewGame = "", ""
						failed = 0
						attempts = 0
					}
				}
			case "clip":
				if _, err := panelClip(clipFolder(cfg), q.Name); err != nil {
					problem = err
				} else {
					problem = library.update(q.Name, func(c *clipInfo) { c.Title, c.Favorite = cleanTitle(q.Clip.Title), q.Clip.Favorite })
				}
			case "remove":
				problem = removeGame(q.Name)
			case "add":
				if info, err := os.Stat(q.Name); err != nil || !info.Mode().IsRegular() || !filepath.IsAbs(q.Name) || filepath.Ext(q.Name) != ".exe" || q.Name != strings.ToLower(q.Name) {
					problem = fmt.Errorf("That app is no longer available. Pick it again.")
				} else {
					problem = addGame(q.Name)
				}
			case "trim":
				if q.Base.Folder != cfg.Folder {
					problem = fmt.Errorf("The clips folder changed. Open Clips again.")
				} else {
					go func(q panelRequest, dir string) {
						var result panelState
						if err := q.trim(dir); err != nil {
							result.Error = err.Error()
						}
						q.reply <- result
					}(q, clipFolder(cfg))
					continue
				}
			}
			result := panelState{Config: cfg, Status: previous, Last: lastText, Game: lastGame, Encoder: captureName(encoders[index]), Pending: pending, Startup: auto, Paused: paused, Folder: clipFolder(cfg), PID: os.Getpid()}
			// The label is rebuilt on the next tick. Do not show the old one after a change.
			if paused {
				result.Status = "Paused"
			} else if previous == "Paused" {
				result.Status = "Resuming…"
			}
			result.Profiles = profiles
			if q.Action == "clip" || q.Action == "clips" {
				result.Clips = library.all()
			}
			result.Effective = cfg
			result.Testing = test != nil
			result.Check, result.Update, result.Stretched = report, updates.look(), screen[0] != 0
			result.Grab = grabNote
			if s != nil && s.desk.on {
				result.Grab = "Recording the whole screen now"
			}
			if result.Resume = place; place != "" {
				place = "" // Told once.
			}
			result.Levels = "Audio off"
			if cfg.AudioKbps > 0 {
				result.Levels = "Audio peaks available after capture starts"
			}
			if problem != nil {
				result.Error = problem.Error()
			}
			for name, enabled := range games {
				if enabled {
					result.Games = append(result.Games, name)
				}
			}
			a := s
			if a == nil {
				a = recent
			}
			if a != nil {
				result.Seconds, result.Bytes, _, _ = a.stats()
				result.Effective = profiles.effective(a.game, cfg)
				result.Encoder = captureName(a.encoder)
				result.EffectiveFPS = a.fps
				if cfg.AudioKbps > 0 {
					prefix := "Peak   ·   "
					if s == nil {
						prefix = "Last peak   ·   "
					}
					result.Levels = prefix + a.meter.label(cfg.Mic == 1)
				}
			}
			if s != nil && s.c.Process != nil {
				result.CapturePID = s.c.Process.Pid
			}
			q.reply <- result
		case change := <-changes:
			next := cfg
			change(&next)
			if next.AudioKbps == 0 {
				next.Mic = 0
			}
			if err := setConfig(next); err != nil {
				go ask(err.Error(), 16)
			}
		case <-tick.C:
			label := fmt.Sprintf("Add a game with Ctrl+Alt+F%d", cfg.GameKey)
			if len(games) > 0 {
				label = "Return to a remembered game"
			}
			var h uintptr
			var game string
			switch {
			case paused:
				label = "Paused"
			default:
				if len(games) > 0 {
					win, path := current()
					if games[path] {
						h = win
						game = path
						lastGame = filepath.Base(path)
						look.back()
					} else if look.away(s != nil && !s.desk.on, s != nil && onScreen(target)) {
						h, game = target, s.game
					}
				}
			}
			now := time.Now().Unix()
			resumed := lastTick != 0 && now-lastTick > 8
			lastTick = now
			if h != 0 && cfg.BatterySaver {
				unplugged = battery(unplugged)
			}
			selected := profiles.effective(game, cfg)
			effective := selected
			effective.FPS = batteryFPS(selected.FPS, cfg.BatterySaver, unplugged)
			if h != 0 {
				if r := refused[game]; r.pid != 0 && r.pid != processOf(h) { // Opened again, so it gets another chance.
					delete(refused, game)
					viewGame = ""
				}
				if now := viewOf(h); now != screenView || game != viewGame || !screenSure && time.Since(screenRead) > 3*time.Second {
					screenSure = now == screenView
					screen, screenView, viewGame, screenRead = screenStretch(h), now, game, time.Now()
					grab, grabNote = desk{}, ""
					if selected.Grab == 1 {
						grab, grabNote = findDesk(h)
					}
				}
				if grab.on && refused[game].count >= 3 {
					grab, grabNote = desk{}, "Windows refused the whole screen for this game, so its window is recorded"
				}
				if game != plannedGame || grab != plannedGrab {
					encoders = encoderPlan(selected)
					if grab.on {
						if own := deskEncoders(encoders, grab.vendor); len(own) > 0 {
							encoders = own
						} else {
							grab, grabNote = desk{}, "The screen is connected to another graphics card than the encoder"
						}
					}
					index = 0
					plannedGame, plannedGrab = game, grab
				}
				effective.desk = grab
			}
			if selected.Shape == autoShape {
				effective.screen = screen
			}
			var leaving *ring
			restart := s != nil && h != 0 && (resumed || s.screen != effective.screen || s.desk != effective.desk || s.ceiling != effective.FPS || displayFor(h) != s.display)
			if restart {
				logEvent("capture restarted after timing, display or power change")
				cancelTest("Test cancelled after capture change")
			}
			if restart || h != target || (s != nil && (game != s.game || selected.Height == 0 && windowSize(h) != s.dimensions)) {
				attempts = 0
				if s != nil && s.desk.on && h != target { // The newest seconds can show what came after the game.
					leaving = s.ring
				}
				if s != nil {
					if s.buffered() > 0 && (recent == nil || s.verified) {
						recent = s
						expires = time.Now().Add(30 * time.Second)
						lastProblem = ""
					} else {
						lastProblem = "No video received from " + lastGame
					}
				}
				stop()
				if leaving != nil {
					leaving.forget(2)
				}
				returning = h != target
				target = h
				failed = 0
			}
			if recent != nil && time.Now().After(expires) {
				recent = nil

			}
			if failed != 0 && time.Now().After(retry) {
				failed = 0
			}
			// A returning game often switches the screen a moment after its window appears.
			// A change while recording only gets a moment to finish.
			settle := 1
			if returning {
				settle = 3
			}
			if h != 0 && s == nil && recent != nil && recent.game == game && (recent.screen != effective.screen || recent.desk != effective.desk) && unsettled < settle {
				unsettled++
				screenView = view{}
				continue
			}
			unsettled = 0
			if h != 0 && s == nil && failed != h {
				started = time.Now()
				var history *ring
				if recent != nil && recent.game == game && recent.encoder == encoders[index] && recent.screen == effective.screen && recent.desk == effective.desk && (selected.Height != 0 || recent.dimensions == windowSize(h)) {
					history = recent.ring
				}
				// Keep a previous same-game save option while a replacement encoder starts.
				if history != nil || recent != nil && recent.game != game {
					recent = nil
				}
				actual := effective
				actual.Encoder = encoders[index]
				actual.gentle = readMeasured().gentle(actual.desk.on)
				writeLog("capture starting: %s, %s, encoder %s, height %d, %d FPS, %d Mbps, codec %d, audio %d kbps, source %d, mic %d, shape %d, screen %v, window %v, whole screen %v %s", currentVersion, filepath.Base(game), captureName(actual.Encoder), actual.Height, actual.FPS, actual.Mbps, actual.Codec, actual.AudioKbps, actual.Source, actual.Mic, actual.Shape, actual.screen, windowSize(h), actual.desk.on, grabNote)
				s = begin(h, actual, game, history)
			}
			ok := false
			if s != nil {
				select {
				case offline := <-s.muted:
					s.quiet = offline
					if offline {
						logEvent("audio disconnected")
					} else {
						logEvent("audio restored")
					}
				default:
				}
				select {
				case <-s.done:
					failed = h
					why = s.ended()
					logEvent("capture failed: " + why)
					writeLog("  ran %.1f s on %s, %d s buffered", time.Since(s.begun).Seconds(), captureName(s.encoder), s.buffered())
					scalerRefused(s.encoder, s.said.String())
					if text := strings.TrimSpace(s.said.String()); text != "" {
						writeLog("  FFmpeg said:\r\n%s", text)
					} else {
						writeLog("  FFmpeg printed nothing")
					}
					attempts++
					retry = time.Now().Add(captureDelay(attempts))
					lastProblem = "Capture failed | " + why
					if !s.verified && index+1 < len(encoders) {
						index++
						retry = time.Now()
						attempts = 1
						systray.Notify("Retrying capture", captureName(encoders[index]), false)
					} else if !s.verified {
						index = 0 // Every encoder failed, so start over rather than stay on the last one.
					}
					if s.desk.on && !s.verified {
						r := refusal{processOf(target), refused[game].count + 1}
						retry = time.Now().Add(time.Second) // Often the game is only just switching the screen.
						if time.Since(started) > 15*time.Second {
							r.count = 3 // It ran without a usable picture.
						}
						refused[game] = r
						if r.count >= 3 {
							failed, attempts = 0, 0
							writeLog("whole screen refused, recording the game window instead")
						}
					}
					if s.buffered() > 0 && (recent == nil || s.verified) {
						recent = s
						expires = time.Now().Add(30 * time.Second)
					}
					s = nil
				default:
					s.Lock()
					ok = s.completed > s.baseline && time.Since(s.last) < 5*time.Second
					s.Unlock()
					label = "Waiting for game frames..."
					if !ok && time.Since(started) > 10*time.Second {
						label = "No frames | try borderless window"
						if time.Since(started) > 20*time.Second {
							logEvent("no fresh video frames, restarting capture")
							s.kill("no video frames for 20 s")
						}
					}
					if ok && !s.verified && time.Since(started) > 25*time.Second && (index+1 < len(encoders) || s.desk.on) {
						s.kill("no readable picture after 25 s")
					}
					if ok && !s.verified {
						select {
						case err := <-s.probe:
							s.probing = false
							if err != nil {
								s.checkAfter = time.Now().Add(10 * time.Second)
							} else {
								s.verified = true
								writeLog("recording: first picture checked after %.1f s", time.Since(started).Seconds())
							}
						default:
						}
						if !s.verified {
							ok = false
							label = "Checking first video frame..."
							if time.Now().Before(s.checkAfter) {
								label = "Dark or unreadable video | checking again"
							} else if !s.probing {
								s.probing = true
								go func(x *session) { x.probe <- x.sample(remuxCommand) }(s)
							}
						}
					}
					if ok {
						if time.Since(started) > 30*time.Second {
							attempts = 0
						}
						recent = nil
						lastProblem = ""
						label = fmt.Sprintf("Game + audio | %s %d FPS", optionName(0, selected.Height), s.fps)
						if cfg.AudioKbps == 0 {
							label = fmt.Sprintf("Game only | %s %d FPS", optionName(0, selected.Height), s.fps)
						}
						label += " | " + captureName(encoders[index])
						if s.desk.on {
							label += " | Whole screen"
						}
						prior := s.warning
						if warning := s.monitor(effective, test != nil || pending > 0); warning != "" {
							if prior != s.warning {
								logEvent(s.warning)
							}
							label = warning
						}
						if s.quiet {
							label = "Audio disconnected | reconnecting"
						}
					}
				}
			}
			if ok && cfg.Adaptive == 1 {
				if s.changeRate {
					history := s.ring
					actual := effective
					actual.Encoder = s.encoder
					stop()
					started = time.Now()
					s = begin(h, actual, game, history)
					ok = false
					label = fmt.Sprintf("Adaptive recording | switching to %d FPS", s.fps)
				} else if s.fps != effective.FPS {
					label += fmt.Sprintf(" | Adaptive %d/%d FPS", s.fps, effective.FPS)
				}
			}
			if ok && effective.FPS != selected.FPS {
				label += " | Battery saver"
			}
			if failed != 0 {
				seconds := int(time.Until(retry).Seconds()) + 1
				if seconds < 1 {
					seconds = 1
				}
				label = fmt.Sprintf("Capture stopped | %s | retry %d in %d s", why, attempts, seconds)
			}
			if h == 0 && !paused {
				if lastProblem != "" {
					label = lastProblem
				}
				if recent != nil {
					label = fmt.Sprintf("Game unfocused | %d s ready to save", recent.buffered())
				}
			}
			tray := label // Without the counter, which changes every second.
			if ok {
				label += " | " + s.summary()
			}
			if test != nil {
				switch {
				case test.history != nil && h == 0:
					// Left the game too early. Wait for it again.
					endTest()
					test = &clipTest{deadline: time.Now().Add(3 * time.Minute), length: min(testSeconds, cfg.Seconds)}
					report = &checkReport{Stage: "waiting", Of: test.length}
				case test.history != nil && (s == nil || s.ring != test.history):
					failTest(explain(label, why, cfg))
				case test.history == nil && (time.Now().After(test.deadline) || failed != 0 && attempts >= 3):
					reason := why
					if failed == 0 && attempts == 0 {
						reason = "" // An older problem that has passed.
					}
					failTest(explain(label, reason, cfg))
				case ok:
					n := test.progress(s.ring)
					if test.load == nil {
						test.load = recorderLoad(s.c.Process.Pid)
					}
					report = &checkReport{Stage: "recording", Done: min(n, test.length), Of: test.length}
					if n >= test.length && s.buffered() >= test.length {
						checkedPace, checkedConfig = test.pace(s.ring), selected
						checkedConfig.desk = s.desk
						checkedConfig.FPS = s.fps
						endTest()
						if name := queue(s, true); name != "" {
							report = &checkReport{Stage: "reading", Clip: name}
						} else {
							report = nil
						}
					}
				}
			}
			if active != ok {
				if ok {
					systray.SetIcon(live)
				} else {
					systray.SetIcon(idle)
				}
				active = ok
			}
			show(tray)
			previous = label
		case path := <-selectGame:
			if path == "" {
				tell("Game not added", "Windows did not identify this window. Focus the game itself and try again.", failedTone())
				continue
			}
			title, text, wav := "Game added", gameLabel(path)+" will be recorded while it is focused.", addedTone()
			edit := addGame
			if games[path] {
				title, text, wav = "Game removed", gameLabel(path)+" will no longer be recorded.", removedTone()
				edit = removeGame
			}
			if err := edit(path); err != nil {
				title, text, wav = "Game list not saved", err.Error(), failedTone()
			}
			tell(title, text, wav)
		case <-forget.ClickedCh:
			// Ask without holding up the recorder.
			go func() {
				if ask("Forget all games and their custom settings?\n\nNothing is recorded until you add a game again. Saved clips stay.", 0x124) {
					forgetAll <- true
				}
			}()
		case <-forgetAll:
			lastProblem = ""
			for name := range profiles {
				forgetProfile(name)
			}
			games = map[string]bool{}
			if err := saveGames(games); err != nil {
				go ask("The game list could not be saved. "+err.Error(), 48)
			}
			stop()
			recent = nil
			target = 0
			failed = 0

		case <-pause.ClickedCh:
			togglePause()
		case <-toggle.ClickedCh:
			if e := changeStartup(); e != nil {
				go ask(e.Error(), 16)
			}
		case <-folder.ClickedCh:
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), clipFolder(cfg)).Start()
		case <-logs.ClickedCh:
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), home).Start()
		case <-save.ClickedCh:
			requestSave()
		case <-hot:
			if s != nil && s.desk.on && s.buffered() > 0 {
				if _, path := current(); path != s.game { // Something else is on the screen already.
					recent, expires = s, time.Now().Add(30*time.Second)
					stop()
					recent.forget(2)
					target = 0
				}
			}
			a := s
			if a == nil || a.buffered() == 0 || !a.verified && recent != nil {
				a = recent
			}
			if a == nil {
				setLast("Save failed | " + previous)
				tell("Nothing to save yet", "Keep the game focused for 15 seconds. "+previous, failedTone())
				continue
			}
			queue(a, false)
		case res := <-result:
			finish(res)
		case <-quit.ClickedCh:
			stop()
			for pending > 0 {
				finish(<-result)
			}
			systray.Quit()
			return
		}
	}
}

func (s *session) buffered() int {
	s.Lock()
	defer s.Unlock()
	return len(s.chunks)
}

func remuxCommand(args ...string) *exec.Cmd {
	c := exec.Command(engine, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x4000}
	return c
}

// Health checks can wait for idle CPU time. Saves keep a higher priority.
func healthCommand(args ...string) *exec.Cmd {
	c := remuxCommand(args...)
	c.SysProcAttr.CreationFlags = 0x40 // IDLE_PRIORITY_CLASS
	return c
}

// The tone is played from memory and never waits for the audio device.
func signal(cfg settings, wav []byte) {
	if cfg.SaveSound > 0 {
		syscall.NewLazyDLL("winmm.dll").NewProc("PlaySoundW").Call(uintptr(unsafe.Pointer(&wav[0])), 0, 7) // ASYNC | NODEFAULT | MEMORY
	}
}

// Sparse checks keep video decoding off the capture thread. Still menus
// can look frozen, so a static frame alone never triggers a restart.
func (s *session) monitor(cfg settings, busy bool) string {
	_, _, count, _ := s.stats()
	if s.rateStart.IsZero() {
		s.rateStart = time.Now()
		s.rateCount = count
	}
	if passed := time.Since(s.rateStart); passed >= 12*time.Second {
		speed := float64(count-s.rateCount) / passed.Seconds()
		s.changeRate = s.rate.observe(cfg, speed, busy)
		slow := speed < 0.8
		if slow && !s.lag && (cfg.Adaptive == 0 || s.fps <= 24 || s.rate.reduced) && !s.changeRate {
			systray.Notify("Replay falling behind", "Check encoder load or lower the capture settings.", false)
		}
		s.lag = slow
		s.rateCount = count
		s.rateStart = time.Now()
	}
	select {
	case warning := <-s.health:
		s.clean++
		if warning != "" {
			s.clean = 0
			if warning != s.lastSample {
				s.staticSamples = 0
			}
			s.lastSample = warning
			s.staticSamples++
		} else {
			s.staticSamples = 0
		}
		if s.staticSamples == 2 && warning == errUndecodable.Error() {
			s.kill("the recorded video cannot be decoded")
		}
		if s.staticSamples >= 2 && s.warning != warning {
			systray.Notify("Check your replay", warning, false)
		}
		if s.staticSamples >= 2 || warning == "" {
			s.warning = warning
		}
		s.nextScan = time.Now().Add(healthDelay(s.clean))
		s.lastScan = time.Now()
	default:
	}
	early := !s.nextScan.IsZero() && time.Since(s.lastScan) > healthMinimum && s.sizeDropped()
	if !busy && !s.changeRate && !s.nextScan.IsZero() && (early || time.Now().After(s.nextScan)) {
		s.nextScan = time.Time{}
		go func() {
			msg := ""
			if err := s.motionCheck(healthCommand); err != nil {
				msg = err.Error()
			}
			s.health <- msg
		}()
	}
	if s.lag {
		return "Recording below target speed"
	}
	return s.warning
}
