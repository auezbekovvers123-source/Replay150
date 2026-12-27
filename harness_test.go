//go:build !windows

package main

import (
	"os/exec"
	"path/filepath"
)

var home = "."
var clips = home
var join = filepath.Join

func remuxCommand(a ...string) *exec.Cmd { return exec.Command("ffmpeg", a...) }
