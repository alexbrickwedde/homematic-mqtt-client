package ha

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
)

func plan(t *testing.T) map[string]map[string]any {
	t.Helper()
	devices, err := ccu.ReadFile("../../testdata/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, d := range devices {
		p := Device(Topics{"hm", "homeassistant"}, d, "test")
		if p == nil {
			if !ccu.IsVirtualRemote(d.Type) {
				t.Errorf("%s: no entities", d.Type)
			}
			continue
		}
		// Work on what is really sent.
		b, _ := json.Marshal(p)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		out[d.Type] = m
	}
	return out
}

func TestMainEntities(t *testing.T) {
	p := plan(t)
	for _, c := range []struct{ dev, key, platform, topic, value string }{
		{"HM-LC-Sw1-Pl", "1_STATE", "switch", "state_topic", "1/STATE"},
		{"HM-Sec-SCo", "1_STATE", "binary_sensor", "state_topic", "1/STATE"},
		{"HM-LC-Dim1TPBU-FM", "1_LEVEL", "light", "state_topic", "1/LEVEL"},
		{"HM-LC-Bl1PBU-FM", "1_LEVEL", "cover", "position_topic", "1/LEVEL"},
		{"HM-RC-8", "8_event", "event", "state_topic", "8/event"},
		{"HmIP-SWDM-B2", "1_STATE", "binary_sensor", "state_topic", "1/STATE"},
		{"HmIP-FDT", "2_LEVEL", "light", "state_topic", "1/LEVEL"},
		{"HmIP-BROLL", "4_LEVEL", "cover", "position_topic", "3/LEVEL"},
		{"HmIP-SPI", "1_PRESENCE_DETECTION_STATE", "binary_sensor", "state_topic", "1/PRESENCE_DETECTION_STATE"},
		{"HmIP-SWO-PL", "1_ACTUAL_TEMPERATURE", "sensor", "state_topic", "1/ACTUAL_TEMPERATURE"},
	} {
		cmps, _ := p[c.dev]["components"].(map[string]any)
		e, ok := cmps[c.key].(map[string]any)
		if !ok {
			t.Errorf("%s: %s missing", c.dev, c.key)
			continue
		}
		topic, _ := e[c.topic].(string)
		if e["platform"] != c.platform || !strings.HasSuffix(topic, "/"+c.value) || e["enabled_by_default"] == false {
			t.Errorf("%s: %v", c.dev, e)
		}
	}
}

func TestCoverState(t *testing.T) {
	p := plan(t)
	for dev, want := range map[string]string{"HM-LC-Bl1PBU-FM/1_LEVEL": "1/COVER", "HmIP-BROLL/4_LEVEL": "3/COVER"} {
		d, key, _ := strings.Cut(dev, "/")
		e := p[d]["components"].(map[string]any)[key].(map[string]any)
		if s, _ := e["state_topic"].(string); !strings.HasSuffix(s, "/"+want) {
			t.Errorf("%s: state_topic %q", dev, s)
		}
	}
	for _, c := range [][3]string{{"0", "STABLE", "closed"}, {"0.7", "NONE", "open"}, {"0", "UP", "opening"},
		{"1", "DOWN", "closing"}, {"0.5", "UNKNOWN", "open"}, {"", "STABLE", ccu.Unknown}} {
		if g := CoverState(c[0], c[1]); g != c[2] {
			t.Errorf("%v: %s", c, g)
		}
	}
}

func TestInvariants(t *testing.T) {
	ids := map[string]bool{}
	for typ, d := range plan(t) {
		for key, v := range d["components"].(map[string]any) {
			e := v.(map[string]any)
			id, _ := e["unique_id"].(string)
			if id == "" || ids[id] {
				t.Errorf("%s/%s: missing or duplicate unique_id %q", typ, key, id)
			}
			ids[id] = true
			if _, ok := e["name"]; !ok {
				t.Errorf("%s/%s: no name", typ, key)
			}
			if c, _ := e["command_topic"].(string); strings.Contains(c, "/0/") {
				t.Errorf("%s/%s: maintenance channel must not be writable", typ, key)
			}
		}
	}
}
