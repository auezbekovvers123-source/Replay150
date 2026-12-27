//go:build ignore

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
)

func main() {
	f, e := os.Open(os.Args[1])
	if e != nil {
		panic(e)
	}
	var r ring
	if r.read(f) != io.EOF || len(r.chunks) != 150 {
		panic("buffer")
	}
	if e = r.save(os.Args[2], func(args ...string) *exec.Cmd { return exec.Command("ffmpeg", args...) }); e != nil {
		panic(e)
	}
	fmt.Println("saved", len(r.chunks))
}
