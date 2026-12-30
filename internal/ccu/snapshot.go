package ccu

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

// Anonymize returns one device per type and firmware without serial numbers,
// names or rooms, so that it can be committed as test data.
func Anonymize(devices []*Device) []*Device {
	seen := map[string]bool{}
	var out []*Device
	for _, d := range devices {
		k := d.Interface + "/" + d.Type
		if seen[k] {
			continue
		}
		seen[k] = true
		n := *d
		n.Address = fmt.Sprintf("TEST%06d", len(out)+1)
		n.Name = ""
		n.Channels = nil
		for _, c := range d.Channels {
			nc := *c
			nc.Address = fmt.Sprintf("%s:%d", n.Address, c.Index)
			nc.Name, nc.Rooms = "", nil
			n.Channels = append(n.Channels, &nc)
		}
		out = append(out, &n)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// WriteFile stores devices as JSON.
func WriteFile(path string, devices []*Device) error {
	b, err := json.MarshalIndent(devices, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// ReadFile loads devices written by WriteFile.
func ReadFile(path string) ([]*Device, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d []*Device
	return d, json.Unmarshal(b, &d)
}
