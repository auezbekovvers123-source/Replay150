package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The benchmark runs as its own process in place of the recorder, and records with
// the same code. The game, or the test scene, always runs in another process.
// PresentMon needs administrator rights, so only it and a small helper get them.

var labDir = join(home, "Benchmark")

const presentMonHash = "809c339627136cb618b1c702a330045614d90bed42a9a4c74f0d817d8142845a" // 2.6.1

type labPlan struct {
	settle, length time.Duration
	self           bool // Checks the measurement itself, without a recorder or graphics card.
}

func counter() (v int64) {
	kernel.NewProc("QueryPerformanceCounter").Call(uintptr(unsafe.Pointer(&v)))
	return
}
func put(name, text string) error {
	path := join(labDir, name)
	if err := os.WriteFile(path+".new", []byte(text), 0600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
func got(name string) (string, bool) {
	b, err := os.ReadFile(join(labDir, name))
	return strings.TrimSpace(string(b)), err == nil
}
func alive(h syscall.Handle) bool {
	v, _ := syscall.WaitForSingleObject(h, 0)
	return v == syscall.WAIT_TIMEOUT
}

// labMain handles every --benchmark command line.
func labMain(args []string) {
	runtime.LockOSThread()
	switch {
	case args[0] == "--benchmark-scene":
		labScene(len(args) > 1)
	case args[0] == "--benchmark-trace" && len(args) == 3:
		labTrace(args[1], args[2])
	case args[0] == "--benchmark-hook-check":
		if err := hookCheck(); err != nil {
			os.WriteFile("benchmark-check.hook.txt", []byte("FAILED: "+err.Error()), 0600)
			os.Exit(1)
		}
	case args[0] == "--benchmark-ease" && len(args) == 2:
		easeCheck(args[1])
	case args[0] == "--benchmark-check":
		if err := labCheck(); err != nil {
			os.WriteFile("benchmark-check.txt", []byte("FAILED: "+err.Error()), 0600)
			os.Exit(1)
		}
	case args[0] == "--benchmark" && len(args) > 1:
		page, err := labRun(args[1], labPlan{settle: 5 * time.Second, length: 12 * time.Second})
		if err != nil {
			writeLog("benchmark: %v", err)
			signal(settings{SaveSound: 1}, failedTone())
			tellUser(err.Error())
		} else {
			writeLog("benchmark finished")
			exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"), page).Start()
		}
		exec.Command(installed).Start() // Back to recording.
	}
}
func tellUser(s string) {
	user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(s))), uintptr(unsafe.Pointer(wide("PlayItBack benchmark"))), 0x10040)
}

// elevate asks Windows for permission and starts the trace helper.
func elevate() (syscall.Handle, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	args := fmt.Sprintf(`--benchmark-trace "%s" %d`, labDir, os.Getpid())
	info := struct {
		size, mask                        uint32
		hwnd                              uintptr
		verb, file, parameters, directory *uint16
		show                              int32
		instance, list                    uintptr
		class                             *uint16
		key                               uintptr
		hot                               uint32
		monitor                           uintptr
		process                           syscall.Handle
	}{mask: 0x40, verb: wide("runas"), file: wide(exe), parameters: wide(args)}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, e := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if e == syscall.Errno(1223) {
			return 0, errors.New("The benchmark needs your permission to read frame times from Windows. Start it again and choose Yes.")
		}
		return 0, fmt.Errorf("Windows could not start the frame timer. %v", e)
	}
	return info.process, nil
}

