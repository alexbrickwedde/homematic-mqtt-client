// Package ha maps Homematic channels to Home Assistant MQTT discovery.
package ha

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
)

// Origin identifies discovery messages of this program.
const Origin = "homematic-mqtt-client"

// Topics builds the topic names.
type Topics struct{ Prefix, Discovery string }

func split(channel string) string { return strings.Replace(channel, ":", "/", 1) }

// Bridge is the availability topic of the program itself.
func (t Topics) Bridge() string { return t.Prefix + "/bridge/state" }

// State is the state topic of a datapoint.
func (t Topics) State(channel, param string) string {
	return t.Prefix + "/status/" + split(channel) + "/" + param
}

// Event is the topic for key presses of a channel.
func (t Topics) Event(channel string) string { return t.State(channel, "event") }

// Set is the command topic of a datapoint.
func (t Topics) Set(channel, param string) string {
	return t.Prefix + "/set/" + split(channel) + "/" + param
}

// Config is the discovery topic of a device.
func (t Topics) Config(device string) string {
	return t.Discovery + "/device/hm_" + device + "/config"
}

// CoverParam is a pseudo datapoint that accepts OPEN, CLOSE and STOP.
// Its state topic carries opening, closing, open or closed.
const CoverParam = "COVER"

// MotionParam returns the datapoint that reports the direction of travel, if c
// is the channel that reports the position of a blind or shutter.
func MotionParam(c *ccu.Channel) (string, bool) {
	if !has(c, "LEVEL") || !(strings.Contains(c.Type, "BLIND") || strings.Contains(c.Type, "SHUTTER")) {
		return "", false
	}
	for _, p := range []string{"ACTIVITY_STATE", "DIRECTION"} {
		if has(c, p) {
			return p, true
		}
	}
	return "", false
}

// CoverState combines position and direction, so that Home Assistant does not
// depend on the order in which the two arrive.
func CoverState(level, motion string) string {
	switch motion {
	case "UP":
		return "opening"
	case "DOWN":
		return "closing"
	}
	switch level {
	case "", ccu.Unknown:
		return ccu.Unknown
	case "0":
		return "closed"
	}
	return "open"
}

type m = map[string]any

type builder struct {
	t    Topics
	d    *ccu.Device
	cmps m
	main int // number of main functions, to decide about naming

	keysMain bool // the device is a mere remote control
}

// KeyEvent returns the event type for a key press parameter.
func KeyEvent(param string) (string, bool) {
	switch param {
	case "PRESS_SHORT", "PRESS_LONG", "PRESS_LONG_START", "PRESS_LONG_RELEASE":
		return strings.ToLower(param), true
	}
	return "", false
}

// Device returns the discovery payload, or nil if there is nothing to show.
func Device(t Topics, d *ccu.Device, version string) map[string]any {
	if ccu.IsVirtualRemote(d.Type) {
		return nil
	}
	b := &builder{t: t, d: d, cmps: m{}}
	for _, c := range d.Channels {
		if mainFunction(c) && !b.secondary(c) && !isKey(c) {
			b.main++
		}
	}
	// Keys only name the device if it has no other function.
	if b.main == 0 {
		b.keysMain = true
		for _, c := range d.Channels {
			if isKey(c) {
				b.main++
			}
		}
	}
	for _, c := range d.Channels {
		b.channel(c)
	}
	if len(b.cmps) == 0 {
		return nil
	}
	name := d.Name
	if name == "" {
		name = d.Type + " " + d.Address
	}
	dev := m{"identifiers": []string{"homematic_" + d.Address}, "name": name, "manufacturer": "eQ-3",
		"model": d.Type, "sw_version": d.Firmware, "serial_number": d.Address}
	if r := room(d); r != "" {
		dev["suggested_area"] = r
	}
	avail := []any{m{"topic": t.Bridge()}}
	if c := d.Channel(0); c != nil {
		if _, ok := c.Params["UNREACH"]; ok {
			avail = append(avail, m{"topic": t.State(c.Address, "UNREACH"), "payload_available": "false", "payload_not_available": "true"})
		}
	}
	return m{"device": dev, "origin": m{"name": Origin, "sw_version": version},
		"availability": avail, "availability_mode": "all", "components": b.cmps}
}

