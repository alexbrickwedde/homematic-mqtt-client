package ccu

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The CCU only receives PRESS_SHORT and PRESS_LONG of a key that is used by a
// program or a link. For all others it just gets INSTALL_TEST. Therefore a
// program without any action uses all keys.

// keyRead lists the conditions of the program: id and datapoint, which is
// empty if it does not exist any more.
const keyRead = `string i;
object p = dom.GetObject(ID_PROGRAMS).Get("%s");
if (p) {
  WriteLine("P\t" # p.Active());
  object r = p.Rule();
  integer n = r.RuleConditions().Count();
  if (n > 0) {
    foreach (i, system.GenerateEnum(0, n - 1)) {
      object c = r.RuleCondition(i);
      if (c) {
        string name = "";
        object s = c.CndSingleCondition(0);
        if (s) { object d = dom.GetObject(s.LeftVal()); if (d) { name = d.Name(); } }
        WriteLine("K\t" # c.ID() # "\t" # name);
      }
    }
  }
}
WriteLine("END");
`

// keyWrite creates or changes the program. The conditions are the same as those
// of the WebUI for "key pressed", combined with "or".
const keyWrite = `string k;
object ps = dom.GetObject(ID_PROGRAMS);
object p = ps.Get("%[1]s");
if (!p) {
  p = dom.CreateObject(OT_PROGRAM);
  p.Name("%[1]s");
  ps.Add(p.ID());
}
object r = p.Rule();
r.RuleOperatorType(2);
foreach (k, "%[2]s") { r.RuleDelCondition(k); }
foreach (k, "%[3]s") {
  object d = dom.GetObject(k);
  if (d) {
    object c = r.RuleAddCondition();
    c.CndOperatorType(2);
    object s = c.CndAddSingle();
    s.OperatorType(1);
    s.ConditionType(1);
    s.ConditionType2(1);
    s.ConditionChannel(d.Channel());
    s.LeftValType(ivtObjectId);
    s.LeftVal(d.ID());
    s.RightVal1ValType(ivtBinary);
    s.RightVal1(true);
    s.RightVal2ValType(ivtBinary);
    s.RightVal2(false);
  }
}
p.ProgramUpdate();
p.Active(true);
dom.RTUpdate(0);
WriteLine("END");
`

const keyDelete = `object p = dom.GetObject(ID_PROGRAMS).Get("%s");
if (p) { dom.DeleteObject(p.ID()); }
WriteLine("END");
`

// unsafeRE matches everything that must not get into a script.
var unsafeRE = regexp.MustCompile(`[^0-9A-Za-z_.:-]`)

// KeyProgramName returns the name of the program of a client.
func KeyProgramName(clientID string) string {
	return unsafeRE.ReplaceAllString(clientID, "_") + " Tasten"
}

// Keys returns the datapoints that have to be used by the program. Channels
// without a name are not known to ReGa yet.
func Keys(devices []*Device) []string {
	var out []string
	for _, d := range devices {
		if IsVirtualRemote(d.Type) {
			continue
		}
		for _, c := range d.Channels {
			if c.Name == "" {
				continue
			}
			for _, n := range []string{"PRESS_SHORT", "PRESS_LONG"} {
				k := d.Interface + "." + c.Address + "." + n
				if p, ok := c.Params[n]; ok && p.Operations&OpEvent != 0 && !unsafeRE.MatchString(k) {
					out = append(out, k)
				}
			}
		}
	}
	return out
}

type keyProgram struct {
	exists, active bool
	conditions     map[string]string // id -> datapoint
}

func (c *Client) readKeyProgram(ctx context.Context, name string) (*keyProgram, error) {
	out, err := c.runScript(ctx, fmt.Sprintf(keyRead, name))
	if err != nil {
		return nil, err
	}
	p := &keyProgram{conditions: map[string]string{}}
	for _, line := range out {
		f := strings.Split(line, "\t")
		switch {
		case f[0] == "P" && len(f) == 2:
			p.exists, p.active = true, f[1] == "true"
		case f[0] == "K" && len(f) == 3:
			p.conditions[f[1]] = f[2]
		}
	}
	return p, nil
}

// plan returns the ids to remove and the keys to add. A key is only removed if
// it is gone or its interface is not used, because a device may be missing in
// the list for a moment, and every change causes radio traffic.
func (p *keyProgram) plan(keys, interfaces []string) (remove, add []string) {
	have := map[string]bool{}
	for id, k := range p.conditions {
		iface, _, _ := strings.Cut(k, ".")
		if have[k] || !slices.Contains(interfaces, iface) {
			remove = append(remove, id)
			continue
		}
		have[k] = true
	}
	for _, k := range keys {
		if !have[k] {
			add = append(add, k)
		}
	}
	slices.Sort(remove)
	return remove, add
}

// SyncKeyProgram creates or updates the program and returns the number of
// added and removed keys.
func (c *Client) SyncKeyProgram(ctx context.Context, name string, keys []string) (added, removed int, err error) {
	old, err := c.readKeyProgram(ctx, name)
	if err != nil {
		return 0, 0, err
	}
	interfaces := make([]string, 0, len(c.RPC))
	for i := range c.RPC {
		interfaces = append(interfaces, i)
	}
	remove, add := old.plan(keys, interfaces)
	if len(remove) == 0 && len(add) == 0 && (old.active || !old.exists) {
		return 0, 0, nil
	}
	script := fmt.Sprintf(keyWrite, name, strings.Join(remove, `\t`), strings.Join(add, `\t`))
	if _, err := c.runScript(ctx, script); err != nil {
		return 0, 0, err
	}
	// ReGa hides most errors of a script, so look at the result.
	p, err := c.readKeyProgram(ctx, name)
	if err != nil {
		return 0, 0, err
	}
	if !p.exists || !p.active {
		return 0, 0, errors.New("program was not created")
	}
	remove, missing := p.plan(keys, interfaces)
	if len(remove) > 0 || len(missing) > 0 {
		return 0, 0, fmt.Errorf("%d keys not added, %d not removed, e.g. %s", len(missing), len(remove),
			strings.Join(append(missing, remove...)[:1], ""))
	}
	return len(add), len(old.conditions) + len(add) - len(p.conditions), nil
}

// DeleteKeyProgram removes the program if it exists.
func (c *Client) DeleteKeyProgram(ctx context.Context, name string) error {
	_, err := c.runScript(ctx, fmt.Sprintf(keyDelete, name))
	return err
}
