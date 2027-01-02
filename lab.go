package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The benchmark compares playing with and without recording. Every round runs
// each arm once. "Nothing" runs twice, so the report can show how much two
// identical tests differ on this PC. Anything smaller than that is not a result.
const (
	armOff = iota
	armOffAgain
	armWindow
	armScreen
	armOther  // Game window again, with the other graphics card.
	armGentle // The best method, with the game's graphics work first.
	armHook   // Copied inside the test scene, as a game hook does.
)

var armNames = [...]string{"Nothing recording", "Nothing recording, again", "Game window", "Whole screen", "Game window", "Game first", "Hook inside the scene"}

// labOrder gives a balanced order for each round, so warming up, other programs
// and what came just before affect every arm equally.
func labOrder(arms []int) [][]int {
	var plan [][]int
	switch len(arms) {
	case 4:
		plan = [][]int{{0, 1, 3, 2}, {1, 2, 0, 3}, {2, 3, 1, 0}, {3, 0, 2, 1}}
	case 3:
		plan = [][]int{{0, 1, 2}, {2, 1, 0}, {1, 2, 0}, {0, 2, 1}, {2, 0, 1}, {1, 0, 2}}
	case 5: // Every arm follows every other one equally often.
		for n := range 5 {
			row, back := make([]int, 5), make([]int, 5)
			for i, first := range []int{0, 1, 4, 2, 3} {
				row[i], back[4-i] = (first+n)%5, (first+n)%5
			}
			plan = append(plan, row, back)
		}
	default:
		return nil
	}
	var out [][]int
	times := 2
	if len(arms) == 5 {
		times = 1
	}
	for range times {
		for _, row := range plan {
			order := make([]int, len(row))
			for i, n := range row {
				order[i] = arms[n]
			}
			out = append(out, order)
		}
	}
	return out
}

// labFrame is one frame as PresentMon saw it. Unknown times are negative.
type labFrame struct {
	at                     int64 // Performance counter when work on it began.
	took, gpu, shown, felt float64
	mode                   string
}

// readFrames reads PresentMon's file and keeps the window that drew the most.
func readFrames(src io.Reader) ([]labFrame, error) {
	r := csv.NewReader(src)
	r.FieldsPerRecord, r.ReuseRecord = -1, true
	head, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("PresentMon wrote no frames")
	}
	col := map[string]int{}
	for i, name := range head {
		col[strings.TrimPrefix(strings.TrimSpace(name), "\ufeff")] = i
	}
	for _, name := range []string{"SwapChainAddress", "CPUStartQPC", "FrameTime"} {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("PresentMon did not report %s", name)
		}
	}
	chains := map[string][]labFrame{}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(row) < len(head) {
			continue // The last line can be cut short.
		}
		num := func(name string) float64 {
			i, ok := col[name] // Only frame times are always there.
			if !ok {
				return -1
			}
			v, err := strconv.ParseFloat(strings.TrimSpace(row[i]), 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return -1
			}
			return v
		}
		mode := ""
		if i, ok := col["PresentMode"]; ok {
			mode = strings.Clone(row[i])
		}
		at, err := strconv.ParseInt(strings.TrimSpace(row[col["CPUStartQPC"]]), 10, 64)
		f := labFrame{at, num("FrameTime"), num("GPUBusy"), num("DisplayLatency"), num("AllInputToPhotonLatency"), mode}
		if err != nil || f.took <= 0 {
			continue
		}
		key := strings.Clone(row[col["SwapChainAddress"]])
		chains[key] = append(chains[key], f)
	}
	var best []labFrame
	for _, c := range chains {
		if len(c) > len(best) {
			best = c
		}
	}
	if len(best) == 0 {
		return nil, fmt.Errorf("PresentMon wrote no frames")
	}
	sort.SliceStable(best, func(i, j int) bool { return best[i].at < best[j].at })
	return best, nil
}

// labBlock is one stretch of play with one arm.
type labBlock struct {
	Round, Arm    int
	From, To      int64 `json:"-"`
	Frames        int
	FPS, Low1     float64
	Delay, Input  float64 // Milliseconds. Negative when Windows did not say.
	GPU           float64 // Share of the time the game kept the graphics card busy.
	Speed         float64 // Seconds recorded per second. Below 1 the recording falls behind.
	Mode, Problem string
}