// room returns the room if all channels agree on one.
func room(d *ccu.Device) string {
	out := ""
	for _, c := range d.Channels {
		for _, r := range c.Rooms {
			if out != "" && out != r {
				return ""
			}
			out = r
		}
	}
	return out
}

func has(c *ccu.Channel, p string) bool { _, ok := c.Params[p]; return ok }

func isKey(c *ccu.Channel) bool { return has(c, "PRESS_SHORT") }

// isCover: a level that can be stopped moves a blind or shutter.
func isCover(c *ccu.Channel) bool {
	return has(c, "STOP") && has(c, "LEVEL") && c.Params["LEVEL"].Writable()
}

func isLight(c *ccu.Channel) bool {
	return strings.Contains(c.Type, "DIMMER") && has(c, "LEVEL") && c.Params["LEVEL"].Writable()
}

func isSwitch(c *ccu.Channel) bool {
	p, ok := c.Params["STATE"]
	return ok && p.Type == "BOOL" && p.Writable() && p.Readable()
}

func mainFunction(c *ccu.Channel) bool {
	return isKey(c) || isCover(c) || isLight(c) || isSwitch(c) || has(c, "STATE") || has(c, "MOTION") || has(c, "PRESENCE_DETECTION_STATE")
}

// secondary reports channels that only add another logical input to an
// output which is already represented by an earlier channel.
func (b *builder) secondary(c *ccu.Channel) bool {
	if c.Type == "VIRTUAL_DIMMER" {
		return true
	}
	prev := b.d.Channel(c.Index - 1)
	return strings.HasSuffix(c.Type, "_VIRTUAL_RECEIVER") && prev != nil && prev.Type == c.Type
}

// stateChannel returns the channel that reports the real output of c.
func (b *builder) stateChannel(c *ccu.Channel, param string) *ccu.Channel {
	if base, ok := strings.CutSuffix(c.Type, "_VIRTUAL_RECEIVER"); ok {
		if p := b.d.Channel(c.Index - 1); p != nil && p.Type == base+"_TRANSMITTER" && has(p, param) {
			return p
		}
	}
	return c
}

// label returns the user's channel name, or "" for automatic names.
func (b *builder) label(c *ccu.Channel) string {
	n := strings.TrimSpace(c.Name)
	if n == "" || n == b.d.Name || strings.HasSuffix(n, fmt.Sprintf(":%d", c.Index)) {
		return ""
	}
	if s := strings.Trim(strings.TrimPrefix(n, b.d.Name), " :_-"); s != "" {
		return s
	}
	return n
}

func (b *builder) add(c *ccu.Channel, key, platform string, cfg m) {
	id := "hm_" + strings.Replace(c.Address, ":", "_", 1) + "_" + key
	cfg["platform"] = platform
	cfg["unique_id"] = id
	b.cmps[strings.TrimPrefix(id, "hm_"+b.d.Address+"_")] = cfg
}

// mainName names the main entity of a channel. nil means "use the device name".
func (b *builder) mainName(c *ccu.Channel) any {
	l := b.label(c)
	switch {
	case b.secondary(c) && l == "":
		return fmt.Sprintf("Kanal %d", c.Index)
	case b.main <= 1 && !b.secondary(c) && (b.keysMain || !isKey(c)):
		return nil
	case l != "":
		return l
	}
	return fmt.Sprintf("Kanal %d", c.Index)
}

func (b *builder) paramName(c *ccu.Channel, param string) string {
	n, ok := labels[param]
	if !ok {
		n = strings.ReplaceAll(strings.ToLower(param), "_", " ")
		n = strings.ToUpper(n[:1]) + n[1:]
	}
	if c.Index == 0 {
		return n
	}
	count := 0
	for _, o := range b.d.Channels {
		if has(o, param) && o.Index != 0 && (!b.secondary(o) || o == c) {
			count++
		}
	}
	if count <= 1 {
		return n
	}
	if l := b.label(c); l != "" {
		return l + " " + n
	}
	return fmt.Sprintf("%s %d", n, c.Index)
}

