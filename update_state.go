package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// updater finds and downloads new versions for Studio. Installing is a separate,
// explicit step.
type updater struct {
	mu      sync.Mutex
	state   updateState
	release releaseInfo
	path    string
	cancel  context.CancelFunc
	dir     string
}
type updateState struct {
	Stage       string   // "", checking, current, available, downloading, ready, installing or failed.
	Tag         string   `json:",omitempty"`
	Notes       []string `json:",omitempty"`
	Problem     string   `json:",omitempty"`
	Done, Total int64
	Asked       bool // The person asked, so Studio shows the answer.
}

func (u *updater) look() updateState { u.mu.Lock(); defer u.mu.Unlock(); return u.state }
func (u *updater) set(f func(*updateState)) {
	u.mu.Lock()
	f(&u.state)
	u.mu.Unlock()
}

// begin moves to a working stage, unless something is already running.
func (u *updater) begin(stage string, asked bool) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if asked {
		u.state.Asked = true
	}
	switch u.state.Stage {
	case "checking", "downloading", "ready", "installing":
		return false
	}
	u.state.Stage, u.state.Problem, u.state.Done, u.state.Total = stage, "", 0, 0
	return true
}

func newestRelease(in io.Reader) (releaseInfo, error) {
	var releases []releaseInfo
	best := releaseInfo{Tag: currentVersion}
	if err := json.NewDecoder(io.LimitReader(in, 4<<20)).Decode(&releases); err != nil {
		return best, err
	}
	for _, r := range releases {
		if !r.Draft && later(r.Tag, best.Tag) {
			best = r
		}
	}
	return best, nil
}

// highlights are the first few bullet points of the release notes, in plain text.
func (r releaseInfo) highlights() []string {
	var list []string
	for _, line := range strings.Split(r.Body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "- ") || len(list) == 4 {
			continue
		}
		line = strings.ReplaceAll(line[2:], "`", "")
		if bold := strings.SplitN(line, "**", 3); len(bold) == 3 && bold[0] == "" {
			line = bold[1]
		}
		line = strings.ReplaceAll(line, "**", "")
		line, _, _ = strings.Cut(line, ". ")
		if line = strings.TrimSuffix(cleanTitle(line), "."); line != "" {
			list = append(list, line)
		}
	}
	return list
}

// check asks GitHub. It returns the new version's tag, if there is one.
func (u *updater) check() string {
	body, err := fetch(context.Background(), "https://api.github.com/repos/"+repository+"/releases?per_page=30", 15*time.Second)
	var best releaseInfo
	if err == nil {
		best, err = newestRelease(body)
		body.Close()
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		u.state.Stage, u.state.Problem = "failed", "GitHub could not be reached. Check your connection and try again."
		return ""
	}
	if best.Tag == currentVersion {
		u.state.Stage = "current"
		return ""
	}
	u.release = best
	u.state.Stage, u.state.Tag, u.state.Notes = "available", best.Tag, best.highlights()
	return best.Tag
}

// get downloads the version that check found and verifies it.
func (u *updater) get() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	u.mu.Lock()
	release := u.release
	u.cancel = cancel
	u.mu.Unlock()
	path, err := download(ctx, release, u.dir, func(done, total int64) {
		u.set(func(s *updateState) { s.Done, s.Total = done, total })
	})
	u.mu.Lock()
	defer u.mu.Unlock()
	u.cancel = nil
	switch {
	case ctx.Err() != nil:
		if err == nil {
			os.Remove(path)
		}
		u.state.Stage = "available"
	case err != nil:
		u.state.Stage, u.state.Problem = "failed", err.Error()
	default:
		u.state.Stage, u.path = "ready", path
	}
}
func (u *updater) stop() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.cancel != nil {
		u.cancel()
	}
}
