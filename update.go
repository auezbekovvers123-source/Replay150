package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"
)

const currentVersion = "v0.2.24"
const repository = "auezbekovvers123-source/Replay150"

var versionPattern = regexp.MustCompile(`^v(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})(?:-beta\.([1-9][0-9]{0,7}))?$`)

func version(tag string) [4]int {
	var v [4]int
	m := versionPattern.FindStringSubmatch(tag)
	if m == nil {
		return v
	}
	for i, s := range m[1:] {
		v[i], _ = strconv.Atoi(s)
	}
	if m[4] == "" {
		v[3] = 100000000
	}
	return v
}
func later(a, b string) bool {
	x, y := version(a), version(b)
	// The pre-1.0 reset follows the original Studio 2.1–2.3 previews.
	// Do not offer those binaries as upgrades to a 0.x build.
	if y[0] == 0 && x[0] == 2 && x[1] >= 1 && x[1] <= 3 && x[2] == 0 {
		return false
	}
	for i, n := range x {
		if n != y[i] {
			return n > y[i]
		}
	}
	return false
}

type releaseInfo struct {
	Tag   string `json:"tag_name"`
	Body  string `json:"body"`
	Draft bool   `json:"draft"`
}

var updateFile = regexp.MustCompile("^update-[0-9]+[.]exe$")
var installerURL = regexp.MustCompile(`https://raw\.githubusercontent\.com/` + repository + `/[0-9a-f]{40}/Replay150-Setup\.exe\)`)
var checksum = regexp.MustCompile("(?m)^Installer SHA-256[^\\r\\n]*?\x60([a-f0-9]{64})\x60[ \\t]*\\r?$")

func (r releaseInfo) installer() (string, string, error) {
	link := installerURL.FindString(r.Body)
	hash := checksum.FindStringSubmatch(r.Body)
	if link == "" || hash == nil {
		return "", "", fmt.Errorf("This release has no verifiable installer. Check GitHub Releases.")
	}
	return link[:len(link)-1], hash[1], nil
}

// reply is a response body that knows its size, or -1.
type reply struct {
	io.ReadCloser
	size int64
}

func fetch(ctx context.Context, url string, timeout time.Duration) (*reply, error) {
	client := http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ask, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(ask)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub returned %s", resp.Status)
	}
	return &reply{resp.Body, resp.ContentLength}, nil
}
func verifiedCopy(dst io.Writer, src io.Reader, want string) error {
	const limit = 128 << 20
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if n == 0 || n > limit || hex.EncodeToString(h.Sum(nil)) != want {
		return fmt.Errorf("Installer verification failed. Nothing was installed.")
	}
	return nil
}

// meter reports how much of a download has arrived.
type meter struct {
	in    io.Reader
	done  int64
	total int64
	tell  func(done, total int64)
}

func (m *meter) Read(b []byte) (int, error) {
	n, err := m.in.Read(b)
	m.done += int64(n)
	m.tell(m.done, m.total)
	return n, err
}
func download(ctx context.Context, r releaseInfo, dir string, progress func(done, total int64)) (string, error) {
	url, hash, err := r.installer()
	if err != nil {
		return "", err
	}
	body, err := fetch(ctx, url, 30*time.Minute)
	if err != nil {
		return "", err
	}
	defer body.Close()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "update-*.exe")
	if err != nil {
		return "", err
	}
	err = verifiedCopy(f, &meter{in: body, total: body.size, tell: progress}, hash)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
