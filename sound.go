package main

import (
	"encoding/binary"
	"math"
	"sync"
)

// Every sound is made here from a few decaying notes, so the app ships no audio files.

const toneRate = 44100

// strike is one soft note. Partials fade at different speeds, like a real object.
type strike struct {
	at, hz, level float64
	fade          float64   // Seconds until the main tone is nearly gone.
	slide         float64   // Start pitch as a share of hz. 0 means no slide.
	partials      []float64 // Pairs: pitch ratio, level.
}

var (
	glassy = []float64{1, 1, 2.0, 0.28, 3.01, 0.12, 5.4, 0.05}
	wooden = []float64{1, 1, 3.93, 0.16, 9.2, 0.03}
	round  = []float64{1, 1, 2, 0.08}
	game   = []float64{1, 1, 3, 0.11, 5, 0.04}
)

// render mixes strikes in stereo with a short, quiet room behind them.
func render(length, peak, room float64, notes ...strike) []byte {
	n := int(length * toneRate)
	mix := [2][]float64{make([]float64, n), make([]float64, n)}
	for i, s := range notes {
		pan := 0.5 + 0.16*float64(i%3-1)
		for k := 0; k+1 < len(s.partials); k += 2 {
			ratio, level := s.partials[k], s.partials[k+1]*s.level
			phase, fade := 0.0, s.fade/math.Sqrt(ratio)/5
			for j := int(s.at * toneRate); j < n; j++ {
				t := float64(j)/toneRate - s.at
				hz := s.hz * ratio
				if s.slide > 0 {
					hz *= 1 - (1-s.slide)*math.Exp(-t*38)
				}
				phase += 2 * math.Pi * hz / toneRate
				v := math.Sin(phase) * level * math.Exp(-t/fade) * (1 - math.Exp(-t*650))
				mix[0][j] += v * (1 - pan)
				mix[1][j] += v * pan
			}
		}
	}
	for c, delays := range [2][3]float64{{0.031, 0.047, 0.071}, {0.037, 0.053, 0.067}} {
		wet := make([]float64, n)
		for _, d := range delays {
			gap, low := int(d*toneRate), 0.0
			line := make([]float64, n)
			for j := gap; j < n; j++ {
				low += (mix[c][j-gap] + line[j-gap]*0.45 - low) * 0.35 // Each echo is softer and darker.
				line[j] = low
				wet[j] += low
			}
		}
		for j := range wet {
			mix[c][j] += wet[j] * room
		}
	}
	top := 0.0
	for c := range mix {
		for j := range mix[c] {
			mix[c][j] *= math.Min(1, float64(n-j)/(0.06*toneRate)) // Always end in silence.
			top = math.Max(top, math.Abs(mix[c][j]))
		}
	}
	b := make([]byte, 44+n*4)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n*4))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 2)
	binary.LittleEndian.PutUint32(b[24:], toneRate)
	binary.LittleEndian.PutUint32(b[28:], toneRate*4)
	binary.LittleEndian.PutUint16(b[32:], 4)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n*4))
	for c := range mix {
		for j, v := range mix[c] {
			binary.LittleEndian.PutUint16(b[44+j*4+c*2:], uint16(int16(v/top*peak*32767)))
		}
	}
	return b
}

var soundNames = []string{"Off", "Glass", "Bubble", "Marimba", "Arcade"}

// Each one is short enough not to cover footsteps and stays well below full volume.
var makeSaved = []func() []byte{
	nil,
	func() []byte { // Two glasses touching, an easy open fifth.
		return render(1.0, 0.30, 0.30, strike{0, 659.3, 0.8, 0.9, 0, glassy}, strike{0.085, 987.8, 1, 1.2, 0, glassy}, strike{0.085, 1318.5, 0.25, 0.9, 0, glassy})
	},
	func() []byte { // Two water drops.
		return render(0.45, 0.34, 0.16, strike{0, 520, 1, 0.24, 0.45, round}, strike{0.095, 780, 0.9, 0.30, 0.5, round})
	},
	func() []byte { // A quick rolled chord on wood.
		return render(0.8, 0.32, 0.22, strike{0, 392, 1, 0.6, 0, wooden}, strike{0.06, 493.9, 0.9, 0.6, 0, wooden}, strike{0.12, 587.3, 0.9, 0.65, 0, wooden}, strike{0.18, 784, 1, 0.8, 0, wooden})
	},
	func() []byte { // A soft coin.
		return render(0.6, 0.24, 0.14, strike{0, 783.99, 0.9, 0.13, 0, game}, strike{0.07, 1174.7, 1, 0.65, 0, game})
	},
}

var soundLock sync.Mutex
var soundCache = map[string][]byte{}

func cached(name string, build func() []byte) []byte {
	soundLock.Lock()
	defer soundLock.Unlock()
	if soundCache[name] == nil {
		soundCache[name] = build()
	}
	return soundCache[name]
}

// savedTone is the sound the user picked.
func savedTone(choice int) []byte {
	if choice < 1 || choice >= len(makeSaved) {
		choice = 1
	}
	return cached(soundNames[choice], makeSaved[choice])
}
func addedTone() []byte {
	return cached("added", func() []byte { return render(0.4, 0.28, 0.18, strike{0, 587.3, 1, 0.35, 0.7, round}) })
}
func removedTone() []byte {
	return cached("removed", func() []byte { return render(0.4, 0.28, 0.18, strike{0, 392, 1, 0.35, 1.4, round}) })
}

// Clearly different from a save without being a buzzer: low, falling, wooden.
func failedTone() []byte {
	return cached("failed", func() []byte {
		return render(0.6, 0.34, 0.15, strike{0, 293.7, 1, 0.4, 0, wooden}, strike{0.15, 220, 1, 0.55, 0, wooden})
	})
}
