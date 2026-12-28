package main

import (
	"context"
	"os"
	"os/exec"
	"time"
)

const thumbWidth, thumbHeight = 352, 198
const thumbBytes = thumbWidth * thumbHeight * 4
const thumbLimit = 12

type thumbnailKey struct {
	path           string
	modified, size int64
}
type thumbnail struct {
	key    thumbnailKey
	pixels []byte
}
type thumbCache []thumbnail

func (c *thumbCache) get(key thumbnailKey) ([]byte, bool) {
	for i, v := range *c {
		if v.key == key {
			copy((*c)[1:i+1], (*c)[:i])
			(*c)[0] = v
			return v.pixels, true
		}
	}
	return nil, false
}
func (c *thumbCache) add(t thumbnail) {
	if len(*c) >= thumbLimit {
		*c = (*c)[:thumbLimit-1]
	}
	*c = append(*c, thumbnail{})
	copy((*c)[1:], *c)
	(*c)[0] = t
}
func thumbKey(dir, name string) (thumbnailKey, error) {
	path, e := panelClip(dir, name)
	if e != nil {
		return thumbnailKey{}, e
	}
	f, e := os.Lstat(path)
	if e != nil {
		return thumbnailKey{}, e
	}
	return thumbnailKey{path, f.ModTime().UnixNano(), f.Size()}, nil
}

func decodeThumb(parent context.Context, key thumbnailKey, command func(context.Context, ...string) *exec.Cmd) thumbnail {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	cmd := command(ctx, "-nostdin", "-v", "error", "-threads", "1", "-ss", "0.1", "-i", key.path, "-map", "0:v:0", "-frames:v", "1", "-filter_threads", "1", "-vf", "scale=352:198:force_original_aspect_ratio=decrease,pad=352:198:(ow-iw)/2:(oh-ih)/2:black", "-pix_fmt", "bgra", "-c:v", "rawvideo", "-threads", "1", "-f", "rawvideo", "pipe:1")
	data, err := cmd.Output()
	if err != nil || len(data) != thumbBytes || ctx.Err() != nil {
		data = nil
	}
	return thumbnail{key, data}
}
