//go:build !windows

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A flash and a beep happen at the same moment while video starts late,
// as it does when Windows capture needs time to open.
func TestLateVideoStaysInSync(t *testing.T) {
	const w, fps, rate = 64, 30, 48000
	const event = 2 * time.Second
	for _, late := range []time.Duration{0, 800 * time.Millisecond} {
		dir := t.TempDir()
		sound := make([]byte, 3*rate*2)
		for i := 2 * rate * 2; i < len(sound); i += 4 {
			sound[i+1], sound[i+3] = 0x40, 0xc0
		}
		pcm, out := filepath.Join(dir, "a.pcm"), filepath.Join(dir, "out.mkv")
		if err := os.WriteFile(pcm, sound, 0600); err != nil {
			t.Fatal(err)
		}
		r, video, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		origin := time.Now()
		c := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "s16le", "-ar", "48000", "-ac", "1", "-i", pcm,
			"-probesize", "32", "-analyzeduration", "1", "-f", "rawvideo", "-pix_fmt", "gray", "-s", "64x64", "-r", "30", "-i", "pipe:3",
			"-filter_complex", "[1:v]"+syncVideo(fps, origin)+"[v]", "-map", "[v]", "-map", "0:a", "-c:v", "ffv1", "-c:a", "pcm_s16le", out)
		c.ExtraFiles = []*os.File{r}
		var stderr bytes.Buffer
		c.Stderr = &stderr
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		r.Close()
		time.Sleep(time.Until(origin.Add(late)))
		tick := time.NewTicker(time.Second / fps)
		for time.Since(origin) < 3*time.Second {
			shade := byte(0)
			if time.Since(origin) >= event {
				shade = 255
			}
			if _, err := video.Write(bytes.Repeat([]byte{shade}, w*w)); err != nil {
				t.Fatal(err, stderr.String())
			}
			<-tick.C
		}
		tick.Stop()
		video.Close()
		if err := c.Wait(); err != nil {
			t.Fatal(err, stderr.String())
		}
		frames, err := exec.Command("ffmpeg", "-v", "error", "-i", out, "-map", "0:v", "-pix_fmt", "gray", "-f", "rawvideo", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		flash := -1
		for i := 0; i < len(frames)/(w*w); i++ {
			if frames[i*w*w] > 128 {
				flash = i
				break
			}
		}
		gap := time.Duration(flash)*time.Second/fps - event
		t.Logf("video %v late: flash is %v from the beep", late, gap)
		if flash < 0 || gap < -70*time.Millisecond || gap > 100*time.Millisecond {
			t.Fatal("audio and video are out of sync")
		}
	}
}

func TestStretchedPicture(t *testing.T) {
	c := defaults
	for _, x := range []struct {
		height, shape int
		want          string
	}{
		{720, 0, ":width=1280:height=720:resize_mode=scale_aspect:"},
		{1080, 1, ":width=1920:height=1080:resize_mode=scale:"},
		{1080, 2, ":width=1728:height=1080:resize_mode=scale:"},
		{720, 2, ":width=1152:height=720:resize_mode=scale:"},
		{0, 0, ":width=-2:height=-2:"},
	} {
		c.Height, c.Shape = x.height, x.shape
		if a := strings.Join(c.args(1, time.Now()), " "); !strings.Contains(a, x.want) {
			t.Fatal(x, a)
		}
	}
	c.Shape = 3
	if c.valid() {
		t.Fatal("unknown shape accepted")
	}
}
