package main

import (
	"encoding/json"
	"fmt"
	"os"
)

// Only video settings can be overridden. Source resolution and NVENC both use
// zero as a real value, so inheritance must be represented separately.
type override struct {
	Set   bool
	Value int
}
type videoProfile [7]override
type profileMap map[string]videoProfile

var profileFields = [...]int{0, 1, 2, 6, 7, 16, 17} // Only add at the end. Files store them by position.

func (p videoProfile) apply(c settings) (settings, error) {
	fields := nativeFields(&c)
	for i, v := range p {
		if !v.Set {
			continue
		}
		field := profileFields[i]
		found := false
		for _, n := range nativeChoices(field) {
			if n == v.Value {
				found = true
				break
			}
		}
		if !found {
			return c, fmt.Errorf("Invalid game profile field %d", field)
		}
		*fields[field] = v.Value
	}
	return c, nil
}
func (m profileMap) effective(game string, c settings) settings {
	if p, ok := m[game]; ok {
		if next, err := p.apply(c); err == nil {
			return next
		}
	}
	return c
}
func readProfiles(path string, games map[string]bool) profileMap {
	var raw profileMap
	out := profileMap{}
	b, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(b, &raw) != nil {
		return out
	}
	for name, p := range raw {
		if _, err := p.apply(defaults); err == nil && games[name] {
			out[name] = p
		}
	}
	return out
}

// Publish a new immutable map only after the file replacement succeeds.
// Previous snapshots may still be in the panel's JSON encoder.
func (m profileMap) change(path, name string, base, next videoProfile) (profileMap, error) {
	if m[name] != base {
		return m, fmt.Errorf("Profile changed. Reload Games before saving.")
	}
	if _, err := next.apply(defaults); err != nil {
		return m, err
	}
	updated := profileMap{}
	for k, v := range m {
		updated[k] = v
	}
	if next == (videoProfile{}) {
		delete(updated, name)
	} else {
		updated[name] = next
	}
	data, err := json.MarshalIndent(updated, "", "  ")
	if err == nil {
		err = os.WriteFile(path+".tmp", data, 0600)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		return m, err
	}
	return updated, nil
}
