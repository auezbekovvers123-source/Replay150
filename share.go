package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Discord takes files up to 20 MB without Nitro. The copy stays a little below.
const (
	shareLimit = 20_000_000
	shareAim   = 18_800_000
	shareKeep  = 24 * time.Hour // Discord reads a pasted file until it is sent.
)

// sharePlan is how a clip gets under the limit.
type sharePlan struct {
	kbps, height, fps int // Video. Zero kbps keeps the picture as it is.
	sound             int
}

func planShare(size int64, whole, length, fps float64, h264 bool) sharePlan {
	if h264 && float64(size)*length/whole*1.02 < shareAim {
		return sharePlan{}
	}
	p := sharePlan{sound: 128, height: 1080, fps: 60}
	total := shareAim * 8 / 1000 / length
	if total < 1500 {
		p.sound = 96
	}
	if total < 600 {
		p.sound = 64
	}
	p.kbps = min(int(total)-p.sound-8, 12000) // The file itself needs a little too.
	switch {
	case p.kbps < 800:
		p.height, p.fps = 480, 30
	case p.kbps < 1600:
		p.height, p.fps = 540, 30
	case p.kbps < 3000:
		p.height, p.fps = 720, 30
	case p.kbps < 6000:
		p.height = 720
	}
	if fps > 0 && fps < float64(p.fps)+1 {
		p.fps = 0 // Already slow enough.
	}
	return p
}

func shareArgs(path, out string, start, length float64, p sharePlan) []string {
	a := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-progress", "pipe:1", "-ss", seconds(start), "-i", path, "-t", seconds(length)}
	// Only what the player plays by default. A microphone track stays private.
	a = append(a, "-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1")
	if p.kbps == 0 {
		a = append(a, "-c", "copy")
	} else {
		filter := fmt.Sprintf("scale=trunc(iw*sar/2)*2:ih,setsar=1,scale=-2:trunc(min(%d\\,ih)/2)*2", p.height)
		if p.fps > 0 {
			filter = fmt.Sprintf("fps=%d,", p.fps) + filter
		}
		rate := func(part float64) string { return strconv.Itoa(int(float64(p.kbps)*part)) + "k" }
		a = append(a, "-vf", filter, "-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
			"-b:v", rate(1), "-maxrate", rate(1.4), "-bufsize", rate(2), "-c:a", "aac", "-b:a", strconv.Itoa(p.sound)+"k", "-ac", "2")
	}
	return append(a, "-movflags", "+faststart", "-f", "mp4", out)
}

// shareName is the file name that people in the chat see.
func shareName(label string) string {
	s := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return -1
		}
		return r
	}, label)
	r := []rune(strings.Trim(s, ". "))
	s = strings.Trim(string(r[:min(len(r), 60)]), ". ")
	if s == "" {
		s = "Replay"
	}
	return "PlayItBack " + s + ".mp4" // The prefix also keeps names such as CON safe.
}

// shareClip writes a copy that fits. An end of zero means the whole clip.
func shareClip(ctx context.Context, path, dir, name string, start, end float64, command func(context.Context, ...string) *exec.Cmd, progress func(float32)) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", errors.New("This clip was moved or deleted.")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range old {
		if i, err := os.Stat(f); err == nil && time.Since(i.ModTime()) > shareKeep {
			os.RemoveAll(f)
		}
	}
	text, _ := command(ctx, "-nostdin", "-hide_banner", "-i", path).CombinedOutput()
	facts, err := readFacts(string(text))
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", err
	}
	if end <= 0 || end > facts.seconds {
		end = facts.seconds
	}
	length := end - start
	if start < 0 || length < 0.1 {
		return "", errors.New("Choose a longer part of the clip.")
	}
	// Each copy has its own folder, so an earlier one that is still uploading stays whole.
	own, err := os.MkdirTemp(dir, "clip-")
	if err != nil {
		return "", err
	}
	out := filepath.Join(own, name)
	whole := start == 0 && end == facts.seconds
	plan := planShare(info.Size(), facts.seconds, length, facts.fps, whole && strings.Contains(string(text), "Video: h264"))
	for try := 0; ; try++ {
		if err = runShare(ctx, command(ctx, shareArgs(path, out, start, length, plan)...), length, progress); err != nil {
			break
		}
		made, e := os.Stat(out)
		if e != nil {
			err = e
			break
		}
		if made.Size() < shareLimit {
			return out, nil
		}
		if try == 2 {
			err = errors.New("This clip is too long for Discord. Trim it first.")
			break
		}
		if plan.kbps == 0 {
			plan = planShare(1<<40, facts.seconds, length, facts.fps, false)
		} else {
			plan.kbps = int(float64(plan.kbps) * shareAim / float64(made.Size()) * 0.95)
		}
	}
	os.RemoveAll(own)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return "", err
}

func runShare(ctx context.Context, c *exec.Cmd, length float64, progress func(float32)) error {
	var said tail
	c.Stderr = &said
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		if v, ok := strings.CutPrefix(lines.Text(), "out_time_us="); ok {
			if us, err := strconv.ParseFloat(v, 64); err == nil {
				progress(float32(min(max(us/1e6/length, 0), 1)))
			}
		}
	}
	if err := c.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if text := strings.TrimSpace(said.String()); text != "" {
			return fmt.Errorf("The copy could not be made. %.300s", text)
		}
		return fmt.Errorf("The copy could not be made. %v", err)
	}
	return nil
}
