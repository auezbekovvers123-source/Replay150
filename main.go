package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/getlantern/systray"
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
var hot = make(chan bool, 1)

func keys() {
	runtime.LockOSThread()
	r, _, _ := user.NewProc("RegisterHotKey").Call(0, 1, 0x4001, 0x79)
	if r == 0 {
		ask("Alt+F10 unavailable. Disable NVIDIA Instant Replay and restart Replay150. Tray saving still works.", 48)
		return
	}
	r, _, _ = user.NewProc("RegisterHotKey").Call(0, 2, 0x4003, 0x78)
	if r == 0 {
		go ask("Ctrl+Alt+F9 is in use. Release the shortcut and restart Replay150 to select games.", 48)
	}
	var msg [6]uintptr
	for {
		r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if msg[1]&0xffffffff == 0x312 {
			if msg[2] == 2 {
				_, name := current()
				select {
				case selectGame <- name:
				default:
				}
				continue
			}
			select {
			case hot <- true:
			default:
			}
		}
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
		if !ask("Install Replay150 and start automatically at every sign-in?\n\nIn each game press Ctrl+Alt+F9 once to remember its executable. While plugged in, its focused window and ALL desktop audio are buffered in RAM. No microphone. Alt+F10 saves to Videos\\Replay150.\n\nUse the tray to pause, quit or disable startup.", 36) {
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
	go keys()
	systray.Run(ready, func() {})
}

type session struct {
	ring
	c     *exec.Cmd
	done  chan bool
	muted chan bool
	quiet bool
}

func begin(hwnd uintptr) *session {
	s := &session{done: make(chan bool), muted: make(chan bool, 1)}
	filter := fmt.Sprintf("gfxcapture=hwnd=%d:max_framerate=30:width=1280:height=720:resize_mode=scale_aspect:capture_cursor=0,setpts=PTS-STARTPTS,fps=30", hwnd)
	c := exec.Command(engine, "-hide_banner", "-init_hw_device", "d3d11va=nv:,vendor_id=0x10de", "-filter_hw_device", "nv", "-loglevel", "error", "-nostdin", "-thread_queue_size", "32", "-analyzeduration", "1", "-probesize", "32", "-f", "s16le", "-ar", "48000", "-ac", "2", "-i", "pipe:0", "-filter_complex", filter+"[v]", "-map", "[v]", "-map", "0:a", "-c:v", "h264_nvenc", "-preset", "p2", "-tune", "ll", "-rc", "cbr", "-b:v", "4M", "-maxrate", "4M", "-bufsize", "4M", "-g", "30", "-bf", "0", "-no-scenecut", "1", "-c:a", "aac", "-b:a", "128k", "-pat_period", "9999", "-f", "mpegts", "pipe:1")
	c.Dir = home
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	s.c = c
	log, e := os.Create(join(home, "capture.log"))
	check(e)
	defer log.Close()
	c.Stderr = log
	in, e := c.StdinPipe()
	check(e)
	out, e := c.StdoutPipe()
	check(e)
	check(c.Start())
	go audio(in, s.muted)
	go func() { s.read(out); c.Process.Kill(); c.Wait(); close(s.done) }()
	return s
}
func ready() {
	systray.SetIcon(idle)
	state := systray.AddMenuItem("Starting capture...", "")
	state.Disable()
	save := systray.AddMenuItem("Save replay     Alt+F10", "")
	folder := systray.AddMenuItem("Open clips", "")
	pause := systray.AddMenuItem("Pause and clear buffer", "")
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
			s.c.Process.Kill()
			<-s.done
			s = nil
		}
	}
	defer stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	busy := false
	result := make(chan error, 1)
	active := false
	for {
		select {
		case <-tick.C:
			label := "Waiting for game | Ctrl+Alt+F9"
			var h uintptr
			switch {
			case paused:
				label = "Paused"
			case !plugged():
				label = "Paused | AC power required"
			default:
				if len(games) > 0 {
					win, path := current()
					if games[path] {
						h = win
					}
				}
			}
			if h != target {
				if s != nil {
					recent = s
					expires = time.Now().Add(30 * time.Second)
				}
				stop()
				target = h
				failed = 0
			}
			if recent != nil && time.Now().After(expires) {
				recent = nil
				runtime.GC()
			}
			if h != 0 && s == nil && failed != h {
				recent = nil
				s = begin(h)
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
					s = nil
				default:
					s.Lock()
					ok = len(s.chunks) > 0 && time.Since(s.last) < 5*time.Second
					s.Unlock()
					label = "Waiting for game frames..."
					if ok {
						label = "Game + desktop audio | 720p30"
						if s.quiet {
							label = "Game only | audio unavailable"
						}
					}
				}
			}
			if failed != 0 {
				label = "Capture failed | see capture.log"
			}
			if active != ok {
				if ok {
					systray.SetIcon(live)
				} else {
					systray.SetIcon(idle)
				}
				active = ok
			}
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
				delete(games, path)
				go ask("Removed "+filepath.Base(path), 64)
			} else {
				games[path] = true
				go ask("Remembered "+filepath.Base(path)+". Return to the game to start buffering on AC power.", 64)
			}
			data, _ := json.Marshal(games)
			check(os.WriteFile(gamesFile, data, 0600))
		case <-forget.ClickedCh:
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
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), clips).Start()
		case <-logs.ClickedCh:
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), home).Start()
		case <-save.ClickedCh:
			select {
			case hot <- true:
			default:
			}
		case <-hot:
			a := s
			if a == nil {
				a = recent
			}
			if a != nil && !busy {
				busy = true
				save.SetTitle("Saving...")
				go func(a *session) { result <- a.save(join(clips, time.Now().Format("2006-01-02 15-04-05.000")+".ts")) }(a)
			}
		case err := <-result:
			busy = false
			save.SetTitle("Save replay     Alt+F10")
			if err != nil {
				go ask(err.Error(), 16)
			}
		case <-quit.ClickedCh:
			if busy {
				<-result
			}
			stop()
			systray.Quit()
			return
		}
	}
}
