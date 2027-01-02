package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
)

func testVars() []*ccu.SysVar {
	return []*ccu.SysVar{
		{ID: 1, Key: "Regen", Name: "Regen", Param: ccu.Param{Type: "BOOL"}, Value: "false"},
		{ID: 2, Key: "Fass", Name: "Fass", Param: ccu.Param{Type: "FLOAT", Min: 0.0, Max: 1.0}, Value: "0"},
		{ID: 3, Key: "Alarm", Name: "Alarm", Param: ccu.Param{Type: "BOOL"}, Value: "false", Alarm: true},
		{ID: 4, Key: "Modus", Name: "Modus", Param: ccu.Param{Type: "ENUM", ValueList: []string{"aus", "an"}}, Value: "aus"},
		{ID: 5, Key: "Text", Name: "Text", Param: ccu.Param{Type: "STRING"}, Value: "x"},
		{ID: 6, Key: "Anzahl", Name: "Anzahl", Param: ccu.Param{Type: "INTEGER"}, Value: "0", Internal: true},
	}
}

func components(t *testing.T, config string) map[string]map[string]any {
	t.Helper()
	var p struct{ Components map[string]map[string]any }
	if err := json.Unmarshal([]byte(config), &p); err != nil {
		t.Fatal(err)
	}
	return p.Components
}

func TestUpdateSysVars(t *testing.T) {
	b, f, _ := testBridge(t)
	const config = "ha/device/hm_SYS/config"
	b.seen[config] = true
	b.removeStale()
	expect(t, "kept until the variables are read", f.take())

	b.updateSysVars(sysSnapshot{err: errors.New("x")})
	expect(t, "failed", f.take())

	b.updateSysVars(sysSnapshot{vars: testVars()})
	sent := f.take()
	if len(sent) != 7 || !strings.HasPrefix(sent[0], config+"=") || sent[1] != "hm/status/SYS/Regen=false retained=true" {
		t.Fatalf("first time: %q", sent)
	}
	if !b.own(config, []byte(b.configs[config])) {
		t.Error("not recognised as own message")
	}
	c := components(t, b.configs[config])
	for key, want := range map[string]string{"Regen": "switch", "Fass": "number", "Alarm": "binary_sensor",
		"Modus": "select", "Text": "text", "Anzahl": "sensor"} {
		_, command := c[key]["command_topic"]
		if c[key]["platform"] != want || command != (key != "Alarm" && key != "Anzahl") {
			t.Errorf("%s: %v", key, c[key])
		}
	}
	b.updateSysVars(sysSnapshot{vars: testVars()})
	expect(t, "unchanged", f.take())

	v := testVars()
	v[0].Value = "true"
	b.updateSysVars(sysSnapshot{vars: v})
	expect(t, "changed", f.take(), "hm/status/SYS/Regen=true retained=true")

	b.updateSysVars(sysSnapshot{vars: v[:5]})
	sent = f.take()
	if len(sent) != 2 || sent[1] != "hm/status/SYS/Anzahl= retained=true" {
		t.Errorf("deleted: %q", sent)
	}
	if e := components(t, b.configs[config])["Anzahl"]; len(e) != 1 || e["platform"] != "sensor" {
		t.Errorf("deleted entity: %v", e)
	}
	b.removeStale()
	expect(t, "not stale", f.take())
}

func TestSetSysVar(t *testing.T) {
	b, _, _ := testBridge(t)
	script := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		x, _ := io.ReadAll(r.Body)
		script = string(x)
		_, _ = io.WriteString(w, "OK\r\nEND\r\n")
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	b.ccu.Host = u.Hostname()
	b.ccu.RegaPort, _ = strconv.Atoi(u.Port())
	b.updateSysVars(sysSnapshot{vars: testVars()})

	set := func(key, payload string) string {
		script = ""
		b.execute(context.Background(), message{"hm/set/SYS/" + key, payload})
		_, x, _ := strings.Cut(script, ".State(")
		x, _, _ = strings.Cut(x, ");")
		return x
	}
	for _, c := range [][3]string{{"Regen", "true", "true"}, {"Fass", "1", `"1.000000".ToFloat()`},
		{"Modus", "an", `"1".ToInteger()`}, {"Text", " a", `"%20%61".UriDecode()`},
		{"Fass", "100", ""}, {"Modus", "auto", ""}, {"Regen", "vielleicht", ""},
		{"Alarm", "true", ""}, {"Anzahl", "1", ""}, {"Nichts", "1", ""}, {"Regen/x", "true", ""}} {
		if got := set(c[0], c[1]); got != c[2] {
			t.Errorf("%s=%s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
	if len(b.sysPoll) != 1 {
		t.Error("new value is not read")
	}
	b.cfg.ReadOnly = true
	if got := set("Regen", "true"); got != "" {
		t.Errorf("read-only: %q", got)
	}
}
