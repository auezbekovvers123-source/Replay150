package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/getlantern/systray"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
	r, _, _ := user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(s))), uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Replay150"))), flags)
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
	_, _, e := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr("Local\\Replay150Solo"))))
	if e == syscall.Errno(183) {
		ask("Replay150 is already running in the tray.", 64)
		return
	}
	exe, err := os.Executable()
	check(err)
	if exe != installed {
		if !ask("Install Replay150 and start automatically at every sign-in?\n\nIn each game press Ctrl+Alt+F9 once to remember its executable. On battery or AC, focused games are buffered in RAM. Defaults include all desktop sound, mic off and Alt+F10 to save. Updates keep existing settings.\n\nRadeon users should select Settings > Encoder > AMD Radeon (AMF) in the tray.", 36) {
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

	systray.Run(ready, func() {})
}

type session struct {
	*ring
	game              string
	baseline          int64
	probe             chan error
	verified, probing bool
	checkAfter        time.Time
	c                 *exec.Cmd
	done              chan bool
	muted             chan bool
	quiet             bool
}

func begin(hwnd uintptr, cfg settings, game string, history *ring) *session {
	s := &session{done: make(chan bool), muted: make(chan bool, 2)}
	s.game = game
	s.probe = make(chan error, 1)
	if history == nil {
		history = &ring{limit: cfg.BufferMB * 1000000, seconds: cfg.Seconds, chunkBytes: cfg.bytesPerSecond() * 9 / 8}
	}
	s.ring = history
	_, _, s.baseline, _ = history.stats()

	c := exec.Command(engine, history.captureArgs(cfg, hwnd)...)
	c.Dir = home
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	s.c = c
	log, e := os.Create(join(home, "capture.log"))
	check(e)
	defer log.Close()
	c.Stderr = log
	var in io.WriteCloser
	if cfg.AudioKbps > 0 {
		in, e = c.StdinPipe()
		check(e)
	}
	out, e := c.StdoutPipe()
	check(e)
	if e = c.Start(); e != nil {
		fmt.Fprintln(log, e)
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
	if in != nil {
		go func() {
			feedAudio(in, s.muted, hwnd, cfg)
			// A lost PCM clock must not leave a live stream with an ended audio track.
			c.Process.Kill()
		}()
	}
	go func() { s.read(out); c.Process.Kill(); c.Wait(); close(s.done) }()
	return s
}
func ready() {
	systray.SetIcon(idle)
	state := systray.AddMenuItem("Starting capture...", "")
	state.Disable()
	last := systray.AddMenuItem("No save requested", "")
	last.Disable()
	var lastGame, lastProblem string
	var started time.Time
	openStudio := systray.AddMenuItem("Open Replay150 Studio", "")
	save := systray.AddMenuItem("Save replay     Alt+F10", "")
	folder := systray.AddMenuItem("Open clips", "")
	pause := systray.AddMenuItem("Pause and clear buffer", "")
	settingsPath := join(home, "settings.json")
	cfg := loadSettings(settingsPath)
	go keys(cfg)
	if cfg.Updates {
		go checkUpdates()
	}
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	saveTitle := func() string { return fmt.Sprintf("Save replay     Alt+F%d", cfg.SaveKey) }
	save.SetTitle(saveTitle())
	changes, updateMenu := settingsMenu(cfg)
	var retry time.Time
	var attempts int
	var panel string
	var opened time.Time
	auto := cmd("reg", "query", key, "/v", "Replay150").Run() == nil
	toggle := systray.AddMenuItemCheckbox("Start at sign-in", "", auto)
	logs := systray.AddMenuItem("Open app folder and log", "")

	games := loadGames()
	forget := systray.AddMenuItem("Forget all games", "")
	quit := systray.AddMenuItem("Quit Replay150", "")
	var s *session
	var target, failed uintptr
	var recent *session
	var expires time.Time
	paused := false
	previous := ""
	stop := func() {
		if s != nil {
			if s.c.Process != nil {
				s.c.Process.Kill()
			}
			<-s.done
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
	finish := func(res saveResult) {
		pending--
		if pending == 0 {
			save.SetTitle(saveTitle())
		} else {
			save.SetTitle(fmt.Sprintf("Saving %d clips...", pending))
		}
		if res.err != nil {
			last.SetTitle("Save failed")
			go ask(res.err.Error(), 16)
			return
		}
		last.SetTitle(fmt.Sprintf("Saved %s in %.1fs", res.name, res.elapsed.Seconds()))
		if cfg.Notice != 0 {
			systray.Notify("Replay saved", res.name, cfg.Notice == 2)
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
			go checkUpdates()
		}
		cfg = next
		save.SetTitle(saveTitle())
		updateMenu(cfg)
		if !reset {
			return nil
		}
		recent = nil
		stop()
		target = 0
		failed = 0
		attempts = 0
		lastProblem = ""
		return nil
	}
	for {
		select {
		case <-daily.C:
			if cfg.Updates {
				go checkUpdates()
			}
		case <-openStudio.ClickedCh:
			if panel == "" || time.Since(opened) > 2*time.Minute {
				url, err := studio()
				if err != nil {
					go ask(err.Error(), 16)
					continue
				}
				panel = url
				opened = time.Now()
			}
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), panel).Start()
		case q := <-apply:
			q.reply <- q.commit(cfg, setConfig)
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
					}
				}
			}
			if h != target || (s != nil && game != s.game) {
				attempts = 0
				if s != nil {
					if s.buffered() > 0 {
						recent = s
						expires = time.Now().Add(30 * time.Second)
						lastProblem = ""
					} else {
						lastProblem = "No video received from " + lastGame
					}
				}
				stop()
				target = h
				failed = 0
			}
			if recent != nil && time.Now().After(expires) {
				recent = nil
				runtime.GC()
			}
			if failed != 0 && attempts <= 3 && time.Now().After(retry) {
				failed = 0
			}
			if h != 0 && s == nil && failed != h {
				started = time.Now()
				var history *ring
				if recent != nil && recent.game == game {
					history = recent.ring
				}
				recent = nil
				s = begin(h, cfg, game, history)
			}
			ok := false
			if s != nil {
				select {
				case <-s.muted:
					s.quiet = true
				default:
				}
				select {
				case <-s.done:
					failed = h
					attempts++
					retry = time.Now().Add(time.Duration(2*attempts) * time.Second)
					lastProblem = "Capture failed | see capture.log"
					if s.buffered() > 0 {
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
							if s.c.Process != nil {
								s.c.Process.Kill()
							}
						}
					}
					if ok && !s.verified {
						select {
						case err := <-s.probe:
							s.probing = false
							if err != nil {
								s.checkAfter = time.Now().Add(10 * time.Second)
							} else {
								s.verified = true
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
						label = fmt.Sprintf("Game + audio | %dp %d FPS", cfg.Height, cfg.FPS)
						if cfg.AudioKbps == 0 {
							label = fmt.Sprintf("Game only | %dp %d FPS", cfg.Height, cfg.FPS)
						}
						if s.quiet {
							label = "Audio source unavailable"
						}
					}
				}
			}
			if failed != 0 {
				label = encoderNames[cfg.Encoder] + " failed | see capture.log"
				if attempts <= 3 {
					label = fmt.Sprintf("Retrying capture (%d/3)", attempts)
				}
			}
			if h == 0 && !paused {
				if lastProblem != "" {
					label = lastProblem
				}
				if recent != nil {
					label = fmt.Sprintf("Game unfocused | %d s ready to save", recent.buffered())
				}
			}
			if ok {
				label += " | " + s.summary()
			}
			if active != ok {
				if ok {
					systray.SetIcon(live)
				} else {
					systray.SetIcon(idle)
				}
				active = ok
			}
			studioStatus.Store(label)
			if label != previous {
				state.SetTitle(label)
				systray.SetTooltip("Replay150 | " + label)
				previous = label
			}
		case path := <-selectGame:
			if path == "" {
				go ask("Cannot identify this window. Select the game itself.", 48)
				continue
			}
			if games[path] {
				if recent != nil && recent.game == path {
					recent = nil
				}
				if s != nil && s.game == path {
					stop()
					target = 0
				}
				delete(games, path)
				go ask("Removed "+filepath.Base(path), 64)
			} else {
				games[path] = true
				go ask("Remembered "+filepath.Base(path)+". Return to the game to start buffering.", 64)
			}
			data, _ := json.Marshal(games)
			check(os.WriteFile(gamesFile, data, 0600))
		case <-forget.ClickedCh:
			lastProblem = ""
			games = map[string]bool{}
			check(os.WriteFile(gamesFile, []byte("{}"), 0600))
			stop()
			recent = nil
			target = 0
			failed = 0
			runtime.GC()
		case <-pause.ClickedCh:
			paused = !paused
			if paused {
				lastProblem = ""
				stop()
				target = 0
				failed = 0
				recent = nil
				pause.SetTitle("Resume capture")
				runtime.GC()
			} else {
				pause.SetTitle("Pause and clear buffer")
			}
		case <-toggle.ClickedCh:
			if startup(!auto) != nil {
				ask("Windows could not change startup.", 16)
				continue
			}
			auto = !auto
			if auto {
				toggle.Check()
			} else {
				toggle.Uncheck()
			}
		case <-folder.ClickedCh:
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), clipFolder(cfg)).Start()
		case <-logs.ClickedCh:
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), home).Start()
		case <-save.ClickedCh:
			requestSave()
		case <-hot:
			a := s
			if a == nil || a.buffered() == 0 {
				a = recent
			}
			if pending >= 3 {
				systray.Notify("Replay queue full", "Three saves in progress. Try again shortly.", false)
				last.SetTitle("Save skipped | queue full")
				continue
			}
			if a == nil {
				msg := "No replay available. " + previous
				last.SetTitle("Save failed | " + previous)
				go ask(msg+"\n\nKeep the game focused for 15 seconds. For Valorant try Windowed Fullscreen. Check capture.log in the app folder if this continues.", 48)
				continue
			}
			stamp := time.Now().Truncate(time.Millisecond)
			if !stamp.After(lastStamp) {
				stamp = lastStamp.Add(time.Millisecond)
			}
			lastStamp = stamp
			filename := stamp.Format("2006-01-02 15-04-05.000") + ".mp4"
			pending++
			jobs <- a.job(filename, join(clipFolder(cfg), filename), remuxCommand)
			save.SetTitle(fmt.Sprintf("Saving %d...", pending))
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
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}
