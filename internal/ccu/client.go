package ccu

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/xmlrpc"
)

// DefaultPorts maps interface names to their XML-RPC endpoints.
var DefaultPorts = map[string]string{
	"BidCos-Wired":   "2000",
	"BidCos-RF":      "2001",
	"HmIP-RF":        "2010",
	"VirtualDevices": "9292/groups",
}

// Client talks to one CCU.
type Client struct {
	Host     string
	RegaPort int
	RPC      map[string]*xmlrpc.Client
	paramset map[string]map[string]Param
}

// NewClient creates a client for the given interfaces.
func NewClient(host string, interfaces []string) (*Client, error) {
	c := &Client{Host: host, RegaPort: 8181, RPC: map[string]*xmlrpc.Client{}, paramset: map[string]map[string]Param{}}
	for _, i := range interfaces {
		p, ok := DefaultPorts[i]
		if !ok {
			return nil, fmt.Errorf("unknown interface %q", i)
		}
		c.RPC[i] = xmlrpc.NewClient(fmt.Sprintf("http://%s:%s", host, p))
	}
	return c, nil
}

func str(v any) string { s, _ := v.(string); return s }
func num(v any) int    { n, _ := v.(int); return n }

// Load reads all devices, their descriptions, names and cached values.
func (c *Client) Load(ctx context.Context) ([]*Device, []Value, error) {
	var devices []*Device
	names := make([]string, 0, len(c.RPC))
	for n := range c.RPC {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, iface := range names {
		d, err := c.loadInterface(ctx, iface)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", iface, err)
		}
		devices = append(devices, d...)
	}
	r, err := c.readRega(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range devices {
		d.Name = r.names[d.Address]
		for _, ch := range d.Channels {
			ch.Name = r.names[ch.Address]
			ch.Rooms = r.rooms[ch.Address]
		}
	}
	return devices, r.values, nil
}

func (c *Client) loadInterface(ctx context.Context, iface string) ([]*Device, error) {
	rpc := c.RPC[iface]
	res, err := rpc.Call(ctx, "listDevices")
	if err != nil {
		return nil, err
	}
	list, ok := res.([]any)
	if !ok {
		return nil, fmt.Errorf("listDevices: unexpected %T", res)
	}
	var out []*Device
	byAddr := map[string]*Device{}
	for _, e := range list {
		m, _ := e.(map[string]any)
		if m != nil && str(m["PARENT"]) == "" {
			d := &Device{Interface: iface, Address: str(m["ADDRESS"]), Type: str(m["TYPE"]), Firmware: str(m["FIRMWARE"])}
			byAddr[d.Address] = d
			out = append(out, d)
		}
	}
	for _, e := range list {
		m, _ := e.(map[string]any)
		d := byAddr[str(m["PARENT"])]
		if d == nil {
			continue
		}
		ch := &Channel{Address: str(m["ADDRESS"]), Index: num(m["INDEX"]), Type: str(m["TYPE"])}
		// Identical hardware shares its description, so ask only once.
		key := strings.Join([]string{iface, d.Type, d.Firmware, fmt.Sprint(ch.Index), ch.Type}, "/")
		p, ok := c.paramset[key]
		if !ok {
			raw, err := rpc.Call(ctx, "getParamsetDescription", ch.Address, "VALUES")
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				slog.Warn("no paramset description", "channel", ch.Address, "type", ch.Type, "err", err)
			} else {
				p = parseParams(raw)
				c.paramset[key] = p
			}
		}
		ch.Params = p
		d.Channels = append(d.Channels, ch)
	}
	for _, d := range out {
		sort.Slice(d.Channels, func(i, j int) bool { return d.Channels[i].Index < d.Channels[j].Index })
	}
	return out, nil
}

func parseParams(raw any) map[string]Param {
	out := map[string]Param{}
	m, _ := raw.(map[string]any)
	for name, v := range m {
		d, _ := v.(map[string]any)
		if d == nil {
			continue
		}
		p := Param{Type: str(d["TYPE"]), Operations: num(d["OPERATIONS"]), Flags: num(d["FLAGS"]),
			Unit: str(d["UNIT"]), Min: d["MIN"], Max: d["MAX"]}
		if l, ok := d["VALUE_LIST"].([]any); ok {
			for _, e := range l {
				p.ValueList = append(p.ValueList, str(e))
			}
		}
		out[name] = p
	}
	return out
}

// SetValue writes one datapoint. This makes the device act.
func (c *Client) SetValue(ctx context.Context, iface, channel, param string, value any) error {
	rpc, ok := c.RPC[iface]
	if !ok {
		return fmt.Errorf("unknown interface %q", iface)
	}
	_, err := rpc.Call(ctx, "setValue", channel, param, value)
	return err
}
