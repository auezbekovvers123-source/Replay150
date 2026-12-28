package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var storageLimits = []int{0, 5, 10, 25, 50, 100}
var removeClip = os.Remove

type managedClip struct {
	Name           string
	Size, Modified int64
}

func managedFile(dir, name string) (managedClip, bool) {
	if !clipName.MatchString(name) || strings.Contains(name, "-trim-") || filepath.Base(name) != name {
		return managedClip{}, false
	}
	info, err := os.Lstat(filepath.Join(dir, name))
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return managedClip{}, false
	}
	return managedClip{name, info.Size(), info.ModTime().UnixNano()}, true
}

type clipLedger struct {
	Folder string
	Clips  []managedClip
}

// Only successful app saves get an entry. Never infer ownership from a directory scan.
func maintainClips(index, dir, name string, limit int64, enabled func() bool, protected func(string) bool) (int, error) {
	if limit <= 0 || !enabled() {
		return 0, nil
	}
	latest, ok := managedFile(dir, name)
	if !ok {
		return 0, fmt.Errorf("new clip unavailable")
	}
	ledger := clipLedger{Folder: dir}
	raw, err := os.ReadFile(index)
	if err == nil {
		if json.Unmarshal(raw, &ledger) != nil {
			return 0, fmt.Errorf("invalid cleanup index")
		}
		if ledger.Folder != dir {
			ledger = clipLedger{Folder: dir}
		}
	} else if !os.IsNotExist(err) {
		return 0, err
	}
	total := latest.Size
	var kept, retained []managedClip // Retained clips stay managed but survive this pass.
	for _, c := range ledger.Clips {
		if current, ok := managedFile(dir, c.Name); ok && current == c && !strings.EqualFold(name, c.Name) {
			if protected(c.Name) {
				retained = append(retained, c) // Favorites do not count toward the limit.
				continue
			}
			kept = append(kept, c)
			total += c.Size
		}
	}
	removed := 0
	var failed error
	for total > limit && len(kept) > 0 {
		old := kept[0]
		if !enabled() {
			break
		}
		if protected(old.Name) {
			retained = append(retained, old)
		} else if current, ok := managedFile(dir, old.Name); ok && current == old {
			if err := removeClip(filepath.Join(dir, old.Name)); err != nil {
				// Stay managed and try again after a later save.
				failed = err
				retained = append(retained, old)
				kept = kept[1:]
				continue
			}
			removed++
		}
		total -= old.Size
		kept = kept[1:]
	}
	ledger.Clips = append(append(retained, kept...), latest)
	// Names start with a timestamp, so this restores oldest first.
	sort.Slice(ledger.Clips, func(i, j int) bool { return ledger.Clips[i].Name < ledger.Clips[j].Name })
	data, err := json.Marshal(ledger)
	if err != nil {
		return removed, err
	}
	if err = os.WriteFile(index+".tmp", data, 0600); err != nil {
		return removed, err
	}
	if err = os.Rename(index+".tmp", index); err != nil {
		return removed, err
	}
	return removed, failed
}

func batteryFPS(fps int, enabled, onBattery bool) int {
	if enabled && onBattery && fps > 30 {
		return 30
	}
	return fps
}

func diagnostics(c settings, encoder string, effective, seconds, failures int, paused, active bool, events []string) ([]byte, error) {
	// Whitelist fields. Raw log output may contain paths and window titles.
	return json.MarshalIndent(struct {
		Version, UTC, Encoder                                                                                                       string
		Height, FPS, EffectiveFPS, Mbps, Codec, AudioKbps, Mic, Source, Adaptive, BufferMB, ReplaySeconds, BufferedSeconds, Retries int
		Paused, Capturing, BatterySaver                                                                                             bool
		StorageGB                                                                                                                   int
		Events                                                                                                                      []string
	}{currentVersion, time.Now().UTC().Format(time.RFC3339), encoder, c.Height, c.FPS, effective, c.Mbps, c.Codec, c.AudioKbps, c.Mic, c.Source, c.Adaptive, c.BufferMB, c.Seconds, seconds, failures, paused, active, c.BatterySaver, c.StorageGB, events}, "", "  ")
}
