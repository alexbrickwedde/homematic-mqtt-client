package ccu

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/xmlrpc"
)

// regaScript dumps names, rooms and cached values. Reading them from ReGa
// causes no radio traffic, unlike querying every device.
const regaScript = `string d; string c; string p; string r;
foreach (d, root.Devices().EnumUsedIDs()) {
  object od = dom.GetObject(d);
  if (od) {
    WriteLine("D\t" # od.Address() # "\t" # od.Name());
    foreach (c, od.Channels()) {
      object oc = dom.GetObject(c);
      if (oc) {
        Write("C\t" # oc.Address() # "\t" # oc.Name() # "\t");
        foreach (r, oc.ChnRoom()) { object ro = dom.GetObject(r); if (ro) { Write(ro.Name() # "|"); } }
        WriteLine("");
        foreach (p, oc.DPs().EnumUsedIDs()) {
          object op = dom.GetObject(p);
          if (op) { WriteLine("P\t" # op.Name() # "\t" # op.Timestamp().ToInteger() # "\t" # op.Value()); }
        }
      }
    }
  }
}
`

type regaData struct {
	names  map[string]string
	rooms  map[string][]string
	values []Value
}

func (c *Client) readRega(ctx context.Context) (*regaData, error) {
	out, err := c.postScript(ctx, regaScript)
	if err != nil {
		return nil, err
	}
	return parseRega(out), nil
}

// postScript runs a script in ReGa and returns its output.
func (c *Client) postScript(ctx context.Context, script string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	url := fmt.Sprintf("http://%s:%d/rega.exe", c.Host, c.RegaPort)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(script))
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("rega: HTTP %s", res.Status)
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	return xmlrpc.Latin1ToUTF8(b), nil
}

// runScript runs a script that prints END as its last line. Without it, the
// script was not understood or was aborted.
func (c *Client) runScript(ctx context.Context, script string) ([]string, error) {
	out, err := c.postScript(ctx, script)
	if err != nil {
		return nil, err
	}
	out, _, _ = strings.Cut(out, "<xml>") // the variables follow the output
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(out, "\r", "")), "\n")
	if lines[len(lines)-1] != "END" {
		return nil, errors.New("rega: script failed")
	}
	return lines[:len(lines)-1], nil
}

func parseRega(out string) *regaData {
	d := &regaData{names: map[string]string{}, rooms: map[string][]string{}}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		switch {
		case f[0] == "D" && len(f) == 3:
			d.names[f[1]] = f[2]
		case f[0] == "C" && len(f) == 4:
			d.names[f[1]] = f[2]
			for _, r := range strings.Split(f[3], "|") {
				if r != "" {
					d.rooms[f[1]] = append(d.rooms[f[1]], r)
				}
			}
		case f[0] == "P" && len(f) == 4:
			// Name is <interface>.<channel>.<param>; timestamp 0 means never received.
			n := strings.SplitN(f[1], ".", 3)
			if len(n) == 3 && f[2] != "0" && f[2] != "" && f[3] != "" {
				d.values = append(d.values, Value{Channel: n[1], Param: n[2], Raw: f[3]})
			}
		}
	}
	return d
}