func (b *builder) channel(c *ccu.Channel) {
	done := map[string]bool{}
	main := func(key, platform string, cfg m) {
		cfg["name"] = b.mainName(c)
		if b.secondary(c) {
			cfg["enabled_by_default"] = false
		}
		b.add(c, key, platform, cfg)
		done[key] = true
	}
	switch {
	case isKey(c):
		var types []string
		for _, p := range c.ParamNames() {
			if e, ok := KeyEvent(p); ok && c.Params[p].Operations&ccu.OpEvent != 0 {
				types = append(types, e)
			}
		}
		if len(types) > 0 {
			main("event", "event", m{"state_topic": b.t.Event(c.Address), "event_types": types, "device_class": "button"})
		}
		return
	case isCover(c):
		s := b.stateChannel(c, "LEVEL")
		cfg := m{"device_class": "shutter", "command_topic": b.t.Set(c.Address, CoverParam),
			"position_topic": b.t.State(s.Address, "LEVEL"), "position_template": "{{ (value | float(0) * 100) | round(0) | int }}",
			"set_position_topic": b.t.Set(c.Address, "LEVEL"), "set_position_template": "{{ position / 100 }}"}
		if _, ok := MotionParam(s); ok {
			cfg["state_topic"] = b.t.State(s.Address, CoverParam)
		}
		main("LEVEL", "cover", cfg)
	case isLight(c):
		// Not LEVEL_REAL: it keeps the old value until a ramp is finished,
		// while LEVEL already reports that the light is going on.
		st := b.t.State(b.stateChannel(c, "LEVEL").Address, "LEVEL")
		main("LEVEL", "light", m{"command_topic": b.t.Set(c.Address, "LEVEL"), "payload_on": "1", "payload_off": "0",
			"on_command_type": "brightness", "state_topic": st,
			"state_value_template":     "{{ 1 if value | float(0) > 0 else 0 }}",
			"brightness_command_topic": b.t.Set(c.Address, "LEVEL"), "brightness_state_topic": st, "brightness_scale": 100,
			"brightness_command_template": "{{ value / 100 }}", "brightness_value_template": "{{ [(value | float(0) * 100) | round(0) | int, 100] | min }}"})
	case isSwitch(c):
		s := b.stateChannel(c, "STATE")
		main("STATE", "switch", m{"command_topic": b.t.Set(c.Address, "STATE"), "state_topic": b.t.State(s.Address, "STATE"),
			"payload_on": "true", "payload_off": "false"})
	}
	for _, n := range c.ParamNames() {
		if !done[n] {
			b.param(c, n, c.Params[n])
		}
	}
}

// skipped datapoints are published but not offered to Home Assistant.
func (b *builder) skip(c *ccu.Channel, n string, p ccu.Param) bool {
	if p.Flags&ccu.FlagInternal != 0 || p.Flags == 0 || !p.Readable() {
		return true
	}
	if c.Index == 0 && p.Writable() {
		return true // INSTALL_MODE and friends
	}
	if strings.HasSuffix(n, "_STATUS") || strings.HasPrefix(n, "WEEK_PROGRAM_") || strings.HasPrefix(n, "PRESS_") {
		return true
	}
	if slices.Contains([]string{"UNREACH", "STICKY_UNREACH", "INSTALL_TEST", "INHIBIT", "SECTION", "PROCESS",
		"ACTIVITY_STATE", "LEVEL_REAL", "DEVICE_IN_BOOTLOADER", "RSSI_PEER"}, n) {
		return true
	}
	if c.Index != 0 && (n == "LOWBAT" || n == "LOW_BAT") {
		if z := b.d.Channel(0); z != nil && (has(z, "LOWBAT") || has(z, "LOW_BAT")) {
			return true
		}
	}
	// The transmitter level is already shown by the receiver channel.
	if base, ok := strings.CutSuffix(c.Type, "_TRANSMITTER"); ok && (n == "LEVEL" || n == "STATE") {
		if o := b.d.Channel(c.Index + 1); o != nil && o.Type == base+"_VIRTUAL_RECEIVER" {
			return true
		}
	}
	return false
}

