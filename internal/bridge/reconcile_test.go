package bridge

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/config"
)

// fakeMQTT records what is published.
type fakeMQTT struct {
	mqtt.Client
	sent []string
}

func (f *fakeMQTT) Publish(topic string, _ byte, retained bool, payload any) mqtt.Token {
	f.sent = append(f.sent, fmt.Sprintf("%s=%v retained=%v", topic, payload, retained))
	return &mqtt.DummyToken{}
}

func (f *fakeMQTT) take() []string { s := f.sent; f.sent = nil; return s }

func testBridge(t *testing.T) (*Bridge, *fakeMQTT, map[string]string) {
	t.Helper()
	devices, err := ccu.ReadFile("../../testdata/devices.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(&config.Config{TopicPrefix: "hm", DiscoveryPrefix: "ha"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	f, addr := &fakeMQTT{}, map[string]string{}
	b.mqtt = f
	for _, d := range devices {
		addr[d.Type] = d.Address
		for _, c := range d.Channels {
			b.channels[c.Address] = entry{d, c}
		}
	}
	return b, f, addr
}

func expect(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestReconcile(t *testing.T) {
	b, f, addr := testBridge(t)
	motion := addr["HM-Sen-MDIR-WM55"] + ":3"
	topic := b.topics.State(motion, "MOTION")
	event := func(v bool) ccu.Event { return ccu.Event{Channel: motion, Param: "MOTION", Value: v} }
	read := func(raw string, started time.Time) snapshot {
		return snapshot{values: []ccu.Value{{Channel: motion, Param: "MOTION", Raw: raw}}, started: started}
	}
	events := make(chan ccu.Event, 4)
	later := time.Now().Add(time.Minute)

	b.event(event(true))
	f.take()

	b.reconcile(read("false", time.Now()), events)
	expect(t, "ReGa may be behind a recent event", f.take())

	b.reconcile(read("true", later), events)
	expect(t, "same value", f.take())

	b.reconcile(snapshot{err: context.DeadlineExceeded, started: later}, events)
	expect(t, "failed", f.take())

	b.reconcile(read("false", later), events)
	expect(t, "missed event", f.take(), topic+"=false retained=true")
	b.reconcile(read("false", later), events)
	expect(t, "only once", f.take())

	// An event that is still waiting is newer than the snapshot.
	events <- event(true)
	b.reconcile(read("false", time.Now()), events)
	expect(t, "waiting event", f.take(), topic+"=true retained=true")

	b.loadedAt = later.Add(time.Second)
	b.reconcile(read("false", later), events)
	expect(t, "loaded again", f.take())
}

func TestReconcileValues(t *testing.T) {
	b, f, addr := testBridge(t)
	dimmer, blind, motion := addr["HM-LC-Dim1TPBU-FM"], addr["HmIP-BROLL"], addr["HM-Sen-MDIR-WM55"]
	b.states[b.topics.State(dimmer+":1", "LEVEL")] = "0.335001"
	b.states[b.topics.State(blind+":3", "LEVEL")] = "1"
	b.states[b.topics.State(blind+":3", "COVER")] = "open"
	b.reconcile(snapshot{started: time.Now(), values: []ccu.Value{
		{Channel: dimmer + ":1", Param: "LEVEL", Raw: "0.335000"},   // only rounded
		{Channel: motion + ":0", Param: "RSSI_DEVICE", Raw: "-70"},  // not reliable
		{Channel: motion + ":1", Param: "PRESS_SHORT", Raw: "true"}, // a key press is no state
		{Channel: "UNKNOWN:1", Param: "STATE", Raw: "true"},         // unknown device
		{Channel: blind + ":3", Param: "LEVEL", Raw: "0.000000"},    // the cover state follows
	}}, nil)
	expect(t, "values", f.take(),
		b.topics.State(blind+":3", "LEVEL")+"=0 retained=true",
		b.topics.State(blind+":3", "COVER")+"=closed retained=true")
}

func TestReadSnapshot(t *testing.T) {
	b, f, addr := testBridge(t)
	motion := addr["HM-Sen-MDIR-WM55"] + ":3"
	b.states[b.topics.State(motion, "MOTION")] = "true"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "C\t%s\tBad\t\r\nP\tBidCos-RF.%s.MOTION\t1700000000\tfalse\r\n", motion, motion)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	b.ccu.Host = host
	b.ccu.RegaPort, _ = strconv.Atoi(port)

	out := make(chan snapshot, 1)
	b.readSnapshot(context.Background(), out)
	b.reconcile(<-out, nil)
	expect(t, "read from ReGa", f.take(), b.topics.State(motion, "MOTION")+"=false retained=true")
}

func TestNextCheck(t *testing.T) {
	if d := nextCheck(time.Second); d != time.Minute {
		t.Errorf("fast CCU: %v", d)
	}
	if d := nextCheck(6 * time.Second); d != 2*time.Minute {
		t.Errorf("slow CCU: %v", d)
	}
}
