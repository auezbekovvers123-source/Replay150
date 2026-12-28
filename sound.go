package main

import (
	"encoding/binary"
	"math"
)

// tone builds a short mono 16-bit WAV with one soft note per frequency.
func tone(notes ...float64) []byte {
	const rate, length = 22050, 2200
	const header = 44
	size := len(notes) * length * 2
	b := make([]byte, header+size)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+size))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], rate)
	binary.LittleEndian.PutUint32(b[28:], rate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(size))
	for i, hz := range notes {
		for n := 0; n < length; n++ {
			fade := math.Sin(math.Pi * float64(n) / length)
			v := 9000 * fade * math.Sin(2*math.Pi*hz*float64(n)/rate)
			binary.LittleEndian.PutUint16(b[header+(i*length+n)*2:], uint16(int16(v)))
		}
	}
	return b
}

// Rising means saved, falling means not saved.
var savedTone = tone(784, 988, 1319)
var addedTone = tone(988)
var removedTone = tone(494)
var failedTone = tone(330, 220)