func (b *builder) param(c *ccu.Channel, n string, p ccu.Param) {
	if b.skip(c, n, p) {
		return
	}
	h := hints[n]
	cfg := m{"state_topic": b.t.State(c.Address, n), "name": b.paramName(c, n)}
	if h.class != "" {
		cfg["device_class"] = h.class
	}
	if h.main {
		cfg["name"] = b.mainName(c)
	}
	if c.Index == 0 || p.Flags&ccu.FlagService != 0 {
		cfg["entity_category"] = "diagnostic"
	}
	if h.disabled || b.secondary(c) || strings.HasSuffix(n, "_OVERFLOW") || strings.HasSuffix(n, "_OVERRUN") {
		cfg["enabled_by_default"] = false
	}
	platform := ""
	switch {
	case n == "STATE" && c.Type == "SHUTTER_CONTACT" && p.Type == "ENUM" && len(p.ValueList) == 2:
		platform = "binary_sensor"
		cfg["payload_on"], cfg["payload_off"] = p.ValueList[1], p.ValueList[0]
	case p.Type == "BOOL":
		platform = "binary_sensor"
		cfg["payload_on"], cfg["payload_off"] = "true", "false"
		if strings.HasPrefix(n, "ERROR") {
			cfg["device_class"] = "problem"
		}
	case p.Type == "ENUM":
		platform = "sensor"
		var opts []string
		for _, v := range p.ValueList {
			if v != "" && !slices.Contains(opts, v) {
				opts = append(opts, v)
			}
		}
		if len(opts) > 0 {
			cfg["device_class"], cfg["options"] = "enum", opts
		}
	case p.Type == "FLOAT" || p.Type == "INTEGER":
		platform = "sensor"
		unit := cleanUnit(p.Unit)
		if h.unit != "" {
			unit = h.unit
		}
		if unit != "" {
			cfg["unit_of_measurement"] = unit
		}
		cfg["state_class"] = "measurement"
		if h.total {
			cfg["state_class"] = "total_increasing"
		}
		if p.Unit == "100%" {
			cfg["value_template"] = "{{ (value | float * 100) | round(1) if value != 'None' else value }}"
		}
	case p.Type == "STRING":
		platform = "sensor"
	default:
		return
	}
	if p.Writable() {
		delete(cfg, "state_class")
		delete(cfg, "entity_category")
		cfg["command_topic"] = b.t.Set(c.Address, n)
		if !h.control {
			cfg["enabled_by_default"] = false // unknown control: opt in
		}
		switch p.Type {
		case "BOOL":
			platform = "switch"
			delete(cfg, "device_class")
		case "ENUM":
			platform = "select"
			delete(cfg, "device_class")
		case "FLOAT", "INTEGER":
			lo, ok1 := ccu.Number(p.Min)
			hi, ok2 := ccu.Number(p.Max)
			if !ok1 || !ok2 || lo >= hi {
				return
			}
			platform = "number"
			cfg["mode"] = "box"
			cfg["min"], cfg["max"], cfg["step"] = lo, hi, 1.0
			if p.Type == "FLOAT" {
				cfg["step"] = 0.1
			}
			if p.Unit == "100%" {
				cfg["min"], cfg["max"], cfg["step"] = lo*100, hi*100, 1.0
				cfg["command_template"] = "{{ value / 100 }}"
			}
		case "STRING":
			platform = "text"
		}
	}
	b.add(c, n, platform, cfg)
}

func cleanUnit(u string) string {
	u = strings.Trim(u, "\" ")
	switch u {
	case "100%", "% rF", "%rF", "% RH":
		return "%"
	case "degree":
		return "°"
	}
	return u
}
