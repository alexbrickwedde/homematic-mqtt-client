package bridge

import (
	"testing"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/config"
)

func TestResolve(t *testing.T) {
	devices, err := ccu.ReadFile("../../testdata/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{TopicPrefix: "hm", DiscoveryPrefix: "ha"}
	b, err := New(cfg, "test")
	if err != nil {
		t.Fatal(err)
	}
	addr := map[string]string{}
	for _, d := range devices {
		addr[d.Type] = d.Address
		for _, c := range d.Channels {
			b.channels[c.Address] = entry{d, c}
		}
	}
	for _, c := range []struct {
		dev, rest, payload string
		param              string
		value              any // nil: must be rejected
	}{
		{"HM-LC-Sw1-Pl", "1/STATE", "true", "STATE", true},
		{"HM-LC-Dim1TPBU-FM", "1/LEVEL", "0.5", "LEVEL", 0.5},
		{"HM-LC-Dim1TPBU-FM", "1/LEVEL", "1", "LEVEL", 1.0},
		{"HmIP-BROLL", "4/COVER", "OPEN", "LEVEL", 1.0},
		{"HmIP-BROLL", "4/COVER", "STOP", "STOP", true},
		{"HmIP-BROLL", "4/COVER", "UP", "", nil},
		{"HmIP-BROLL", "3/LEVEL", "1", "", nil}, // transmitter: read only
		{"HM-LC-Dim1TPBU-FM", "1/LEVEL", "50", "", nil},
		{"HM-LC-Dim1TPBU-FM", "1/LEVEL", "NaN", "", nil},
		{"HM-LC-Sw1-Pl", "1/STATE", "maybe", "", nil},
		{"HM-LC-Sw1-Pl", "1/INSTALL_TEST", "true", "", nil},
		{"HM-LC-Sw1-Pl", "0/STICKY_UNREACH", "false", "", nil},
		{"HM-LC-Sw1-Pl", "99/STATE", "true", "", nil},
		{"HM-LC-Sw1-Pl", "STATE", "true", "", nil},
	} {
		w, err := b.resolve(message{"hm/set/" + addr[c.dev] + "/" + c.rest, c.payload})
		if c.value == nil {
			if err == nil {
				t.Errorf("%s %s %q accepted: %+v", c.dev, c.rest, c.payload, w)
			}
			continue
		}
		if err != nil || w.param != c.param || w.value != c.value {
			t.Errorf("%s %s %q: %+v, %v", c.dev, c.rest, c.payload, w, err)
		}
	}
}