func middleOf(v []float64) float64 {
	if len(v) == 0 {
		return -1
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

func (b *labBlock) fill(all []labFrame) {
	i := sort.Search(len(all), func(i int) bool { return all[i].at >= b.From })
	j := sort.Search(len(all), func(i int) bool { return all[i].at >= b.To })
	b.Frames = j - i
	if b.Problem == "" && b.Frames < 100 {
		b.Problem = "Too few frames"
	}
	if b.Frames == 0 {
		return
	}
	var took, shown, felt []float64
	sum, busy := 0.0, 0.0
	modes := map[string]int{}
	for _, f := range all[i:j] {
		took = append(took, f.took)
		sum += f.took
		busy += max(f.gpu, 0)
		if f.shown > 0 {
			shown = append(shown, f.shown)
		}
		if f.felt > 0 {
			felt = append(felt, f.felt)
		}
		modes[f.mode]++
		if n := modes[f.mode]; n > modes[b.Mode] || b.Mode == "" {
			b.Mode = f.mode
		}
	}
	sort.Float64s(took)
	n := (len(took) + 99) / 100
	slow := 0.0
	for _, v := range took[len(took)-n:] {
		slow += v
	}
	b.FPS, b.Low1, b.GPU = 1000*float64(len(took))/sum, 1000*float64(n)/slow, 100*busy/sum
	b.Delay, b.Input = -1, -1
	if len(shown) >= 50 {
		b.Delay = middleOf(shown)
	}
	if len(felt) >= 20 {
		b.Input = middleOf(felt)
	}
}

// effect is a difference with the range that holds the true value in 95 of 100 tests.
type effect struct {
	Mean, Low, High float64
	Rounds          int
}

func (e effect) known() bool { return e.Rounds >= 4 }
func (e effect) sure() bool  { return e.known() && (e.Low > 0 || e.High < 0) }

// half is half the width of the range.
func (e effect) half() float64 { return (e.High - e.Low) / 2 }

// student holds the 97.5% points of Student's t for 1 to 15 degrees of freedom.
var student = [...]float64{0, 12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262, 2.228, 2.201, 2.179, 2.160, 2.145, 2.131}

func estimate(v []float64) effect {
	n := len(v)
	if n < 2 {
		return effect{Rounds: n}
	}
	mean, spread := 0.0, 0.0
	for _, x := range v {
		mean += x / float64(n)
	}
	for _, x := range v {
		spread += (x - mean) * (x - mean)
	}
	reach := student[min(n-1, len(student)-1)] * math.Sqrt(spread/float64(n-1)/float64(n))
	return effect{mean, mean - reach, mean + reach, n}
}

type labPC struct{ GPU, Driver, CPU, Memory, Windows, Screen, Power string }

// labResult is what the benchmark saves. It holds no names, paths or clips.
type labResult struct {
	Format            int
	Version, Date     string
	Kind, Game        string // Kind is "game" or "scene".
	PC                labPC
	Recording         string
	Load              float64 `json:",omitempty"` // How much the test scene draws, set so each PC starts near 200 FPS.
	Skipped           []string
	Using             [len(armNames)]string // The graphics card that recorded.
	Encoders          [len(armNames)]int
	GentleOf          int    // The method that armGentle repeats.
	Advice            string `json:",omitempty"`
	Blocks            []labBlock
	FPS, Low1         float64
	Delay, Input      float64
	Control, ControlD effect // Two identical tests. FPS in percent, then delay in milliseconds.
	Arms              []labArm
	Capped            bool
	Plain             bool // Windows did not say when frames reached the screen.
	Trust             string
}
type labArm struct {
	Arm                     int
	Name, Mode, OffMode     string
	Speed                   float64
	FPS, Low1, Delay, Input effect // FPS and lows in percent, the rest in milliseconds.
}

// between compares arms inside each round. Only rounds where all of them worked count.
func (r *labResult) between(a, b []int, value func(labBlock) float64, percent bool) effect {
	rounds := map[int]map[int]float64{}
	last := 0
	for _, x := range r.Blocks {
		if v := value(x); x.Problem == "" && v > 0 {
			if rounds[x.Round] == nil {
				rounds[x.Round] = map[int]float64{}
			}
			rounds[x.Round][x.Arm] = v
			last = max(last, x.Round)
		}
	}
	var out []float64
next:
	for n := 0; n <= last; n++ {
		var sides [2]float64
		for i, side := range [][]int{a, b} {
			for _, arm := range side {
				v, ok := rounds[n][arm]
				if !ok {
					continue next
				}
				sides[i] += v / float64(len(side))
			}
		}
		if percent {
			out = append(out, 100*(sides[1]/sides[0]-1))
		} else {
			out = append(out, sides[1]-sides[0])
		}
	}
	return estimate(out)
}

func blockFPS(b labBlock) float64   { return b.FPS }
func blockLow(b labBlock) float64   { return b.Low1 }
func blockDelay(b labBlock) float64 { return b.Delay }
func blockInput(b labBlock) float64 { return b.Input }

func (r *labResult) work() {
	off := []int{armOff, armOffAgain}
	typical := func(arms []int, value func(labBlock) float64) float64 {
		var v []float64
		for _, b := range r.Blocks {
			for _, a := range arms {
				if x := value(b); b.Arm == a && b.Problem == "" && x > 0 {
					v = append(v, x)
				}
			}
		}
		return middleOf(v)
	}
	mode := func(arms ...int) string {
		count, best := map[string]int{}, ""
		for _, b := range r.Blocks {
			for _, a := range arms {
				if b.Arm == a && b.Problem == "" {
					if count[b.Mode]++; count[b.Mode] > count[best] {
						best = b.Mode
					}
				}
			}
		}
		return best
	}
	r.FPS, r.Low1, r.Delay, r.Input = typical(off, blockFPS), typical(off, blockLow), typical(off, blockDelay), typical(off, blockInput)
	r.Control = r.between(off[:1], off[1:], blockFPS, true)
	r.ControlD = r.between(off[:1], off[1:], blockDelay, false)
	// A card with time to spare and frames that never vary mean something limits FPS.
	r.Capped = r.Control.known() && r.Control.half() < 0.3 && !r.Plain && typical(off, func(b labBlock) float64 { return b.GPU }) < 85
	switch c := r.Control; {
	case !c.known():
		r.Trust = "none"
	case math.Abs(c.Mean) < 1 && c.half() < 1.5:
		r.Trust = "good"
	case math.Abs(c.Mean) < 2 && c.half() < 4:
		r.Trust = "fair"
	default:
		r.Trust = "poor"
	}
	r.Arms = nil
	for _, a := range []int{armWindow, armOther, armScreen, armGentle, armHook} {
		x := labArm{Arm: a, Name: r.armName(a), Mode: mode(a), OffMode: mode(off...), Speed: typical([]int{a}, func(b labBlock) float64 { return b.Speed })}
		if x.FPS = r.between(off, []int{a}, blockFPS, true); !x.FPS.known() {
			continue
		}
		x.Low1 = r.between(off, []int{a}, blockLow, true)
		x.Delay = r.between(off, []int{a}, blockDelay, false)
		x.Input = r.between(off, []int{a}, blockInput, false)
		r.Arms = append(r.Arms, x)
	}
}

// says puts one difference into words. small is the size that nobody notices.
func (e effect) says(unit string, small float64, more, less, none string) string {
	n := func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
	switch {
	case !e.known():
		return "Not measured"
	case e.Low > -small && e.High < small:
		return none
	case e.sure():
		word, a, b := more, e.Low, e.High
		if e.Mean < 0 {
			word, a, b = less, -e.High, -e.Low
		}
		return fmt.Sprintf("%s%s %s (between %s and %s)", n(math.Abs(e.Mean)), unit, word, n(a), n(b))
	}
	return fmt.Sprintf("Not clear. Between %s%s %s and %s%s %s", n(-e.Low), unit, less, n(e.High), unit, more)
}
func (a labArm) FPSText() string {
	return a.FPS.says("%", 1, "more FPS", "less FPS", "No difference you would notice")
}
func (a labArm) LowText() string {
	return a.Low1.says("%", 2, "higher", "lower", "No difference you would notice")
}
func (a labArm) DelayText() string {
	return a.Delay.says(" ms", 1, "slower", "faster", "No difference you would notice")
}
func (a labArm) InputText() string {
	return a.Input.says(" ms", 1, "slower", "faster", "No difference you would notice")
}
func (a labArm) SpeedText() string {
	if a.Speed <= 0 || a.Speed > 0.85 {
		return ""
	}
	return fmt.Sprintf("Recording fell behind here. It saved about %.0f of every 10 seconds, so clips can stutter. Lower the quality in Settings.", a.Speed*10)
}
func (a labArm) ModeText() string {
	if a.Mode == a.OffMode || a.Mode == "" {
		return ""
	}
	return "While recording, Windows shows the game another way: " + a.Mode + " in place of " + a.OffMode + "."
}

// Answer is the headline of the report.
func (r labResult) Answer() string {
	switch {
	case r.Trust == "none" || len(r.Arms) == 0:
		return "Not enough finished rounds for an answer"
	case r.Trust == "poor":
		return "This PC was too busy for a clear answer"
	case len(r.Arms) == 1:
		return r.Arms[0].Name + ": " + r.Arms[0].FPSText()
	}
	var top []string
	beaten := false
	for _, x := range r.Arms {
		loses, wins := false, 0
		for _, y := range r.Arms {
			if n := r.better(y.Arm, x.Arm); n < 0 {
				loses, beaten = true, true
			} else if n > 0 {
				wins++
			}
		}
		if !loses {
			top = append(top, x.Name)
		}
		if wins == len(r.Arms)-1 {
			return x.Name + " is best here"
		}
	}
	switch {
	case !beaten:
		return "Every method costs about the same here"
	case len(top) > 1:
		return strings.Join(top, " and ") + " cost least here"
	}
	return "No method is best at everything here"
}

// better is above zero when arm b costs less than arm a, and below when it costs more.
func (r *labResult) better(a, b int) int {
	if a == b {
		return 0
	}
	side := func(e effect, enough float64) int {
		if !e.sure() || math.Abs(e.Mean) < enough {
			return 0
		}
		if e.Mean > 0 {
			return 1
		}
		return -1
	}
	x, y := []int{a}, []int{b}
	lag := r.between(x, y, blockDelay, false)
	if in := r.between(x, y, blockInput, false); in.known() {
		lag = in
	}
	return side(r.between(x, y, blockFPS, true), 1) + side(r.between(x, y, blockLow, true), 2) - side(lag, 1)
}

// comparedCards is true when both cards have an answer that can be trusted.
func (r *labResult) comparedCards() bool {
	return (r.Trust == "good" || r.Trust == "fair") && r.between([]int{armWindow}, []int{armOther}, blockFPS, true).known()
}

// winner is the encoder that costs less on a PC with two cards, or -1.
func (r *labResult) winner() int {
	if !r.comparedCards() {
		return -1
	}
	switch n := r.better(armWindow, armOther); {
	case n > 0:
		return r.Encoders[armOther]
	case n < 0:
		return r.Encoders[armWindow]
	}
	return -1
}
func (r labResult) armName(a int) string {
	if a == armGentle && r.GentleOf != 0 {
		return r.armName(r.GentleOf) + ", game first"
	}
	if r.Using[a] == "" {
		return armNames[a]
	}
	return armNames[a] + ", " + r.Using[a]
}
func (r labResult) TrustText() string {
	c := fmt.Sprintf("Two identical tests with nothing recording differed by %.1f%% on average, give or take %.1f%%.", math.Abs(r.Control.Mean), r.Control.half())
	switch r.Trust {
	case "good":
		return "You can rely on this. " + c
	case "fair":
		return "Use this as a rough guide. " + c + " Close other programs and run it again for a sharper answer."
	case "poor":
		return "Do not rely on this. " + c + " Close other programs, keep doing the same thing in the game and run it again."
	}
	return "At least four full rounds are needed. Stay in the game until you hear the final sound."
}

// Short is a result to paste into a message.
func (r labResult) Short() string {
	var b strings.Builder
	what := r.Game
	if r.Kind == "scene" {
		what = "Test scene"
	}
	fmt.Fprintf(&b, "PlayItBack benchmark %s\n%s\n%s, driver %s\n%s, %s\n%s, %s, %s\nRecording: %s\n", r.Version, what, r.PC.GPU, r.PC.Driver, r.PC.CPU, r.PC.Memory, r.PC.Windows, r.PC.Screen, r.PC.Power, r.Recording)
	fmt.Fprintf(&b, "Nothing recording: %.0f FPS, 1%% low %.0f\n", r.FPS, r.Low1)
	for _, a := range r.Arms {
		fmt.Fprintf(&b, "%s\n  FPS: %s\n  1%% low: %s\n  Picture delay: %s\n", a.Name, a.FPSText(), a.LowText(), a.DelayText())
		if a.Input.known() {
			fmt.Fprintf(&b, "  Input lag: %s\n", a.InputText())
		}
	}
	for _, s := range r.Skipped {
		fmt.Fprintf(&b, "Skipped: %s\n", s)
	}
	fmt.Fprintf(&b, "Result: %s\nTrust: %s", r.Answer(), r.TrustText())
	return b.String()
}

// Bar places a range on a scale from -reach to +reach, in percent of its width.
func (e effect) bar(reach float64) [3]float64 {
	at := func(v float64) float64 { return 50 + 50*min(max(v/reach, -1), 1) }
	return [3]float64{at(e.Low), max(at(e.High)-at(e.Low), 0.6), at(e.Mean)}
}
func (a labArm) FPSBar() [3]float64 { return a.FPS.bar(15) }

// others reads results from other runs and other PCs that were put in the same folder.
func (r labResult) others(dir, own string) []labResult {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var out []labResult
	for i := len(paths) - 1; i >= 0 && len(out) < 30; i-- {
		info, err := os.Stat(paths[i])
		if paths[i] == own || err != nil || info.Size() > 1<<20 {
			continue
		}
		b, _ := os.ReadFile(paths[i])
		var x labResult
		if json.Unmarshal(b, &x) == nil && x.Format == r.Format && x.Kind == r.Kind && (x.Kind == "scene" || x.Game == r.Game) && len(x.Arms) > 0 {
			out = append(out, x)
		}
	}
	return out
}

func (r labResult) page(others []labResult) ([]byte, error) {
	t, err := template.New("lab").Funcs(template.FuncMap{"arm": r.armName}).Parse(labPage)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = t.Execute(&b, struct {
		labResult
		All []labResult
	}{r, append([]labResult{r}, others...)})
	return b.Bytes(), err
}

const labPage = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>PlayItBack benchmark</title>
<style>
:root{color-scheme:dark;--back:#15171a;--card:#202327;--line:#32363c;--text:#f3f4f6;--soft:#a5abb4;--mint:#5fe0b8;--warn:#f2c14b;--bad:#ff7a70}
*{box-sizing:border-box}body{margin:0;background:var(--back);color:var(--text);font:16px/1.5 "Segoe UI Variable Text","Segoe UI",system-ui,sans-serif}
main{max-width:920px;margin:0 auto;padding:48px 24px 80px}h1{font-size:34px;line-height:1.2;margin:4px 0 12px;font-weight:650}h2{font-size:19px;margin:40px 0 12px;font-weight:600}
p{margin:0 0 12px;max-width:68ch}.soft{color:var(--soft)}.trust{border-radius:14px;padding:14px 18px;background:var(--card);border:1px solid var(--line)}
.good b{color:var(--mint)}.fair b{color:var(--warn)}.poor b,.none b{color:var(--bad)}
.arms{display:grid;grid-template-columns:repeat(auto-fit,minmax(300px,1fr));gap:16px}.arm{background:var(--card);border:1px solid var(--line);border-radius:18px;padding:20px}
.arm h3{margin:0 0 14px;font-size:18px}dl{margin:0}dt{color:var(--soft);font-size:14px}dd{margin:0 0 12px}
.bar{position:relative;height:10px;border-radius:5px;background:#2d3137;margin:6px 0 2px}.bar i{position:absolute;top:0;height:10px;border-radius:5px;background:#5fe0b880}.bar u{position:absolute;top:-3px;width:3px;height:16px;background:var(--mint);border-radius:2px}.bar s{position:absolute;left:50%;top:-4px;width:1px;height:18px;background:#8b919b}
.ends{display:flex;justify-content:space-between;color:var(--soft);font-size:12px;margin-bottom:14px}
.wide{overflow-x:auto}table{border-collapse:collapse;width:100%;font-size:14px;font-variant-numeric:tabular-nums}th,td{text-align:left;padding:8px 14px 8px 0;border-bottom:1px solid var(--line);vertical-align:top}th{color:var(--soft);font-weight:500}
textarea{width:100%;height:270px;background:var(--card);color:var(--text);border:1px solid var(--line);border-radius:14px;padding:14px;font:13px/1.5 Consolas,monospace}summary{cursor:pointer;margin:32px 0 12px}
</style><main>
<p class="soft">PlayItBack benchmark · {{if eq .Kind "scene"}}Test scene{{else}}{{.Game}}{{end}}</p>
<h1>{{.Answer}}</h1>
<p class="trust {{.Trust}}"><b>{{if eq .Trust "good"}}Reliable{{else if eq .Trust "fair"}}Rough guide{{else if eq .Trust "poor"}}Too noisy{{else}}Not finished{{end}}.</b> {{.TrustText}}</p>
{{with .Advice}}<p class="trust good"><b>What to do.</b> {{.}}</p>{{end}}
{{if .Capped}}<p class="trust fair"><b>FPS looks limited.</b> The graphics card had time to spare and FPS hardly moved, so a limit or V-Sync can hide what recording costs. Turn the limit off and run it again to see it.</p>{{end}}
{{if .Plain}}<p class="trust fair"><b>No delay figures.</b> Windows did not say when this game's pictures reached the screen, so only FPS was measured.</p>{{end}}
{{range .Skipped}}<p class="trust fair"><b>Skipped.</b> {{.}}</p>{{end}}
{{if .Arms}}<h2>Compared with nothing recording</h2>
<p class="soft">Without recording: {{printf "%.0f" .FPS}} FPS, 1% low {{printf "%.0f" .Low1}}{{if gt .Delay 0.0}}, picture delay {{printf "%.1f" .Delay}} ms{{end}}{{if gt .Input 0.0}}, input lag {{printf "%.1f" .Input}} ms{{end}}.</p>
<div class="arms">{{range .Arms}}<div class="arm"><h3>{{.Name}}</h3><dl>
<dt>FPS</dt><dd>{{.FPSText}}{{with .FPSBar}}<div class="bar"><s></s><i style="left:{{index . 0}}%;width:{{index . 1}}%"></i><u style="left:{{index . 2}}%"></u></div><div class="ends"><span>15% less</span><span>same</span><span>15% more</span></div>{{end}}</dd>
<dt>1% low, the slowest moments</dt><dd>{{.LowText}}</dd>
<dt>Picture delay, from the game starting a frame to your screen</dt><dd>{{.DelayText}}</dd>
<dt>Input lag, from your mouse or keyboard to your screen</dt><dd>{{if .Input.Rounds}}{{.InputText}}{{else}}Not measured. {{if eq $.Kind "scene"}}The test scene has no input.{{else}}Windows did not link your input to the picture in this game.{{end}}{{end}}</dd>
</dl>{{with .SpeedText}}<p>{{.}}</p>{{end}}{{with .ModeText}}<p class="soft">{{.}}</p>{{end}}</div>{{end}}</div>{{end}}
<h2>This PC</h2><div class="wide"><table><tr><th>Graphics card</th><td>{{.PC.GPU}}, driver {{.PC.Driver}}</td></tr><tr><th>Processor and memory</th><td>{{.PC.CPU}}, {{.PC.Memory}}</td></tr><tr><th>Windows and screen</th><td>{{.PC.Windows}}, {{.PC.Screen}}, {{.PC.Power}}</td></tr><tr><th>Recording</th><td>{{.Recording}}</td></tr></table></div>
<h2>Compare PCs</h2><p>To add another PC, copy its .json result into this folder and run the benchmark again here. {{if eq .Kind "scene"}}The test scene sets its own weight so that every PC starts near 200 FPS, so compare the cost of recording and not the FPS.{{else}}Only results from the same game are listed.{{end}}</p>
<div class="wide"><table><tr><th>PC</th><th>Recording</th><th>FPS without</th><th>Method</th><th>FPS</th><th>Picture delay</th><th>Trust</th></tr>
{{range .All}}{{$r := .}}{{range .Arms}}<tr><td>{{$r.PC.GPU}}<br><span class="soft">{{$r.PC.CPU}}<br>{{$r.Date}}</span></td><td>{{$r.Recording}}</td><td>{{printf "%.0f" $r.FPS}}</td><td>{{.Name}}</td><td>{{.FPSText}}</td><td>{{.DelayText}}</td><td>{{$r.Trust}}</td></tr>{{end}}{{end}}</table></div>
<h2>Share this result</h2><textarea readonly onclick="this.select()">{{.Short}}</textarea>
<details><summary>Every measurement</summary><div class="wide"><table><tr><th>Round</th><th>Test</th><th>Frames</th><th>FPS</th><th>1% low</th><th>Delay ms</th><th>Input ms</th><th>Card busy</th><th>Shown by Windows as</th></tr>
{{range .Blocks}}<tr><td>{{.Round}}</td><td>{{arm .Arm}}</td>{{if .Problem}}<td colspan="7">Left out. {{.Problem}}</td>{{else}}<td>{{.Frames}}</td><td>{{printf "%.1f" .FPS}}</td><td>{{printf "%.1f" .Low1}}</td><td>{{if gt .Delay 0.0}}{{printf "%.1f" .Delay}}{{else}}–{{end}}</td><td>{{if gt .Input 0.0}}{{printf "%.1f" .Input}}{{else}}–{{end}}</td><td>{{printf "%.0f" .GPU}}%</td><td>{{.Mode}}</td>{{end}}</tr>{{end}}</table></div></details>
<h2>How it works</h2><p>Intel's PresentMon reads frame times from Windows' own event log. Nothing is put inside the game. Each round plays the same tests in a different order, and only tests from the same round are compared. The ranges hold the true value in about 95 of 100 runs.</p>
<p class="soft">This does not include the delay inside your mouse and monitor. The numbers belong to this PC, this game and these settings.</p>
</main></html>`

func cardOf(encoder int) string {
	if encoder == 0 {
		return "NVIDIA"
	}
	return "AMD"
}

// hookAdvice compares the hook with the best method that stays outside games.
func (r *labResult) hookAdvice(other int) string {
	if r.Trust != "good" && r.Trust != "fair" || !r.between([]int{other}, []int{armHook}, blockLow, true).known() {
		return ""
	}
	switch n := r.better(other, armHook); {
	case n > 0:
		return "A hook costs less than " + armNames[other] + " here. It could only ever be used in games without anti-cheat, so not in VALORANT."
	case n < 0:
		return armNames[other] + " costs less than a hook here, so a hook is not worth it."
	}
	return "A hook is not clearly better than " + armNames[other] + " here, so it is not worth it."
}

// gentleWins is true when putting the game first cost less and no video was lost.
func (r *labResult) gentleWins() (wins, known bool) {
	if r.Trust != "good" && r.Trust != "fair" || r.GentleOf == 0 || !r.between([]int{r.GentleOf}, []int{armGentle}, blockLow, true).known() {
		return false, false
	}
	for _, a := range r.Arms {
		if a.Arm == armGentle && a.Speed < 0.95 {
			return false, true
		}
	}
	return r.better(r.GentleOf, armGentle) > 0, true
}

// adviceFor says what the result means for the Encoder setting.
func adviceFor(best, now int) string {
	if best < 0 {
		return "Both graphics cards record about equally well here, so the Encoder setting makes no difference you would notice."
	}
	card := cardOf(best)
	s := "Record with " + card + ". Auto now uses it on this PC."
	if now != automatic && cardOf(now) != card {
		s += " Your Encoder setting is " + cardOf(now) + ", so choose Auto in Settings."
	}
	return s
}
