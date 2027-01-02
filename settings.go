package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"time"
)

type settings struct {
	BatterySaver                                                                                         bool
	SaveSound                                                                                            int // Tone after a save attempt.
	Shape                                                                                                int // 0 keeps the captured shape, 3 follows the screen. Others stretch to fill it.
	StorageGB                                                                                            int
	Look                                                                                                 int // 0 dark, 1 light, 2 follows Windows.
	Adaptive                                                                                             int // 0 keeps the selected frame rate.
	BufferMB                                                                                             int
	Updates                                                                                              bool
	Height, FPS, Mbps, Seconds, AudioKbps, Cursor, Encoder, Codec, Source, Mic, Notice, SaveKey, GameKey int
	Folder                                                                                               string
	screen                                                                                               [2]int // Shape of a stretched screen, found when a capture starts.
	desk                                                                                                 desk   // Set when a capture reads the whole screen.
	hook                                                                                                 string // Pipe with raw pictures from the benchmark's own scene.
	hookSize                                                                                             [2]int
	gentle                                                                                               bool // Lets the game's graphics work go first.
	Grab                                                                                                 int  // 0 captures the game window, 1 the whole screen.
}

const autoShape = 3

// desk is the display that whole-screen capture reads, as its graphics card
// numbers it. The zero value means the game's window is captured instead.
type desk struct {
	on              bool
	adapter, output int
	vendor          uint32
}

const nvidiaVendor, amdVendor = 0x10de, 0x1002

// deskEncoders keeps the encoders on the card that owns the display. A picture
// cannot cross to another card without a detour that costs more than it saves.
func deskEncoders(plan []int, vendor uint32) (out []int) {
	for _, e := range plan {
		if e == 0 && vendor == nvidiaVendor || e != 0 && vendor == amdVendor {
			out = append(out, e)
		}
	}
	return
}

var defaults = settings{Height: 720, FPS: 30, Mbps: 4, Seconds: 150, AudioKbps: 128, Notice: 1, SaveSound: 1, Shape: autoShape, SaveKey: 10, GameKey: 9}
var choices = [][]int{{540, 720, 900, 1080, 1440, 0}, {24, 30, 45, 60}, {2, 4, 6, 8, 12, 16, 20}, {15, 30, 60, 90, 120, 150, 180, 300}, {0, 96, 128, 192, 256}, {0, 1}, {0, 1, 2, 3}}

