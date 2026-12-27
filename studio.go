package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed studio.html
var page []byte

//go:embed geist.woff2
var font []byte

type request struct {
	base  settings
	cfg   settings
	reply chan error
}

var apply = make(chan request)
var studioStatus atomic.Value
var clipName = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}-[0-9]{2}-[0-9]{2}\.[0-9]{3}(-trim-[0-9]+)*\.mp4$`)

func clipFolder(c settings) string {
	if c.Folder != "" {
		return c.Folder
	}
	return clips
}
func studio() (string, error) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return "", e
	}
	var secret [24]byte
	if _, e = rand.Read(secret[:]); e != nil {
		l.Close()
		return "", e
	}
	root := "/" + hex.EncodeToString(secret[:]) + "/"
	host := l.Addr().String()
	base := "http://" + host
	var touched int64 = time.Now().Unix()
	busy := make(chan bool, 1)
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 20 * time.Second}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || !strings.HasPrefix(r.URL.Path, root) || r.Method == "POST" && r.Header.Get("Origin") != base {
			http.NotFound(w, r)
			return
		}
		atomic.StoreInt64(&touched, time.Now().Unix())
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		route := strings.TrimPrefix(r.URL.Path, root)
		if route == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
			return
		}
		if route == "status" {
			json.NewEncoder(w).Encode(studioStatus.Load())
			return
		}
		cfg := loadSettings(join(home, "settings.json"))
		dir := clipFolder(cfg)
		switch route {
		case "geist.woff2":
			w.Header().Set("Content-Type", "font/woff2")
			w.Write(font)
		case "config":
			json.NewEncoder(w).Encode(struct {
				Config  settings
				Choices [][]int
				Path    string
			}{cfg, choices, dir})
		case "apply":
			var body struct {
				Base *settings
				Next settings
			}
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil || body.Base == nil {
				http.Error(w, "Reload Studio to refresh settings.", 409)
				return
			}
			next := body.Next
			if r.Method != "POST" || !next.valid() || next.Mic == 1 && next.AudioKbps == 0 {
				http.Error(w, "Choose an audio bitrate for microphone capture.", 400)
				return
			}
			if next.Folder != "" && (!filepath.IsAbs(next.Folder) || strings.HasPrefix(next.Folder, `\`) || strings.HasPrefix(next.Folder, "//")) {
				http.Error(w, "Use a local drive path.", 400)
				return
			}
			q := request{*body.Base, next, make(chan error, 1)}
			select {
			case apply <- q:
			case <-time.After(5 * time.Second):
				http.Error(w, "Tray busy. Try again.", 503)
				return
			}
			if err := <-q.reply; err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			fmt.Fprint(w, "Settings saved")
		case "list":
			entries, err := os.ReadDir(dir)
			if err != nil {
				http.Error(w, "Cannot read the clips folder. Check Storage.", 400)
				return
			}
			names := []string{}
			for i := len(entries) - 1; i >= 0; i-- {
				if clipName.MatchString(entries[i].Name()) && entries[i].Type().IsRegular() {
					names = append(names, entries[i].Name())
				}
			}
			json.NewEncoder(w).Encode(names)
		case "play", "trim":
			name := r.URL.Query().Get("name")
			if !clipName.MatchString(name) {
				http.NotFound(w, r)
				return
			}
			path := join(dir, name)
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
			if route == "play" {
				http.ServeFile(w, r, path)
				return
			}
			start, e1 := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
			end, e2 := strconv.ParseFloat(r.URL.Query().Get("end"), 64)
			if r.Method != "POST" || e1 != nil || e2 != nil || math.IsNaN(start+end) || start < 0 || end <= start || end > 310 {
				http.Error(w, "Check the start and end times.", 400)
				return
			}
			select {
			case busy <- true:
				defer func() { <-busy }()
			default:
				http.Error(w, "Trim already running", 409)
				return
			}
			out := strings.TrimSuffix(path, ".mp4") + fmt.Sprintf("-trim-%d.mp4", time.Now().UnixMilli())
			cmd := remuxCommand("-nostdin", "-v", "error", "-n", "-ss", fmt.Sprint(start), "-i", path, "-t", fmt.Sprint(end-start), "-map", "0", "-c", "copy", out)
			if err := cmd.Run(); err != nil {
				http.Error(w, "Could not trim this clip.", 500)
				return
			}
			fmt.Fprint(w, "Trimmed copy saved")
		default:
			http.NotFound(w, r)
		}
	})
	go srv.Serve(l)
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for range tick.C {
			if time.Now().Unix()-atomic.LoadInt64(&touched) > 180 {
				srv.Close()
				return
			}
		}
	}()
	return base + root, nil
}

func (q request) commit(current settings, save func(settings) error) error {
	if q.base != current {
		return fmt.Errorf("Settings changed elsewhere. Reload Studio before applying.")
	}
	return save(q.cfg)
}
