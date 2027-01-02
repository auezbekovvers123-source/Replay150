package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Many laptops have two graphics cards. The screen belongs to the built-in one, but
// a program that Windows runs on the fast card is told otherwise, and capturing the
// whole screen then fails by design. Windows keeps a choice per program for this, the
// same one as Settings > System > Display > Graphics. Only PlayItBack's own two
// programs get it, and a choice for the fast card that is already there stays.

const cardKey = `Software\Microsoft\DirectX\UserGpuPreferences`

var cardChoice = regexp.MustCompile(`GpuPreference=\d+;?`)

func twoCards() bool {
	detectOnce.Do(detectGPUs)
	return nvidia && amdGPU
}

var screenCard = sync.OnceValue(func() string {
	reg := syscall.NewLazyDLL("advapi32.dll")
	for _, program := range []string{installed, engine} {
		var b [512]uint16
		size := uint32(len(b) * 2)
		old := ""
		if r, _, _ := reg.NewProc("RegGetValueW").Call(0x80000001, uintptr(unsafe.Pointer(wide(cardKey))), uintptr(unsafe.Pointer(wide(program))), 2, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&size))); r == 0 {
			old = syscall.UTF16ToString(b[:])
		}
		if strings.Contains(old, "GpuPreference=1;") {
			continue
		}
		if strings.Contains(old, "GpuPreference=2") {
			return "Windows is set to run PlayItBack on the fast graphics card. Choose Power saving for it in Windows Settings, System, Display, Graphics"
		}
		text := syscall.StringToUTF16("GpuPreference=1;" + cardChoice.ReplaceAllString(old, ""))
		if r, _, _ := reg.NewProc("RegSetKeyValueW").Call(0x80000001, uintptr(unsafe.Pointer(wide(cardKey))), uintptr(unsafe.Pointer(wide(program))), 1, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)*2)); r != 0 {
			return "Windows did not accept the graphics card for whole screen capture"
		}
		writeLog("whole screen: %s now runs on the card that drives the screen", program)
	}
	return ""
})

// findDesk is deskFor on PCs with one card. With two, a fresh copy of this program
// looks, because Windows fixes the answer when a program starts.
func findDesk(hwnd uintptr) (desk, string) {
	d, why := deskFor(hwnd)
	if !d.on || !twoCards() {
		return d, why
	}
	if why := screenCard(); why != "" {
		return desk{}, why
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	c := exec.CommandContext(ctx, installed, "--screen", fmt.Sprint(hwnd))
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := c.Output()
	var answer screenAnswer
	if err != nil || json.Unmarshal(out, &answer) != nil {
		return desk{}, "Windows did not say which graphics card drives this screen"
	}
	return desk{answer.On, answer.Adapter, answer.Output, answer.Vendor}, answer.Why
}

type screenAnswer struct {
	On              bool
	Adapter, Output int
	Vendor          uint32
	Why             string
}

func answerScreen(text string) {
	var hwnd uintptr
	fmt.Sscan(text, &hwnd)
	d, why := deskFor(hwnd)
	json.NewEncoder(os.Stdout).Encode(screenAnswer{d.on, d.adapter, d.output, d.vendor, why})
}

// measured is what cost less on this PC in the benchmark.
type measured struct {
	Encoder      int // -1 when no card was better.
	Cards        []string
	Driver       string `json:",omitempty"`
	GentleWindow bool   // Letting the game's graphics work go first was better here.
	GentleScreen bool
	known        bool
}

func (m measured) gentle(screen bool) bool {
	return m.known && (screen && m.GentleScreen || !screen && m.GentleWindow)
}

var measuredFile = join(home, "encoder.json")

func ownCards() []string {
	detectOnce.Do(detectGPUs)
	list := slices.Clone(adapters)
	slices.Sort(list)
	return slices.Compact(list)
}
func keepMeasured(m measured) error {
	m.Cards = ownCards()
	b, _ := json.Marshal(m)
	return os.WriteFile(measuredFile, b, 0600)
}

// readMeasured forgets results from other graphics cards.
func readMeasured() measured {
	none := measured{Encoder: -1}
	m := none
	b, err := os.ReadFile(measuredFile)
	if err != nil || json.Unmarshal(b, &m) != nil || !slices.Equal(m.Cards, ownCards()) || m.Encoder < -1 || m.Encoder > directAMF || m.Encoder == automatic {
		return none
	}
	m.known = true
	return m
}