// labTrace is the helper with administrator rights. It runs PresentMon for one process and stops with its parent.
func labTrace(dir, parent string) {
	labDir = dir
	fail := func(text string) { put("trace-failed.txt", text) }
	pid, _ := strconv.Atoi(parent)
	owner, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		fail("The benchmark closed.")
		return
	}
	defer syscall.CloseHandle(owner)
	exe, _ := os.Executable()
	tool := join(filepath.Dir(exe), "PresentMon.exe")
	b, err := os.ReadFile(tool)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != presentMonHash {
		fail("PresentMon.exe is missing or was changed. Install PlayItBack again.")
		return
	}
	put("trace-ready.txt", "ready")
	target := ""
	for ; target == ""; time.Sleep(200 * time.Millisecond) {
		if _, stop := got("stop.txt"); stop || !alive(owner) {
			return
		}
		target, _ = got("target.txt")
	}
	if _, err := strconv.ParseUint(target, 10, 32); err != nil {
		fail("The game could not be found.")
		return
	}
	const name = "PlayItBackBenchmark"
	run := func(args ...string) *exec.Cmd {
		c := exec.Command(tool, append(args, "--session_name", name)...)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		return c
	}
	// Some games and PCs never report when a frame reached the screen, and then
	// PresentMon leaves the frame out. Frame times alone still work there.
	trace := func(plain bool) bool {
		args := []string{"--process_id", target, "--output_file", join(dir, "frames.csv"), "--v2_metrics", "--qpc_time", "--no_console_stats", "--stop_existing_session"}
		if plain {
			args = append(args, "--no_track_display", "--no_track_gpu", "--no_track_input")
		}
		var said strings.Builder
		c := run(args...)
		c.Stdout, c.Stderr = &said, &said
		if err := c.Start(); err != nil {
			fail("PresentMon did not start. " + err.Error())
			return false
		}
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		for {
			select {
			case <-done:
				fail("PresentMon stopped. " + fmt.Sprintf("%.400s", said.String()))
				return false
			case <-time.After(200 * time.Millisecond):
			}
			_, stop := got("stop.txt")
			_, change := got("plain.txt")
			if stop || change && !plain || !alive(owner) {
				break
			}
		}
		// Lets PresentMon finish its file. Neither may outlive the benchmark: a
		// program that still runs keeps Setup from replacing its file.
		if end := run("--terminate_existing_session"); end.Start() == nil {
			late := time.AfterFunc(10*time.Second, func() { end.Process.Kill() })
			end.Wait()
			late.Stop()
		}
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			c.Process.Kill()
			<-done
		}
		return true
	}
	if !trace(false) {
		return
	}
	if _, stop := got("stop.txt"); !stop && alive(owner) {
		if !trace(true) {
			return
		}
	}
	put("trace-done.txt", "done")
}

