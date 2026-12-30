package ccu

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/xmlrpc"
)

// Event is a datapoint change pushed by the CCU.
type Event struct {
	Interface, Channel, Param string
	Value                     any
}

// Listener is the XML-RPC server the CCU calls back.
type Listener struct {
	Events  chan Event
	Changed chan struct{} // the device list changed

	idPrefix string
	allowed  []net.IP
	mu       sync.Mutex
	last     map[string]time.Time
	known    map[string][]any
	addrs    map[string]bool
}

// NewListener accepts calls only from the CCU host.
func NewListener(host, idPrefix string) (*Listener, error) {
	ips, err := net.LookupIP(host)
	if err != nil {
		return nil, err
	}
	return &Listener{Events: make(chan Event, 4096), Changed: make(chan struct{}, 1), idPrefix: idPrefix,
		allowed: ips, last: map[string]time.Time{}, known: map[string][]any{}, addrs: map[string]bool{}}, nil
}

// ID is the interface id the CCU sends back with every event.
func (l *Listener) ID(iface string) string { return l.idPrefix + "-" + iface }

// SetDevices tells the listener which devices are already known.
func (l *Listener) SetDevices(devices []*Device) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.known, l.addrs = map[string][]any{}, map[string]bool{}
	for _, d := range devices {
		l.addrs[d.Address] = true
		l.known[d.Interface] = append(l.known[d.Interface], map[string]any{"ADDRESS": d.Address, "VERSION": 0})
		for _, c := range d.Channels {
			l.known[d.Interface] = append(l.known[d.Interface], map[string]any{"ADDRESS": c.Address, "VERSION": 0})
		}
	}
}

// LastSeen returns when an interface called back last.
func (l *Listener) LastSeen(iface string) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last[iface]
}

// Touch marks an interface as alive.
func (l *Listener) Touch(iface string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last[iface] = time.Now()
}

func (l *Listener) changed() {
	select {
	case l.Changed <- struct{}{}:
	default:
	}
}

func (l *Listener) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip, ok := net.ParseIP(host), false
	for _, a := range l.allowed {
		ok = ok || a.Equal(ip)
	}
	if !ok {
		slog.Warn("callback from foreign host rejected", "remote", host)
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var body []byte
	method, args, err := xmlrpc.DecodeCall(http.MaxBytesReader(w, r.Body, 32<<20))
	if err != nil {
		slog.Warn("invalid callback", "err", err)
		body = xmlrpc.EncodeFault(-1, "invalid request")
	} else if body, err = xmlrpc.EncodeResponse(l.dispatch(method, args)); err != nil {
		body = xmlrpc.EncodeFault(-1, "internal error")
	}
	w.Header().Set("Content-Type", "text/xml; charset=ISO-8859-1")
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	_, _ = w.Write(body)
}

func (l *Listener) dispatch(method string, args []any) any {
	arg := func(i int) string {
		if i < len(args) {
			return str(args[i])
		}
		return ""
	}
	iface, ours := strings.CutPrefix(arg(0), l.idPrefix+"-")
	if ours {
		l.Touch(iface)
	}
	switch method {
	case "system.multicall":
		out := []any{}
		if len(args) > 0 {
			calls, _ := args[0].([]any)
			for _, c := range calls {
				m, _ := c.(map[string]any)
				p, _ := m["params"].([]any)
				out = append(out, []any{l.dispatch(str(m["methodName"]), p)})
			}
		}
		return out
	case "system.listMethods":
		return []any{"system.multicall", "system.listMethods", "event", "listDevices", "newDevices",
			"deleteDevices", "updateDevice", "replaceDevice", "readdedDevice"}
	case "event":
		if ours && len(args) == 4 && arg(2) != "PONG" {
			select {
			case l.Events <- Event{Interface: iface, Channel: arg(1), Param: arg(2), Value: args[3]}:
			default:
				slog.Error("event queue full, event dropped", "channel", arg(1), "param", arg(2))
			}
		}
	case "listDevices":
		l.mu.Lock()
		defer l.mu.Unlock()
		if k := l.known[iface]; k != nil {
			return k
		}
		return []any{}
	case "newDevices":
		// Sent after every init; only react to devices that are really new.
		if len(args) == 2 {
			list, _ := args[1].([]any)
			l.mu.Lock()
			isNew := false
			for _, e := range list {
				m, _ := e.(map[string]any)
				isNew = isNew || (str(m["PARENT"]) == "" && str(m["ADDRESS"]) != "" && !l.addrs[str(m["ADDRESS"])])
			}
			l.mu.Unlock()
			if isNew {
				l.changed()
			}
		}
	case "deleteDevices", "replaceDevice", "readdedDevice":
		l.changed()
	}
	return ""
}

// Subscribe registers the callback URL at one interface.
func (c *Client) Subscribe(ctx context.Context, iface, url, id string) error {
	_, err := c.RPC[iface].Call(ctx, "init", url, id)
	return err
}

// Unsubscribe removes the callback URL again.
func (c *Client) Unsubscribe(ctx context.Context, iface, url string) error {
	_, err := c.RPC[iface].Call(ctx, "init", url, "")
	return err
}

// Ping asks an interface to send a PONG event.
func (c *Client) Ping(ctx context.Context, iface, id string) error {
	_, err := c.RPC[iface].Call(ctx, "ping", id)
	return err
}

// Values reads the cached datapoint values from ReGa.
func (c *Client) Values(ctx context.Context) ([]Value, error) {
	r, err := c.readRega(ctx)
	if err != nil {
		return nil, err
	}
	return r.values, nil
}
