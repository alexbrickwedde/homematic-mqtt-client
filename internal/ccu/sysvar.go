package ccu

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/xmlrpc"
)

// SysVar is a system variable of the CCU.
type SysVar struct {
	ID       int
	Key      string // unique name for topics
	Name     string
	Param    Param
	Value    string // MQTT payload
	Alarm    bool
	Internal bool // maintained by the CCU itself
}

// Writable reports whether the variable may be set. Alarms have to be
// acknowledged on the CCU.
func (v *SysVar) Writable() bool { return !v.Alarm && !v.Internal }

// Texts are encoded, because they may contain tabs and line breaks.
const sysVarRead = `string i;
foreach (i, dom.GetObject(ID_SYSTEM_VARIABLES).EnumIDs()) {
  object v = dom.GetObject(i);
  if (v) {
    Write("V\t" # v.ID() # "\t" # v.Name().UriEncode() # "\t" # v.ValueType() # "\t" # v.ValueSubType());
    Write("\t" # v.IsTypeOf(OT_ALARMDP) # "\t" # v.Internal() # "\t" # v.Visible());
    Write("\t" # v.ValueUnit().UriEncode() # "\t" # v.ValueMin() # "\t" # v.ValueMax() # "\t" # v.ValueList().UriEncode());
    WriteLine("\t" # v.Value().ToString().UriEncode());
  }
}
WriteLine("END");
`

const sysVarWrite = `object v = dom.GetObject(%d);
if (v) {
  if (v.IsTypeOf(OT_VARDP)) {
    if (v.ValueType() == %s) { v.State(%s); WriteLine("OK"); }
  }
}
WriteLine("END");
`

// regaText decodes the output of UriEncode.
func regaText(s string) string {
	b, err := url.PathUnescape(s)
	if err != nil {
		return s
	}
	return xmlrpc.Latin1ToUTF8([]byte(b))
}

// regaLiteral returns an expression for a text that can't break out of its quotes.
func regaLiteral(s string) (string, error) {
	var b strings.Builder
	for _, r := range s {
		if r == 0 || r > 0xFF {
			return "", fmt.Errorf("character %q is not supported by the CCU", r)
		}
		fmt.Fprintf(&b, "%%%02X", r)
	}
	return `"` + b.String() + `".UriDecode()`, nil
}

// SysVars reads all system variables, sorted by id.
func (c *Client) SysVars(ctx context.Context) ([]*SysVar, error) {
	lines, err := c.runScript(ctx, sysVarRead)
	if err != nil {
		return nil, err
	}
	var out []*SysVar
	for _, l := range lines {
		if v := parseSysVar(l); v != nil {
			out = append(out, v)
		}
	}
	// The counters for alarms and service messages always exist.
	if len(out) == 0 {
		return nil, errors.New("rega: no system variables")
	}
	slices.SortFunc(out, func(a, b *SysVar) int { return a.ID - b.ID })
	used := map[string]bool{}
	for _, v := range out {
		v.Key = topicKey(v.Name)
		if v.Key == "" || used[v.Key] {
			v.Key = strings.TrimPrefix(fmt.Sprintf("%s_%d", v.Key, v.ID), "_")
		}
		used[v.Key] = true
	}
	return out, nil
}

func parseSysVar(line string) *SysVar {
	f := strings.Split(line, "\t")
	if len(f) != 13 || f[0] != "V" {
		return nil
	}
	id, err := strconv.Atoi(f[1])
	if err != nil {
		return nil
	}
	v := &SysVar{ID: id, Name: strings.TrimSpace(regaText(f[2])), Alarm: f[5] == "true",
		Internal: f[6] == "true" || f[7] != "true", Param: Param{Unit: regaText(f[8])}}
	limit := func(s string) any {
		if n, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			return n
		}
		return nil
	}
	switch f[3] { // ivtBinary, ivtFloat, ivtInteger, ivtString
	case "2":
		v.Param.Type = "BOOL"
	case "4":
		v.Param.Type = "FLOAT"
		v.Param.Min, v.Param.Max = limit(f[9]), limit(f[10])
	case "16":
		v.Param.Type = "INTEGER"
		v.Param.Min, v.Param.Max = limit(f[9]), limit(f[10])
		if f[4] == "29" { // istEnum
			v.Param = Param{Type: "ENUM", ValueList: strings.Split(regaText(f[11]), ";")}
		}
	case "20":
		v.Param.Type = "STRING"
	default:
		return nil
	}
	v.Value = Format("", v.Param, regaText(f[12]))
	return v
}

// SetSysVar writes a value returned by Parse.
func (c *Client) SetSysVar(ctx context.Context, v *SysVar, value any) error {
	var kind, expr string
	switch x := value.(type) {
	case bool:
		kind, expr = "ivtBinary", strconv.FormatBool(x)
	case int:
		kind, expr = "ivtInteger", fmt.Sprintf(`"%d".ToInteger()`, x)
	case float64:
		kind, expr = "ivtFloat", fmt.Sprintf(`"%s".ToFloat()`, strconv.FormatFloat(x, 'f', 6, 64))
	case string:
		l, err := regaLiteral(x)
		if err != nil {
			return err
		}
		kind, expr = "ivtString", l
	default:
		return fmt.Errorf("unsupported value %T", value)
	}
	out, err := c.runScript(ctx, fmt.Sprintf(sysVarWrite, v.ID, kind, expr))
	if err != nil {
		return err
	}
	if !slices.Contains(out, "OK") {
		return errors.New("system variable is gone or has another type")
	}
	return nil
}

var (
	umlauts = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "Ae", "Ö", "Oe", "Ü", "Ue", "ß", "ss")
	noKeyRE = regexp.MustCompile(`[^0-9A-Za-z_-]+`)
)

func topicKey(name string) string {
	return strings.Trim(noKeyRE.ReplaceAllString(umlauts.Replace(name), "_"), "_")
}
