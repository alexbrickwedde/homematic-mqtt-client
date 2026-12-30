package settings

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/config"
)

func TestPage(t *testing.T) {
	rega := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "'validvalid'") {
			_, _ = io.WriteString(w, "1004;8;")
		}
		_, _ = io.WriteString(w, "<xml><exec>/rega.exe</exec></xml>")
	}))
	defer rega.Close()
	dir := t.TempDir()
	rc := filepath.Join(dir, "rc")
	if err := os.WriteFile(rc, []byte("#!/bin/sh\necho $1 >> "+dir+"/calls\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := &Page{ConfigPath: filepath.Join(dir, "config.json"), Service: rc, RegaURL: rega.URL, Version: "1"}
	do := func(method, sid string, f url.Values) (int, string) {
		var r *http.Request
		if method == "GET" {
			r = httptest.NewRequest("GET", "/?sid="+url.QueryEscape(sid), nil)
		} else {
			f.Set("sid", sid)
			r = httptest.NewRequest("POST", "/", strings.NewReader(f.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	form := func() url.Values {
		return url.Values{"broker": {"127.0.0.1:1"}, "username": {`"><script>x`}, "password": {"geheim"},
			"topic_prefix": {"hm"}, "discovery_prefix": {"ha"}, "interface": {"HmIP-RF", "evil"}, "read_only": {"1"}}
	}
	for _, sid := range []string{"", "@invalid000@", "validvalid", "@validvalid@x", "@'); evil('@"} {
		if c, b := do("GET", sid, nil); c != 403 || strings.Contains(b, "<form") {
			t.Errorf("GET sid %q: %d", sid, c)
		}
		if c, _ := do("POST", sid, form()); c != 403 {
			t.Errorf("POST sid %q: %d", sid, c)
		}
	}
	if _, err := os.Stat(p.ConfigPath); err == nil {
		t.Fatal("saved without session")
	}
	if c, b := do("GET", "@validvalid@", nil); c != 200 || !strings.Contains(b, "Noch nicht eingerichtet") || !strings.Contains(b, `name="read_only" value="1" checked`) {
		t.Fatalf("%d %s", c, b)
	}
	c, b := do("POST", "@validvalid@", form())
	if c != 200 || !strings.Contains(b, "Gespeichert") || strings.Contains(b, "geheim") || strings.Contains(b, "<script>") {
		t.Fatalf("%d %s", c, b)
	}
	// An empty password keeps the stored one.
	f := form()
	f.Set("password", "")
	f.Del("read_only")
	do("POST", "@validvalid@", f)
	g, err := config.Load(p.ConfigPath)
	if err != nil || g.MQTT.Password != "geheim" || g.ReadOnly || len(g.CCU.Interfaces) != 1 || g.MQTT.Broker != "tcp://127.0.0.1:1" {
		t.Fatalf("%+v %v", g, err)
	}
	if b, _ := os.ReadFile(dir + "/calls"); string(b) != "restart\nrestart\n" {
		t.Fatalf("%q", b)
	}
	f.Set("topic_prefix", "a/#")
	if _, b := do("POST", "@validvalid@", f); !strings.Contains(b, "Nicht gespeichert") {
		t.Fatal("invalid prefix saved")
	}
}
