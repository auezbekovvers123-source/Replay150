//go:build go1.23

package main

import (
	"os"
	"runtime/debug"
)

// keepCrash saves the reason if this process ever crashes.
func keepCrash(path string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err == nil {
		debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close()
	}
}
