package ccu

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// fakeRega keeps one program and understands the scripts of this package.
type fakeRega struct {
	exists, active bool
	broken         bool
	keys           map[string]string // id -> datapoint
	next, writes   int
}

var listRE = regexp.MustCompile(`foreach \(k, "(.*)"\)`)

func (f *fakeRega) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	s := string(b)
	switch {
	case f.broken:
		fmt.Fprint(w, "<xml><exec>/rega.exe</exec></xml>")
		return
	case strings.Contains(s, "DeleteObject"):
		f.exists, f.keys = false, map[string]string{}
	case strings.Contains(s, "CreateObject"):
		f.writes++
		f.exists, f.active = true, true
		l := listRE.FindAllStringSubmatch(s, -1)
		for _, id := range strings.Split(l[0][1], `\t`) {
			delete(f.keys, id)
		}
		for _, k := range strings.Split(l[1][1], `\t`) {
			if k != "" {
				f.next++
				f.keys[strconv.Itoa(f.next)] = k
			}
		}
	case f.exists:
		fmt.Fprintf(w, "P\t%v\r\n", f.active)
		for id, k := range f.keys {
			fmt.Fprintf(w, "K\t%s\t%s\r\n", id, k)
		}
	}
	fmt.Fprint(w, "END\r\n<xml><exec>/rega.exe</exec></xml>")
}

func TestSyncKeyProgram(t *testing.T) {
	f := &fakeRega{keys: map[string]string{}}
	s := httptest.NewServer(f)
	defer s.Close()
	u, _ := url.Parse(s.URL)
	c, err := NewClient(u.Hostname(), []string{"BidCos-RF"})
	if err != nil {
		t.Fatal(err)
	}
	c.RegaPort, _ = strconv.Atoi(u.Port())
	a, b, x := "BidCos-RF.A:1.PRESS_SHORT", "BidCos-RF.B:1.PRESS_SHORT", "HmIP-RF.X:1.PRESS_SHORT"
	check := func(step string, keys []string, added, removed, writes int) {
		t.Helper()
		n, m, err := c.SyncKeyProgram(context.Background(), "x Tasten", keys)
		if err != nil || n != added || m != removed || f.writes != writes {
			t.Fatalf("%s: added %d, removed %d, writes %d, %v", step, n, m, f.writes, err)
		}
	}
	check("no keys", nil, 0, 0, 0)
	check("create", []string{a}, 1, 0, 1)
	check("unchanged", []string{a}, 0, 0, 1)
	check("new key", []string{a, b}, 1, 0, 2)
	check("device missing for a moment", []string{a}, 0, 0, 2)
	f.active = false
	check("inactive", []string{a, b}, 0, 0, 3)
	f.keys["90"], f.keys["91"], f.keys["92"] = "", a, x // deleted, twice, interface not used
	check("remove", []string{a, b}, 0, 3, 4)
	if len(f.keys) != 2 {
		t.Fatal(f.keys)
	}
	f.broken = true
	if _, _, err := c.SyncKeyProgram(context.Background(), "x Tasten", []string{a}); err == nil {
		t.Fatal("failed script not noticed")
	}
	f.broken = false
	if err := c.DeleteKeyProgram(context.Background(), "x Tasten"); err != nil || f.exists {
		t.Fatal("not deleted", err)
	}
}

func TestKeys(t *testing.T) {
	key := map[string]Param{"PRESS_SHORT": {Operations: OpEvent | OpWrite}, "PRESS_LONG": {Operations: OpEvent},
		"INSTALL_TEST": {Operations: OpEvent}}
	ch := func(a, name string, p map[string]Param) []*Channel {
		return []*Channel{{Address: a, Name: name, Params: p}}
	}
	got := Keys([]*Device{
		{Interface: "BidCos-RF", Type: "HM-RC-12-B", Channels: ch("A:1", "WZ", key)},
		{Interface: "BidCos-RF", Type: "HM-RCV-50", Channels: ch("BidCoS-RF:1", "v", key)},
		{Interface: "BidCos-RF", Type: "HM-RC-8", Channels: ch("B:1", "", key)},
		{Interface: "BidCos-RF", Type: "HM-LC-Sw1-Pl", Channels: ch("C:1", "s", map[string]Param{"INSTALL_TEST": {Operations: OpEvent}})},
		{Interface: "BidCos-RF", Type: "bad", Channels: ch(`D:1"`, "bad", key)},
	})
	if want := []string{"BidCos-RF.A:1.PRESS_SHORT", "BidCos-RF.A:1.PRESS_LONG"}; !reflect.DeepEqual(got, want) {
		t.Fatal(got)
	}
	if n := KeyProgramName(`a"b`); n != "a_b Tasten" {
		t.Fatal(n)
	}
}
