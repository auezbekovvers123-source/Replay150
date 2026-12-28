package main

import (
	"github.com/getlantern/systray"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

var showPanel = make(chan struct{}, 1)

func signalPanel() {
	select {
	case showPanel <- struct{}{}:
	default:
	}
}
func panelEvent() uintptr {
	h, _, _ := kernel.NewProc("CreateEventW").Call(0, 0, 0, uintptr(unsafe.Pointer(wide("Local\\Replay150ShowStudio"))))
	return h
}
func listenPanel() {
	h := panelEvent()
	if h != 0 {
		go func() {
			for {
				v, _, _ := kernel.NewProc("WaitForSingleObject").Call(h, 0xffffffff)
				if v != 0 {
					return
				}
				signalPanel()
			}
		}()
	}
	if len(os.Args) > 1 && os.Args[1] == "--open" {
		signalPanel()
	}
	go func() {
		for range systray.Activate {
			signalPanel()
		}
	}()
}

const panelClass = "Replay150.NativeStudio"

type panelHost struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *panelHost) close() {
	if p.cmd != nil {
		p.cmd.Process.Kill()
		<-p.done
		p.cmd = nil
	}
}

// tail keeps the first part of the window's error output. A Go crash starts with its cause.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p[:min(len(p), 64<<10-len(t.b))]...)
	return len(p), nil
}

func (p *panelHost) open() error {
	if p.cmd != nil {
		select {
		case <-p.done:
			p.cmd = nil
		default:
			w, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(wide(panelClass))), 0)
			if w != 0 {
				user.NewProc("ShowWindow").Call(w, 9)
				user.NewProc("SetForegroundWindow").Call(w)
			}
			return nil
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	c := exec.Command(exe, "--native-studio")
	input, err := c.StdinPipe()
	if err != nil {
		return err
	}
	output, err := c.StdoutPipe()
	if err != nil {
		input.Close()
		return err
	}
	trouble := &tail{}
	c.Stderr = trouble
	if err = c.Start(); err != nil {
		input.Close()
		output.Close()
		return err
	}
	done := make(chan struct{})
	p.cmd = c
	p.done = done
	go func() {
		if c.Wait() != nil && len(trouble.b) > 0 { // The window crashed. Keep the reason on this PC.
			os.WriteFile(join(home, "studio-crash.txt"), trouble.b, 0600)
		}
		close(done)
	}()
	go servePanel(output, input, desktopRequests, done)
	return nil
}
func wakePanel() {
	h := panelEvent()
	if h != 0 {
		kernel.NewProc("SetEvent").Call(h)
		syscall.CloseHandle(syscall.Handle(h))
	}
}
