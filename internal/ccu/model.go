// Package ccu reads the device model of a Homematic CCU and receives its events.
package ccu

import (
	"sort"
	"strings"
)

// OPERATIONS and FLAGS bits of a parameter description.
const (
	OpRead  = 1
	OpWrite = 2
	OpEvent = 4

	FlagVisible  = 1
	FlagInternal = 2
	FlagService  = 8
)

// Param is one entry of a VALUES paramset description.
type Param struct {
	Type       string   `json:"type"`
	Operations int      `json:"operations"`
	Flags      int      `json:"flags"`
	Unit       string   `json:"unit,omitempty"`
	Min        any      `json:"min,omitempty"`
	Max        any      `json:"max,omitempty"`
	ValueList  []string `json:"value_list,omitempty"`
}

// Readable reports whether the parameter has a state.
func (p Param) Readable() bool { return p.Operations&(OpRead|OpEvent) != 0 }

// Writable reports whether the parameter can be set.
func (p Param) Writable() bool { return p.Operations&OpWrite != 0 }

// Channel is a logical device channel.
type Channel struct {
	Address string           `json:"address"`
	Index   int              `json:"index"`
	Type    string           `json:"type"`
	Name    string           `json:"name,omitempty"`
	Rooms   []string         `json:"rooms,omitempty"`
	Params  map[string]Param `json:"params"`
}

// ParamNames returns the parameter names in stable order.
func (c *Channel) ParamNames() []string {
	out := make([]string, 0, len(c.Params))
	for n := range c.Params {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Device is a physical (or virtual) device.
type Device struct {
	Interface string     `json:"interface"`
	Address   string     `json:"address"`
	Type      string     `json:"type"`
	Firmware  string     `json:"firmware"`
	Name      string     `json:"name,omitempty"`
	Channels  []*Channel `json:"channels"`
}

// Channel returns the channel with the given index or nil.
func (d *Device) Channel(index int) *Channel {
	for _, c := range d.Channels {
		if c.Index == index {
			return c
		}
	}
	return nil
}

// Value is a cached datapoint value reported by ReGa.
type Value struct {
	Channel, Param, Raw string
}

// IsVirtualRemote reports whether t is one of the CCU's own 50-key remotes.
func IsVirtualRemote(t string) bool { return strings.Contains(t, "-RCV-50") }
