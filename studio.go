package main

import (
	"fmt"
	"regexp"
)

type request struct {
	base settings
	cfg  settings
}

var clipName = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}-[0-9]{2}-[0-9]{2}\.[0-9]{3}( test)?(-trim-[0-9]+)*\.mp4$`)

func clipFolder(c settings) string {
	if c.Folder != "" {
		return c.Folder
	}
	return clips
}

var trimBusy = make(chan bool, 1)

func (q request) commit(current settings, save func(settings) error) error {
	if q.base != current {
		return fmt.Errorf("Settings changed elsewhere. Your change was not saved. Try it again.")
	}
	return save(q.cfg)
}
