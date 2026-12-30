package ccu

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/xmlrpc"
)

func call(t *testing.T, l *Listener, remote, method string, args ...any) int {
	t.Helper()
	b, err := xmlrpc.EncodeCall(method, args...)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	l.ServeHTTP(w, r)
	return w.Code
}

func TestListener(t *testing.T) {
	l, err := NewListener("127.0.0.1", "x")
	if err != nil {
		t.Fatal(err)
	}
	ev := map[string]any{"methodName": "event", "params": []any{"x-HmIP-RF", "A:1", "LEVEL", 0.5}}
	if c := call(t, l, "10.9.9.9:1", "system.multicall", []any{ev}); c != 403 || len(l.Events) != 0 {
		t.Fatalf("foreign host accepted: %d", c)
	}
	call(t, l, "127.0.0.1:1", "system.multicall", []any{ev})
	if len(l.Events) != 1 {
		t.Fatal("event missing")
	}
	if e := <-l.Events; e != (Event{"HmIP-RF", "A:1", "LEVEL", 0.5}) || l.LastSeen("HmIP-RF").IsZero() {
		t.Fatalf("%+v", e)
	}
	l.SetDevices([]*Device{{Interface: "HmIP-RF", Address: "A"}})
	call(t, l, "127.0.0.1:1", "newDevices", "x-HmIP-RF", []any{map[string]any{"ADDRESS": "A", "PARENT": ""}})
	if len(l.Changed) != 0 {
		t.Fatal("known device reported as new")
	}
	call(t, l, "127.0.0.1:1", "newDevices", "x-HmIP-RF", []any{map[string]any{"ADDRESS": "B", "PARENT": ""}})
	if len(l.Changed) != 1 {
		t.Fatal("new device not reported")
	}
}

func TestFormat(t *testing.T) {
	enum := Param{Type: "ENUM", ValueList: []string{"CLOSED", "", "OPEN"}}
	for _, c := range []struct {
		name string
		p    Param
		in   any
		want string
	}{
		{"STATE", Param{Type: "BOOL"}, true, "true"}, {"STATE", Param{Type: "BOOL"}, "false", "false"},
		{"STATE", enum, 2, "OPEN"}, {"STATE", enum, "0", "CLOSED"}, {"STATE", enum, 1, Unknown}, {"STATE", enum, 9, Unknown},
		{"LEVEL", Param{Type: "FLOAT"}, "0.500000", "0.5"}, {"LEVEL", Param{Type: "FLOAT"}, 0.1 + 0.2, "0.3"},
		{"RSSI_DEVICE", Param{Type: "INTEGER"}, 65536, Unknown}, {"RSSI_DEVICE", Param{Type: "INTEGER"}, -70, "-70"},
	} {
		if g := Format(c.name, c.p, c.in); g != c.want {
			t.Errorf("%s %v: %q, want %q", c.name, c.in, g, c.want)
		}
	}
}