func labRun(kind string, plan labPlan) (string, error) {
	if kind != "game" && kind != "scene" && kind != "hook" {
		return "", errors.New("Start the benchmark from Settings in PlayItBack.")
	}
	hook := kind == "hook"
	if hook {
		kind = "scene"
	}
	name := uintptr(unsafe.Pointer(wide("Local\\Replay150Solo")))
	for i := 0; ; i++ { // The recorder is closing.
		mutex, _, e := kernel.NewProc("CreateMutexW").Call(0, 0, name)
		if mutex != 0 && e != syscall.Errno(183) {
			defer syscall.CloseHandle(syscall.Handle(mutex))
			break
		}
		syscall.CloseHandle(syscall.Handle(mutex))
		if i >= 300 {
			return "", errors.New("Quit PlayItBack from the tray, then start the benchmark again.")
		}
		time.Sleep(100 * time.Millisecond)
	}
	old, _ := filepath.Glob(join(labDir, "*"))
	for _, f := range old {
		os.Remove(f)
	}
	if err := os.MkdirAll(labDir, 0755); err != nil {
		return "", err
	}
	helper, err := elevate()
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(helper)
	defer put("stop.txt", "stop")
	if err := awaitTrace(helper, "trace-ready.txt", 30*time.Second); err != nil {
		return "", err
	}
	res := &labResult{Format: 1, Version: currentVersion, Date: time.Now().Format("2006-01-02 15:04"), Kind: kind}
	cfg := loadSettings(join(home, "settings.json"))
	var h uintptr
	game := ""
	if kind == "scene" {
		exe, _ := os.Executable()
		args := []string{"--benchmark-scene"}
		if plan.self {
			args = append(args, "self")
		}
		scene := exec.Command(exe, args...)
		if err := scene.Start(); err != nil {
			return "", err
		}
		defer func() { put("stop.txt", "stop"); time.Sleep(time.Second); scene.Process.Kill(); scene.Wait() }()
		for i := 0; ; i++ {
			if text, ok := got("scene-failed.txt"); ok {
				return "", errors.New("The test scene did not start. " + text)
			}
			if text, ok := got("scene.txt"); ok {
				fmt.Sscan(text, &h, &res.Load)
				break
			}
			if i > 900 {
				return "", errors.New("The test scene did not start.")
			}
			time.Sleep(100 * time.Millisecond)
		}
	} else {
		games := loadGames()
		if len(games) == 0 {
			return "", errors.New("Add your game in PlayItBack first, then start the benchmark again.")
		}
		steady := 0
		for deadline := time.Now().Add(15 * time.Minute); steady < 8; time.Sleep(time.Second) {
			w, path := current()
			if games[path] && (steady == 0 || w == h) {
				h, game = w, path
				steady++
			} else {
				steady = 0
			}
			if time.Now().After(deadline) || stopKeys() {
				return "", errors.New("The benchmark was stopped. No game you added was opened.")
			}
		}
		cfg = readProfiles(join(home, "profiles.json"), games).effective(game, cfg)
		res.Game = gameLabel(game)
	}
	if err := put("target.txt", fmt.Sprint(processOf(h))); err != nil {
		return "", err
	}
	res.PC = thisPC()
	res.Recording = labSettings(cfg)
	l := &lab{h: h, game: game, cfg: cfg, plan: plan, res: res, helper: helper, hook: hook, deadline: time.Now().Add(40 * time.Minute)}
	if cfg.Shape == autoShape {
		l.cfg.screen = screenStretch(h)
	}
	if err := l.measure(); err != nil {
		if text, bad := got("trace-failed.txt"); bad {
			err = errors.New("Frame times could not be read. " + text)
		}
		return "", err
	}
	put("stop.txt", "stop")
	if err := awaitTrace(helper, "trace-done.txt", 40*time.Second); err != nil {
		return "", err
	}
	signal(settings{SaveSound: 1}, savedTone(cfg.SaveSound))
	f, err := os.Open(join(labDir, "frames.csv"))
	if err != nil {
		return "", errors.New("PresentMon wrote no frames.")
	}
	defer f.Close()
	all, err := readFrames(bufio.NewReaderSize(f, 1<<20))
	if err != nil {
		return "", errors.New("Windows reported no frames for this game. " + err.Error() + ". Try the test without a game.")
	}
	var spans strings.Builder
	for i := range res.Blocks {
		res.Blocks[i].fill(all)
		fmt.Fprintln(&spans, res.Blocks[i].From, res.Blocks[i].To)
	}
	put("blocks.txt", spans.String())
	res.work()
	if !plan.self && twoCards() && res.comparedCards() {
		m := readMeasured()
		m.Encoder, m.Driver = res.winner(), res.PC.Driver
		if err := keepMeasured(m); err != nil {
			writeLog("benchmark: the best encoder could not be kept: %v", err)
		} else {
			res.Advice = adviceFor(m.Encoder, cfg.Encoder) + " Run the test again to try a gentler way to record."
		}
	}
	if hook {
		res.Advice = res.hookAdvice(l.hookAgainst)
	}
	if wins, known := res.gentleWins(); known && !plan.self {
		m := readMeasured()
		if res.GentleOf == armScreen {
			m.GentleScreen = wins
		} else {
			m.GentleWindow = wins
		}
		if err := keepMeasured(m); err != nil {
			writeLog("benchmark: the graphics priority could not be kept: %v", err)
		} else if wins {
			res.Advice = "Letting the game go first costs less here, so PlayItBack now records that way for " + armNames[res.GentleOf] + "."
		} else {
			res.Advice = "Letting the game go first did not help here, so PlayItBack records as before."
		}
	}
	return res.write()
}

func (r *labResult) write() (string, error) {
	dir := join(os.Getenv("USERPROFILE"), "Videos", "PlayItBack Benchmarks")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	path := join(dir, time.Now().Format("2006-01-02 15-04-05"))
	data, err := json.MarshalIndent(r, "", "  ")
	if err == nil {
		err = os.WriteFile(path+".json", data, 0600)
	}
	if err != nil {
		return "", err
	}
	page, err := r.page(r.others(dir, path+".json"))
	if err != nil {
		return "", err
	}
	return path + ".html", os.WriteFile(path+".html", page, 0600)
}