func (c *settings) fields() []*int {
	return []*int{&c.Height, &c.FPS, &c.Mbps, &c.Seconds, &c.AudioKbps, &c.Cursor, &c.Encoder}
}
func (c settings) valid() bool {
	switch c.StorageGB {
	case 0, 5, 10, 25, 50, 100:
	default:
		return false
	}
	if c.BufferMB != 0 && c.BufferMB != 128 && c.BufferMB != 256 && c.BufferMB != 512 && c.BufferMB != 1024 {
		return false
	}
	if c.Look < 0 || c.Look > 2 || c.Grab < 0 || c.Grab > 1 || c.Shape < 0 || c.Shape > autoShape || c.SaveSound < 0 || c.SaveSound >= len(soundNames) || c.Adaptive < 0 || c.Adaptive > 1 || c.Codec < 0 || c.Codec > 1 || c.Source < 0 || c.Source > 1 || c.Mic < 0 || c.Mic > 1 || c.Notice < 0 || c.Notice > 2 || c.SaveKey == 4 || c.SaveKey < 1 || c.SaveKey > 12 || c.GameKey < 1 || c.GameKey > 12 {
		return false
	}
	for i, v := range c.fields() {
		found := false
		for _, n := range choices[i] {
			if n == *v {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func loadSettings(path string) settings {
	c := defaults
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		return defaults
	}
	if e == nil && json.Unmarshal(b, &c) == nil {
		if c.SaveKey == 4 {
			c.SaveKey = 10
		}
		if c.valid() {
			return c
		}
	}
	// An unreadable preferences file must never turn desktop audio on.
	c = defaults
	c.AudioKbps = 0
	return c
}
func (c settings) store(path string) error {
	b, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(path+".tmp", b, 0600); e != nil {
		return e
	}
	return os.Rename(path+".tmp", path)
}

// stretch is the shape the picture is pulled to, or zero to keep it.
func (c settings) stretch() [2]int {
	switch c.Shape {
	case 1:
		return [2]int{16, 9}
	case 2:
		return [2]int{16, 10}
	case autoShape:
		return c.screen
	}
	return [2]int{}
}

// stretchedShape decides whether a display mode fills a panel of another shape.
// scaling is Windows' own setting for the display. The result is the panel's shape.
func stretchedShape(mode, panel [2]int, scaling uint32) [2]int {
	const identity, centered, keepShape = 1, 2, 4
	if mode[0] <= 0 || mode[1] <= 0 || panel[0] <= 0 || panel[1] <= 0 {
		return [2]int{}
	}
	pull := float64(panel[0]*mode[1]) / float64(panel[1]*mode[0])
	if pull > 0.98 && pull < 1.02 || scaling == centered || scaling == keepShape {
		return [2]int{}
	}
	if scaling == identity && panel[0]*9 > panel[1]*17 {
		return [2]int{} // Ultrawide screens usually add bars by themselves.
	}
	return panel
}
func (c settings) bytesPerSecond() int { return (c.Mbps*1000 + c.AudioKbps*(1+c.Mic)) * 125 }

const (
	radeon        = 1
	compatibility = 2
	automatic     = 3
	directAMF     = 4 // Internal fallback only, never persisted.
)

var encoderNames = []string{"NVIDIA NVENC", "AMD Radeon (AMF)", "AMD AMF Compatibility", "Auto"}

// syncVideo puts captured frames on the audio clock. gfxcapture numbers its
// first frame zero however long startup took, while audio counts from origin,
// so sound used to trail the picture by the startup time. The smallest arrival
// delay in the first frames gives the offset. The first picture then fills the
// start, which keeps both tracks beginning at zero.
func syncVideo(fps int, origin time.Time) string {
	delay := fmt.Sprintf("(RTCTIME-%d)/1000000/TB-PTS", origin.UnixMicro())
	return fmt.Sprintf("setpts='st(0,if(eq(N,0),min(%s,15/TB),if(lt(N,30),min(ld(0),%s),ld(0))));max(0,PTS+ld(0))',fps=fps=%d:start_time=0", delay, delay, fps)
}

func (c settings) args(hwnd uintptr, origin time.Time) []string {
	size := ":width=-2:height=-2" // Keep native size, rounding odd edges down for YUV 4:2:0.
	if c.Height != 0 {
		size = fmt.Sprintf(":width=%d:height=%d:resize_mode=scale_aspect", c.Height*16/9, c.Height)
	}
	if to := c.stretch(); to[0] != 0 && c.Height != 0 {
		// Players stretch 4:3 and similar modes on screen, but Windows captures
		// the picture before that. Do the same stretch here, on the GPU.
		wide := to[0] * c.Height / to[1] / 2 * 2
		size = fmt.Sprintf(":width=%d:height=%d:resize_mode=scale", wide, c.Height)
	}
	timing := fmt.Sprintf("setpts=PTS-STARTPTS,fps=%d", c.FPS)
	if c.AudioKbps > 0 {
		timing = syncVideo(c.FPS, origin)
	}
	filter := fmt.Sprintf("gfxcapture=hwnd=%d:max_framerate=%d%s:capture_cursor=%d,%s", hwnd, c.FPS, size, c.Cursor, timing)
	amd := c.Encoder == radeon || c.Encoder == directAMF || c.Encoder == compatibility
	vendor := "0x10de"
	if amd {
		vendor = "0x1002"
	}
	device := "d3d11va=gpu:,vendor_id=" + vendor
	if c.desk.on {
		device = fmt.Sprintf("d3d11va=gpu:%d", c.desk.adapter)
		filter = fmt.Sprintf("ddagrab=output_idx=%d:framerate=%d:draw_mouse=%d,%s,%s", c.desk.output, c.FPS, c.Cursor, timing, c.deskSize())
	} else if c.Encoder == radeon {
		filter += ",scale_d3d11=format=nv12," + gpuColors
	}
	if c.Encoder == compatibility && !c.desk.on {
		filter += ",hwdownload,format=bgra,format=nv12"
	}
	if c.hook != "" {
		filter = fmt.Sprintf("[%d:v]%s", min(c.AudioKbps, 1), timing)
		if c.Height != 0 {
			filter += fmt.Sprintf(",scale=-2:%d", c.Height)
		}
	}
	filter += "[v]"
	dual := c.Mic == 1 && c.AudioKbps > 0
	if dual {
		filter += ";[0:a]asplit=2[x][y];[x]pan=stereo|c0=c0|c1=c1[game];[y]pan=stereo|c0=c2|c1=c3[mic]"
	}
	a := []string{"-hide_banner", "-init_hw_device", device, "-filter_hw_device", "gpu", "-loglevel", "error", "-nostdin"}
	if c.hook != "" {
		a = []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	}
	if c.AudioKbps > 0 {
		a = append(a, "-analyzeduration", "1", "-probesize", "32", "-f", "s16le", "-ar", "48000", "-ac", strconv.Itoa(2+2*c.Mic), "-i", "pipe:0")
	}
	if c.hook != "" {
		a = append(a, "-f", "rawvideo", "-pixel_format", "rgb0", "-video_size", fmt.Sprintf("%dx%d", c.hookSize[0], c.hookSize[1]), "-framerate", strconv.Itoa(c.FPS), "-use_wallclock_as_timestamps", "1", "-i", c.hook)
	}
	if c.Encoder == compatibility {
		// Bound CPU scaling workers on hybrid laptops.
		a = append(a, "-filter_complex_threads", "2")
	}
	a = append(a, "-filter_complex", filter, "-map", "[v]")
	if c.AudioKbps > 0 {
		if dual {
			a = append(a, "-map", "[game]", "-map", "[mic]")
		} else {
			a = append(a, "-map", "0:a")
		}
		a = append(a, "-c:a", "aac", "-b:a", strconv.Itoa(c.AudioKbps)+"k")
	}
	rate := strconv.Itoa(c.Mbps) + "M"
	if amd {
		a = append(a, "-c:v", "h264_amf", "-usage", "lowlatency", "-quality", "speed")
	} else {
		a = append(a, "-c:v", "h264_nvenc", "-preset", "p2", "-tune", "ll")
	}
	a = append(a, "-rc", "cbr", "-b:v", rate, "-maxrate", rate, "-bufsize", rate, "-g", strconv.Itoa(c.FPS), "-bf", "0")
	if c.Codec == 1 {
		for i, v := range a {
			if v == "h264_nvenc" {
				a[i] = "hevc_nvenc"
			}
			if v == "h264_amf" {
				a[i] = "hevc_amf"
			}
		}
	}
	if !amd {
		a = append(a, "-no-scenecut", "1")
	}
	return append(a, "-pat_period", "9999", "-f", "mpegts", "pipe:1")
}

// scale_d3d11 turns RGB into limited-range video but keeps the RGB label.
// Players would then show the wrong colors.
const gpuColors = "setparams=range=tv:colorspace=bt470bg:color_primaries=bt709:color_trc=iec61966-2-1"

// deskSize scales the whole screen on the graphics card. Some AMD drivers refuse
// scale_d3d11, so each AMD encoder gets there another way and one always remains.
func (c settings) deskSize() string {
	tall := "trunc(ih/2)*2"
	if c.Height != 0 {
		tall = strconv.Itoa(c.Height)
	}
	shape := "iw/ih"
	if to := c.stretch(); to[0] != 0 {
		shape = fmt.Sprintf("%d/%d", to[0], to[1])
	}
	wide := fmt.Sprintf("trunc(%s*%s/2)*2", tall, shape)
	switch {
	case c.Encoder == directAMF && c.Height == 0 && shape == "iw/ih":
		return "null" // The encoder takes the screen as it is.
	case c.Encoder == directAMF:
		return fmt.Sprintf("vpp_amf=w=%s:h=%s:format=nv12:color_profile=bt601:out_color_range=studio,", wide, tall) + gpuColors
	case c.Encoder == compatibility:
		return fmt.Sprintf("hwdownload,format=bgra,scale=w=%s:h=%s:out_color_matrix=bt601:out_range=tv,format=nv12,", wide, tall) + gpuColors
	}
	return fmt.Sprintf("scale_d3d11=width=%s:height=%s:format=nv12,", wide, tall) + gpuColors
}

func (c settings) recording() settings {
	c.Folder = ""
	c.SaveKey = 0
	c.GameKey = 0
	c.Notice = 0
	c.SaveSound = 0
	c.Look = 0
	c.Updates = false
	c.StorageGB = 0
	c.BatterySaver = false
	return c
}

func captureName(id int) string {
	if id == directAMF {
		return "AMD AMF (direct)"
	}
	if id == radeon {
		return "AMD AMF (D3D11 NV12)"
	}
	return encoderNames[id]
}

// Owned by the recorder event loop. One recovery trial per buffer avoids
// repeatedly restarting FFmpeg when the selected rate is unsustainable.
type adaptiveRate struct {
	reduced, tried bool
	slow, steady   int
}

func (a *adaptiveRate) fps(c settings) int {
	if c.Adaptive == 0 || !a.reduced {
		return c.FPS
	}
	if c.FPS > 30 {
		return 30
	}
	return 24
}

func (a *adaptiveRate) observe(c settings, speed float64, busy bool) bool {
	if c.Adaptive == 0 || c.FPS <= 24 || busy {
		a.slow, a.steady = 0, 0
		return false
	}
	if speed < 0.80 {
		a.slow++
	} else {
		a.slow = 0
	}
	if speed >= 0.95 {
		a.steady++
	} else {
		a.steady = 0
	}
	switch {
	case !a.reduced && a.slow >= 2:
		a.reduced = true
	case a.reduced && !a.tried && a.steady >= 5:
		a.reduced, a.tried = false, true
	default:
		return false
	}
	a.slow, a.steady = 0, 0
	return true
}
