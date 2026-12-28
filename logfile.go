package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// capture.log keeps the history of every capture on this PC, across retries and
// restarts. At the limit the old half moves to capture.old.log.
const logLimit = 512 << 10

var logLock sync.Mutex
var logPath = filepath.Join(home, "capture.log")

func writeLog(format string, args ...any) {
	logLock.Lock()
	defer logLock.Unlock()
	if info, err := os.Stat(logPath); err == nil && info.Size() > logLimit {
		os.Rename(logPath, logPath[:len(logPath)-len(".log")]+".old.log")
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s  %s\r\n", time.Now().Format("2006-01-02 15:04:05.000"), fmt.Sprintf(format, args...))
}

// tail keeps the first part of a process's error output, where the cause is.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p[:min(len(p), 16<<10-len(t.b))]...)
	return len(p), nil
}
func (t *tail) String() string { t.mu.Lock(); defer t.mu.Unlock(); return string(t.b) }
