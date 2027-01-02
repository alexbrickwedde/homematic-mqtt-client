package ccu

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func sysClient(t *testing.T, answer func(script string) string) *Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		fmt.Fprint(w, answer(string(b))+"<xml><exec>/rega.exe</exec></xml>")
	}))
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	port, _ := strconv.Atoi(u.Port())
	return &Client{Host: u.Hostname(), RegaPort: port}
}

func TestSysVars(t *testing.T) {
	line := func(f ...string) string { return "V\t" + strings.Join(f, "\t") + "\r\n" }
	c := sysClient(t, func(string) string {
		return line("950", "Anwesenheit", "2", "2", "false", "false", "true", "", "", "", "", "true") +
			line("40", "Alarmmeldungen", "16", "0", "false", "true", "false", "", "0", "65000", "", "3") +
			line("51", "W%E4rme%2FK%FChlung", "16", "29", "false", "false", "true", "", "", "", "aus%3BW%E4rme", "1") +
			line("52", "Waerme_Kuehlung", "20", "11", "false", "false", "true", "", "", "", "", "a%09b%0A%3Cxml%3E") +
			line("53", "Regen", "4", "0", "false", "false", "true", "%B0C", "-1", "1.7e+308", "", "3.500000") +
			line("54", "Alarmzone%201", "2", "6", "true", "false", "true", "", "", "", "", "false") +
			line("55", "%3F", "2", "2", "false", "false", "true", "", "", "", "", "false") +
			"END\r\n"
	})
	vars, err := c.SysVars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, v := range vars {
		got = append(got, fmt.Sprintf("%d %s %s %q %v", v.ID, v.Key, v.Param.Type, v.Value, v.Writable()))
	}
	want := []string{`40 Alarmmeldungen INTEGER "3" false`, `51 Waerme_Kuehlung ENUM "Wärme" true`,
		`52 Waerme_Kuehlung_52 STRING "a\tb\n<xml>" true`, `53 Regen FLOAT "3.5" true`,
		`54 Alarmzone_1 BOOL "false" false`, `55 55 BOOL "false" true`, `950 Anwesenheit BOOL "true" true`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if p := vars[3].Param; p.Unit != "°C" || p.Min != -1.0 || p.Max != 1.7e308 {
		t.Errorf("limits: %+v", p)
	}
	for _, bad := range []string{"", "END\r\n"} {
		if _, err := sysClient(t, func(string) string { return bad }).SysVars(context.Background()); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestSetSysVar(t *testing.T) {
	script, answer := "", "OK\r\nEND\r\n"
	c := sysClient(t, func(s string) string { script = s; return answer })
	v := &SysVar{ID: 950}
	for _, x := range []struct {
		value any
		want  string
	}{
		{true, "== ivtBinary) { v.State(true);"},
		{2, `== ivtInteger) { v.State("2".ToInteger());`},
		{-3.5, `== ivtFloat) { v.State("-3.500000".ToFloat());`},
		{`ä");`, `== ivtString) { v.State("%E4%22%29%3B".UriDecode());`},
	} {
		if err := c.SetSysVar(context.Background(), v, x.value); err != nil || !strings.Contains(script, x.want) {
			t.Errorf("%v: %v\n%s", x.value, err, script)
		}
	}
	script = ""
	if err := c.SetSysVar(context.Background(), v, "€"); err == nil || script != "" {
		t.Errorf("unsupported character sent: %v %s", err, script)
	}
	answer = "END\r\n"
	if err := c.SetSysVar(context.Background(), v, true); err == nil {
		t.Error("missing variable not reported")
	}
}
