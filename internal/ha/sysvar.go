package ha

import (
	"fmt"
	"slices"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
)

// SysDevice is the name of the device with the system variables. No serial
// number looks like this.
const SysDevice = "SYS"

// SysState is the state topic of a system variable.
func (t Topics) SysState(key string) string { return t.Prefix + "/status/" + SysDevice + "/" + key }

// SysSet is the command topic of a system variable.
func (t Topics) SysSet(key string) string { return t.Prefix + "/set/" + SysDevice + "/" + key }

// SysVars returns the discovery payload for the system variables. removed
// contains the platforms of variables that were announced before: an entry
// with nothing but the platform makes Home Assistant delete the entity.
func SysVars(t Topics, vars []*ccu.SysVar, removed map[string]string, version string) map[string]any {
	cmps := m{}
	for key, platform := range removed {
		cmps[key] = m{"platform": platform}
	}
	for _, v := range vars {
		cmps[v.Key] = sysVar(t, v)
	}
	return m{"device": m{"identifiers": []string{"homematic_" + SysDevice}, "name": SysDevice,
		"manufacturer": "eQ-3", "model": "Systemvariablen"},
		"origin":       m{"name": Origin, "sw_version": version},
		"availability": []any{m{"topic": t.Bridge()}}, "availability_mode": "all", "components": cmps}
}

// SysPlatform returns the platform a variable is announced with.
func SysPlatform(v *ccu.SysVar) string { return sysVar(Topics{}, v)["platform"].(string) }

func sysVar(t Topics, v *ccu.SysVar) m {
	// The id stays the same if the variable is renamed.
	cfg := m{"unique_id": fmt.Sprintf("hm_%s_%d", SysDevice, v.ID), "name": v.Name, "state_topic": t.SysState(v.Key)}
	writable := v.Writable()
	platform := "sensor"
	switch v.Param.Type {
	case "BOOL":
		platform = "binary_sensor"
		if writable {
			platform = "switch"
		}
		cfg["payload_on"], cfg["payload_off"] = "true", "false"
		if v.Alarm {
			cfg["device_class"] = "problem"
		}
	case "ENUM":
		var opts []string
		for _, o := range v.Param.ValueList {
			if o != "" && !slices.Contains(opts, o) {
				opts = append(opts, o)
			}
		}
		if writable = writable && len(opts) > 0; writable {
			platform = "select"
		} else if len(opts) > 0 {
			cfg["device_class"] = "enum"
		}
		if len(opts) > 0 {
			cfg["options"] = opts
		}
	case "FLOAT", "INTEGER":
		if u := cleanUnit(v.Param.Unit); u != "" {
			cfg["unit_of_measurement"] = u
		}
		lo, ok1 := ccu.Number(v.Param.Min)
		hi, ok2 := ccu.Number(v.Param.Max)
		if writable = writable && ok1 && ok2 && lo < hi; writable {
			platform = "number"
			cfg["mode"], cfg["min"], cfg["max"], cfg["step"] = "box", lo, hi, 1.0
			if v.Param.Type == "FLOAT" {
				cfg["step"] = 0.001
			}
		} else {
			cfg["state_class"] = "measurement"
		}
	case "STRING":
		if writable {
			platform = "text"
		}
	}
	cfg["platform"] = platform
	if writable {
		cfg["command_topic"] = t.SysSet(v.Key)
	}
	if v.Internal {
		cfg["entity_category"] = "diagnostic"
		cfg["enabled_by_default"] = false
	}
	return cfg
}
