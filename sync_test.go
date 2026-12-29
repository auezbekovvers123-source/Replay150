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
		{1080, autoShape, ":width=1920:height=1080:resize_mode=scale:"},
		{720, autoShape, ":width=1280:height=720:resize_mode=scale_aspect:"},
		{0, 0, ":width=-2:height=-2:"},
	} {
		c.Height, c.Shape = x.height, x.shape
		c.screen = [2]int{}
		if x.shape == autoShape && x.height == 1080 {
			c.screen = [2]int{2560, 1440}
		}
		if a := strings.Join(c.args(1, time.Now()), " "); !strings.Contains(a, x.want) {
			t.Fatal(x, a)
		}
	}
	c.Shape = 4
	if c.valid() {
		t.Fatal("unknown shape accepted")
	}
}

func TestStretchedScreenIsRecognized(t *testing.T) {
	hd := [2]int{1920, 1080}
	for _, x := range []struct {
		mode, panel [2]int
		scaling     uint32
		want        bool
	}{
		{[2]int{1280, 960}, hd, 3, true},   // 4:3, stretched by the graphics card.
		{[2]int{1280, 960}, hd, 1, true},   // Stretched by the screen itself.
		{[2]int{1280, 960}, hd, 5, true},   // A setting from the driver.
		{[2]int{1280, 960}, hd, 4, false},  // Black bars.
		{[2]int{1280, 960}, hd, 2, false},  // Small, in the middle.
		{[2]int{1280, 720}, hd, 3, false},  // Same shape.
		{[2]int{1366, 768}, hd, 3, false},  // Nearly the same shape.
		{[2]int{3840, 2160}, hd, 3, false}, // Super resolution.
		{[2]int{1680, 1050}, hd, 3, true},  // 16:10 on 16:9.
		{[2]int{2560, 1440}, [2]int{3440, 1440}, 1, false},
		{[2]int{2560, 1440}, [2]int{3440, 1440}, 3, true},
		{[2]int{}, hd, 3, false},
		{hd, [2]int{}, 3, false},
	} {
		got := stretchedShape(x.mode, x.panel, x.scaling)
		if x.want && got != x.panel || !x.want && got != [2]int{} {
			t.Error(x, got)
		}
	}
}

// Sound moves in small batches to spare the game. Every block must still be
// there in time, from the slowest reading of Windows' own buffer.
func TestBatchedSoundIsComplete(t *testing.T) {
	const step = 10 * time.Millisecond
	if audioPoll%step != 0 || audioFeed%step != 0 || audioPoll+audioFeed >= audioReserve/2 {
		t.Fatal("too close to the reserve")
	}
	for late := time.Duration(0); late <= 60*time.Millisecond; late += step { // A busy PC wakes the reader late.
		var track trackClock
		track.connected(true)
		var sent, read int64
		var block [blockBytes]byte
		writes := 0
		for now := step; now <= 3*time.Second; now += step {
			if (now-late)%audioPoll == 0 && now > late {
				for ; read < int64(now/step); read++ {
					track.put(read*blockFrames, bytes.Repeat([]byte{byte(read + 1), 1, 2, 3}, blockFrames), false)
				}
			}
			if now%audioFeed != 0 {
				continue
			}
			due := dueBlocks(now, sent)
			for i := int64(0); i < due; i++ {
				track.take(block[:])
				if !bytes.Equal(block[:], bytes.Repeat([]byte{byte(sent + 1), 1, 2, 3}, blockFrames)) {
					t.Fatalf("late by %v: block %d is wrong", late, sent)
				}
				sent++
			}
			if due > 0 {
				writes++
			}
		}
		if sent < 280 || writes > 75 {
			t.Fatal(sent, writes)
		}
	}
}