func awaitTrace(helper syscall.Handle, name string, most time.Duration) error {
	for end := time.Now().Add(most); ; time.Sleep(100 * time.Millisecond) {
		if text, bad := got("trace-failed.txt"); bad {
			return errors.New("Frame times could not be read. " + text)
		}
		if _, ok := got(name); ok {
			return nil
		}
		if time.Now().After(end) || !alive(helper) {
			if _, ok := got(name); ok {
				return nil
			}
			return errors.New("Frame times could not be read. The helper stopped.")
		}
	}
}

// stopKeys is Ctrl+Alt+End.
func stopKeys() bool {
	key := user.NewProc("GetAsyncKeyState")
	for _, k := range []uintptr{17, 18, 35} {
		if v, _, _ := key.Call(k); v&0x8000 == 0 {
			return false
		}
	}
	return true
}

type lab struct {
	h           uintptr
	game        string
	cfg         settings
	plan        labPlan
	res         *labResult
	helper      syscall.Handle
	deadline    time.Time
	encoder     [len(armNames)]int
	desk        desk
	hook        bool // Compares a hook inside the scene with the best method outside it.
	hookAgainst int
}

var errLabStopped = errors.New("The benchmark was stopped before enough rounds were finished.")

func (l *lab) focused() bool {
	w, _, _ := foreground.Call()
	return w == l.h
}

