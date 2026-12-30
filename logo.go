package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"image"
	"image/draw"
	"image/png"
	"sync"
)

// assets/make_icons.py draws the logo and writes this file.
//
//go:embed app.ico
var logoIcon []byte

// iconImage finds the smallest picture in an icon file that is at least size wide, or else the largest.
func iconImage(ico []byte, size int) (data []byte, wide int) {
	for i := 0; i < int(ico[4]); i++ {
		e := ico[6+i*16:]
		n := int(e[0])
		if n == 0 {
			n = 256
		}
		if wide == 0 || wide < size && n > wide || n >= size && n < wide {
			from := binary.LittleEndian.Uint32(e[12:])
			data, wide = ico[from:from+binary.LittleEndian.Uint32(e[8:])], n
		}
	}
	return data, wide
}

// logo is the picture that Studio draws.
var logo = sync.OnceValue(func() *picture {
	data, _ := iconImage(logoIcon, 256)
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return newPicture(1, 1)
	}
	c := image.NewRGBA(src.Bounds()) // Colors multiplied by alpha, as picture wants them.
	draw.Draw(c, c.Rect, src, src.Bounds().Min, draw.Src)
	p := &picture{w: c.Rect.Dx(), h: c.Rect.Dy(), pix: c.Pix, soft: true}
	for i := 0; i < len(p.pix); i += 4 {
		p.pix[i], p.pix[i+2] = p.pix[i+2], p.pix[i]
	}
	return p
})
