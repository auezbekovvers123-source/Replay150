package main

import (
	"io"
	"strings"
	"testing"
)

func TestUpdateVersion(t *testing.T) {
	for _, tag := range []string{"v0.2.20-beta.1", "v0.2.20", "v0.3.0", "v1.0.0"} {
		if !later(tag, currentVersion) {
			t.Fatal(tag)
		}
	}
	for _, tag := range []string{"v2.1.0-beta.1", "v2.2.0-beta.1", "v2.3.0-beta.1", currentVersion, "v0.2.18", "v0.2.17", "v0.2.16", "v0.2.15", "v0.2.14", "v0.2.13", "v0.2.12", "v0.2.11", "v0.2.10", "v0.2.9", "v0.2.4-beta.3", "v3.0.0-x", "v3.0.0-beta.01"} {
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