// focus waits until the game is in front again.
func (l *lab) focus() error {
	for i := 0; !l.focused(); i++ {
		exists, _, _ := user.NewProc("IsWindow").Call(l.h)
		if exists == 0 || i > 1800 || stopKeys() {
			return errLabStopped
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// block plays one arm and says what went wrong with it, if anything did.
func (l *lab) block(round, arm int, settle, length time.Duration) (labBlock, *session, error) {
	b := labBlock{Round: round, Arm: arm, Delay: -1, Input: -1}
	if err := l.focus(); err != nil {
		return b, nil, err
	}
	var s *session
	if l.plan.self {
		os.Remove(join(labDir, "slow.txt"))
		if arm == armWindow {
			put("slow.txt", "slow")
		}
	} else if arm >= armWindow {
		c := l.cfg
		c.Encoder, c.desk = l.encoder[arm], desk{}
		c.gentle = arm == armGentle
		if arm == armScreen || arm == armGentle && l.res.GentleOf == armScreen {
			c.desk = l.desk
		}
		if arm == armHook {
			name, err := orderHook(c.FPS)
			if err != nil {
				b.Problem = err.Error()
				return b, nil, nil
			}
			size := windowSize(l.h)
			c.hook, c.hookSize = name, [2]int{int(size[0]), int(size[1])}
		}
		s = begin(l.h, c, l.game, nil)
		// A busy PC can need many seconds to start. The app waits this long too.
		for start := time.Now(); ; time.Sleep(20 * time.Millisecond) {
			if _, _, n, _ := s.stats(); n > 0 {
				break
			}
			if stopKeys() || !alive(l.helper) {
				return b, s, errLabStopped
			}
			select {
			case <-s.done:
				b.Problem = "Recording stopped. " + s.ended()
				return b, s, nil
			default:
			}
			if !l.focused() {
				b.Problem = "The game was not in front"
				return b, s, nil
			}
			if time.Since(start) > 20*time.Second {
				b.Problem = "No video arrived for 20 seconds"
				return b, s, nil
			}
		}
	}
	if s != nil && s.eased != nil {
		if err := <-s.eased; err != nil {
			b.Problem = "Windows did not let the game go first. " + err.Error()
			return b, s, nil
		}
	}
	began, before := time.Now(), int64(0)
	for {
		now := time.Since(began)
		if b.From == 0 && now >= settle {
			b.From = counter()
			if s != nil {
				_, _, before, _ = s.stats()
			}
		}
		if now >= settle+length {
			break
		}
		if !l.focused() {
			b.Problem = "The game was not in front"
			break
		}
		if stopKeys() || !alive(l.helper) {
			return b, s, errLabStopped
		}
		if s != nil {
			select {
			case <-s.done:
				b.Problem = "Recording stopped. " + s.ended()
				return b, s, nil
			default:
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.To = counter()
	if s != nil && b.Problem == "" {
		_, _, after, _ := s.stats()
		b.Speed = float64(after-before) / length.Seconds()
		if after == before {
			b.Problem = "Recording stood still"
		}
	}
	return b, s, nil
}

// labWhy keeps what FFmpeg said about a failed step.
func labWhy(b *labBlock, s *session) {
	if b.Problem == "" || s == nil {
		return
	}
	text := strings.TrimSpace(s.said.String())
	writeLog("benchmark: %s with %s. %s\r\n  FFmpeg said:\r\n%s", armNames[b.Arm], captureName(s.encoder), b.Problem, text)
	if lines := strings.Split(text, "\n"); text != "" {
		first := strings.TrimSpace(lines[0]) // The first line is closest to the cause.
		if len(first) > 220 {
			first = first[:220]
		}
		b.Problem += ". FFmpeg said: " + first
	}
}
func (l *lab) end(s *session) {
	if l.hook {
		os.Remove(join(labDir, "hook.txt"))
	}
	if s != nil {
		s.kill("benchmark step finished")
		<-s.done
	}
}

// try finds an encoder that works for one way of capturing.
func (l *lab) try(arm int, encoders []int) (string, error) {
	why := "No encoder fits this screen's graphics card."
	for _, e := range usable(encoders) {
		l.encoder[arm] = e
		// Leaving the game for a moment is not the encoder's fault, and a game can
		// refuse the whole screen while it is still switching.
		for range 3 {
			b, s, err := l.block(0, arm, 5*time.Second, 4*time.Second)
			if err == nil && b.Problem == "" && s != nil && errors.Is(s.motionCheck(remuxCommand), errBlack) {
				b.Problem = "The picture was black."
			}
			l.end(s)
			if err != nil || b.Problem == "" {
				return "", err
			}
			labWhy(&b, s)
			why = b.Problem
			if arm != armScreen && l.focused() || s != nil && scalerRefused(s.encoder, s.said.String()) {
				break
			}
			time.Sleep(2 * time.Second)
		}
	}
	return why, nil
}

func (l *lab) measure() error {
	arms := []int{armOff, armOffAgain}
	if l.plan.self {
		arms = append(arms, armWindow)
	} else {
		skip := func(arm int, why string) {
			l.res.Skipped = append(l.res.Skipped, l.res.armName(arm)+" could not be tested. "+why)
			writeLog("benchmark skips %s: %s", l.res.armName(arm), why)
		}
		plan := encoderPlan(l.cfg)
		tests := map[int][]int{armWindow: plan}
		// Both cards are tested, whatever the setting is, until one has won with this driver.
		kept := readMeasured()
		if kept.known && kept.Driver != "" && kept.Driver != l.res.PC.Driver {
			kept.known = false
		}
		if twoCards() && kept.known {
			plan = startWith(max(kept.Encoder, 0))
			tests[armWindow] = plan
		} else if twoCards() {
			tests = map[int][]int{armWindow: {0}, armOther: {radeon, directAMF, compatibility}}
			plan = startWith(0)
		}
		for _, arm := range []int{armWindow, armOther} {
			if tests[arm] == nil {
				continue
			}
			why, err := l.try(arm, tests[arm])
			if err != nil {
				return err
			}
			l.res.Encoders[arm], l.res.Using[arm] = l.encoder[arm], cardOf(l.encoder[arm])
			if why == "" {
				arms = append(arms, arm)
			} else {
				skip(arm, why)
			}
		}
		why := ""
		if l.desk, why = findDesk(l.h); l.desk.on {
			var err error
			if why, err = l.try(armScreen, deskEncoders(plan, l.desk.vendor)); err != nil {
				return err
			}
		} else if strings.HasPrefix(why, "Waiting") {
			why = "The game is not fullscreen."
		}
		if why == "" {
			l.res.Encoders[armScreen], l.res.Using[armScreen] = l.encoder[armScreen], cardOf(l.encoder[armScreen])
			arms = append(arms, armScreen)
		} else {
			skip(armScreen, why)
		}
		if l.hook && len(arms) > 2 {
			best := arms[len(arms)-1] // The whole screen when it works.
			l.encoder[armHook] = l.encoder[best]
			l.res.Using[armHook] = l.res.Using[best]
			arms = []int{armOff, armOffAgain, best}
			why, err := l.try(armHook, []int{l.encoder[best]})
			if err != nil {
				return err
			}
			if why != "" {
				return errors.New("The hook could not be tested. " + why)
			}
			arms = append(arms, armHook)
			l.hookAgainst = best
		} else if len(arms) == 3 || len(arms) == 4 && tests[armOther] == nil {
			l.res.GentleOf = arms[len(arms)-1] // The whole screen when it works.
			l.encoder[armGentle] = l.encoder[l.res.GentleOf]
			if why, err := l.try(armGentle, []int{l.encoder[armGentle]}); err != nil {
				return err
			} else if why == "" {
				arms = append(arms, armGentle)
			} else {
				skip(armGentle, why)
			}
		}
		if len(arms) == 2 {
			return errors.New(strings.Join(l.res.Skipped, "\n\n") + "\n\nThe details are in " + join(home, "capture.log"))
		}
	}
	if l.plan.self {
		time.Sleep(3 * time.Second)
	}
	seen := func() bool {
		info, err := os.Stat(join(labDir, "frames.csv"))
		return err == nil && info.Size() > 2000
	}
	if !seen() {
		l.res.Plain = true
		if err := put("plain.txt", "plain"); err != nil {
			return err
		}
		if err := l.focus(); err != nil {
			return err
		}
		for i := 0; !seen(); i++ {
			if i > 200 {
				return errors.New("Windows reported no frames for this game. Try the test without a game.")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	signal(settings{SaveSound: 1}, addedTone())
	finished := 0
	for round, order := range labOrder(arms) {
		for _, arm := range order {
			for try := 0; ; try++ {
				b, s, err := l.block(round+1, arm, l.plan.settle, l.plan.length)
				l.end(s)
				if err != nil || time.Now().After(l.deadline) {
					if finished >= 4 { // Enough for an answer from the full rounds.
						return nil
					}
					return errLabStopped
				}
				labWhy(&b, s)
				again := b.Problem != "" && try < 3
				if !again {
					l.res.Blocks = append(l.res.Blocks, b)
					break
				}
			}
		}
		finished++
	}
	return nil
}

// labSettings says what was recorded, as Studio does.
func labSettings(c settings) string {
	n := nativeFields(&c)
	parts := []string{nativeOption(0, *n[0]), nativeOption(1, *n[1]), nativeOption(2, *n[2]), nativeOption(7, *n[7])}
	if c.AudioKbps == 0 {
		parts = append(parts, "no sound")
	}
	return strings.Join(parts, ", ")
}

var spaces = regexp.MustCompile(`\s+`)

func thisPC() (pc labPC) {
	func() {
		defer func() { recover() }()
		a := gpu()
		defer com(a, 2)
		pc.GPU = renderer
		id := syscall.GUID{Data1: 0x54ec77fa, Data2: 0x1377, Data3: 0x44e6, Data4: [8]byte{0x8c, 0x32, 0x88, 0xfd, 0x5f, 0x44, 0xc8, 0x4c}}
		var v uint64
		if int32(com(a, 9, uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&v)))) >= 0 {
			pc.Driver = fmt.Sprintf("%d.%d.%d.%d", v>>48, v>>32&0xffff, v>>16&0xffff, v&0xffff)
		}
	}()
	if pc.GPU == "" {
		pc.GPU = "Unknown graphics card"
	}
	if pc.Driver == "" {
		pc.Driver = "unknown"
	}
	pc.CPU = "Unknown processor"
	c := remuxCommand()
	c.Path, c.Args = join(os.Getenv("SystemRoot"), "System32", "reg.exe"), []string{"reg", "query", `HKLM\HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "/v", "ProcessorNameString"}
	if out, err := c.Output(); err == nil {
		if _, name, ok := strings.Cut(string(out), "REG_SZ"); ok {
			pc.CPU = strings.TrimSpace(spaces.ReplaceAllString(name, " "))
		}
	}
	m := [8]uint64{64}
	kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m[0])))
	pc.Memory = fmt.Sprintf("%.0f GB", math.Ceil(float64(m[1])/(1<<30)))
	var v [71]uint32
	v[0] = 284
	syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetVersion").Call(uintptr(unsafe.Pointer(&v[0])))
	pc.Windows = fmt.Sprintf("Windows build %d", v[3])
	dc, _, _ := user.NewProc("GetDC").Call(0)
	caps := syscall.NewLazyDLL("gdi32.dll").NewProc("GetDeviceCaps")
	cap := func(i uintptr) int { n, _, _ := caps.Call(dc, i); return int(int32(n)) }
	pc.Screen = fmt.Sprintf("%d x %d at %d Hz", cap(118), cap(117), cap(116))
	user.NewProc("ReleaseDC").Call(0, dc)
	pc.Power = "plugged in"
	if battery(false) {
		pc.Power = "on battery"
	}
	return
}

// labCheck proves the measurement against a scene that counts its own frames.
// One arm is made slower on purpose, and PresentMon has to find that out.
func labCheck() error {
	page, err := labRun("scene", labPlan{settle: time.Second, length: 4 * time.Second, self: true})
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(strings.TrimSuffix(page, ".html") + ".json")
	if err != nil {
		return err
	}
	var r labResult
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	truth, ok := got("truth.txt")
	if !ok {
		return errors.New("the scene did not write its own frames")
	}
	var own []labFrame
	last := int64(0)
	var ticks int64
	kernel.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&ticks)))
	for _, line := range strings.Fields(truth) {
		at, _ := strconv.ParseInt(line, 10, 64)
		if last != 0 {
			own = append(own, labFrame{at: last, took: 1000 * float64(at-last) / float64(ticks), gpu: -1, shown: -1, felt: -1})
		}
		last = at
	}
	// The saved blocks leave out their times, so they are kept beside the frames.
	text, _ := got("blocks.txt")
	var spans [][2]int64
	for _, line := range strings.Split(text, "\n") {
		var s [2]int64
		fmt.Sscan(line, &s[0], &s[1])
		spans = append(spans, s)
	}
	expect := r
	expect.Blocks = append([]labBlock(nil), r.Blocks...)
	var log strings.Builder
	for i := range expect.Blocks {
		b := &expect.Blocks[i]
		b.From, b.To = spans[i][0], spans[i][1]
		b.fill(own)
		seen := r.Blocks[i]
		fmt.Fprintf(&log, "round %d %-24s frames %5d of %5d, FPS %.2f of %.2f, low %.2f of %.2f, delay %.2f, busy %.0f, %s %s\n", b.Round, armNames[b.Arm], seen.Frames, b.Frames, seen.FPS, b.FPS, seen.Low1, b.Low1, seen.Delay, seen.GPU, seen.Mode, seen.Problem)
		if seen.Problem == "" && (math.Abs(float64(seen.Frames-b.Frames)) > 2 || math.Abs(seen.FPS/b.FPS-1) > 0.01) {
			err = errors.New("PresentMon and the scene disagree")
		}
	}
	expect.work()
	if len(r.Arms) != 1 || len(expect.Arms) != 1 {
		err = errors.New("not enough rounds")
	} else {
		a, b := r.Arms[0].FPS, expect.Arms[0].FPS
		fmt.Fprintf(&log, "\nslower scene: measured %.2f%% (%.2f to %.2f), true %.2f%%\ncontrol: %.2f%% (%.2f to %.2f), trust %s\n%+v\n\n%s\n", a.Mean, a.Low, a.High, b.Mean, r.Control.Mean, r.Control.Low, r.Control.High, r.Trust, r.PC, r.Short())
		if math.Abs(a.Mean-b.Mean) > 0.5 || !a.sure() || a.Mean > 0 {
			err = errors.New("the slower scene was not measured correctly")
		}
	}
	head := "PASSED\n"
	if err != nil {
		head = "FAILED: " + err.Error() + "\n"
	}
	os.WriteFile("benchmark-check.txt", []byte(head+log.String()), 0600)
	if b, e := os.ReadFile(page); e == nil {
		os.WriteFile("benchmark-check.html", b, 0600)
	}
	if err != nil {
		return fmt.Errorf("%w\n%s", err, log.String())
	}
	return nil
}
