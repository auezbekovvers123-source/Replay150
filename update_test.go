package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

func TestUpdateVersion(t *testing.T) {
	for _, tag := range []string{"v3.5.1-beta.1", "v3.5.1", "v3.6.0", "v4.0.0"} {
		if !later(tag, currentVersion) {
			t.Fatal(tag)
		}
	}
	for _, tag := range []string{"v2.1.0-beta.1", "v2.2.0-beta.1", "v2.3.0-beta.1", currentVersion, "v3.4.0", "v3.3.1", "v3.3.0", "v3.2.0", "v3.1.2", "v3.1.1", "v3.1.0", "v3.0.0", "v0.2.24", "v0.2.23", "v0.2.22", "v0.2.21", "v0.2.20", "v0.2.19", "v0.2.18", "v0.2.17", "v0.2.16", "v0.2.15", "v0.2.14", "v0.2.13", "v0.2.12", "v0.2.11", "v0.2.10", "v0.2.9", "v0.2.4-beta.3", "v3.0.0-x", "v3.0.0-beta.01"} {
		if later(tag, currentVersion) {
			t.Fatal(tag)
		}
	}
}
func TestInstallerVerification(t *testing.T) {
	hash := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	link := "https://raw.githubusercontent.com/" + repository + "/" + strings.Repeat("a", 40) + "/Replay150-Setup.exe"
	r := releaseInfo{Body: "[Download](" + link + ")\r\nInstaller SHA-256 for beta — \x60" + hash + "\x60\r\n"}
	url, want, e := r.installer()
	if e != nil || url != link || want != hash {
		t.Fatal(e)
	}
	if verifiedCopy(io.Discard, strings.NewReader("abc"), want) != nil || verifiedCopy(io.Discard, strings.NewReader("bad"), want) == nil {
		t.Fatal("integrity")
	}
	r.Body = strings.ReplaceAll(r.Body, repository, "other/project")
	if _, _, e = r.installer(); e == nil {
		t.Fatal("foreign repository accepted")
	}
}

func TestReleaseNotesBecomeHighlights(t *testing.T) {
	r := releaseInfo{Body: "[Download](x)\r\n\r\n### Title\r\n- **Clips move instantly.** Long story. More.\r\n- Plain `thing` works. And more\r\n\r\nText\r\n- **a**\n- b\n- c\n"}
	if got := strings.Join(r.highlights(), "|"); got != "Clips move instantly|Plain thing works|a|b" {
		t.Fatal(got)
	}
	best, err := newestRelease(strings.NewReader(`[{"tag_name":"v9.9.0","draft":true},{"tag_name":"v9.8.0"},{"tag_name":"v9.7.0"}]`))
	if err != nil || best.Tag != "v9.8.0" {
		t.Fatal(best, err)
	}
}
func TestUpdaterRunsOneThingAtATime(t *testing.T) {
	u := &updater{}
	if !u.begin("checking", false) || u.begin("downloading", false) || u.begin("checking", true) || !u.look().Asked {
		t.Fatal("overlap", u.look())
	}
	u.set(func(s *updateState) { s.Stage = "available" })
	if !u.begin("downloading", false) || u.begin("checking", false) {
		t.Fatal("download")
	}
	var seen int64
	verifiedCopy(io.Discard, &meter{in: strings.NewReader("abcdef"), total: 6, tell: func(done, total int64) { seen = done }}, "")
	if seen != 6 {
		t.Fatal(seen)
	}
}

// The program's icon and version details are made by assets/make_icons.py.
func TestIconsMatchVersion(t *testing.T) {
	b, err := os.ReadFile("rsrc_windows_amd64.syso")
	wide := []byte{}
	for _, c := range "\x00" + strings.TrimPrefix(currentVersion, "v") + "\x00" {
		wide = append(wide, byte(c), 0)
	}
	if err != nil || !bytes.Contains(b, wide) {
		t.Fatal("run python3 assets/make_icons.py after a version change", err)
	}
	for _, size := range []int{16, 32, 48, 256} {
		if data, n := iconImage(logoIcon, size); n != size || !bytes.Contains(b, data) {
			t.Fatal(size, n)
		}
	}
	if p := logo(); p.w != 256 || p.pix[3] != 0 || p.pix[(128*256+128)*4+3] != 255 {
		t.Fatal("logo has no clear corners")
	}
}
