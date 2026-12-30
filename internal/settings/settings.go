// Package settings is the configuration page in the CCU's web interface.
package settings

import (
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/bridge"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/config"
)

//go:embed page.html
var page string

var tmpl = template.Must(template.New("page").Parse(page))

var interfaces = []struct{ ID, Label string }{
	{"BidCos-RF", "Homematic (Funk)"}, {"HmIP-RF", "Homematic IP"},
	{"BidCos-Wired", "Homematic Wired"}, {"VirtualDevices", "Heizungsgruppen"},
}

// Page serves the settings form.
type Page struct {
	ConfigPath string
	Service    string // rc.d script
	RegaURL    string
	Version    string
}

type option struct {
	ID, Label string
	On        bool
}

type view struct {
	Version, SID  string
	C             *config.Config
	Interfaces    []option
	HasPassword   bool
	OK, Err       string
	Warnings      []string
	NotYetSaved   bool
	Authenticated bool
}

var sidRE = regexp.MustCompile(`^@([0-9A-Za-z]{10})@$`)

// session asks ReGa whether the WebUI session id is valid.
func (p *Page) session(sid string) bool {
	m := sidRE.FindStringSubmatch(sid)
	if m == nil {
		return false
	}
	c := http.Client{Timeout: 10 * time.Second}
	r, err := c.Post(p.RegaURL, "text/plain", strings.NewReader("Write(system.GetSessionVarStr('"+m[1]+"'));"))
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil || r.StatusCode != http.StatusOK {
		return false
	}
	out, _, ok := strings.Cut(string(b), "<xml>") // the script output precedes the variables
	return ok && strings.TrimSpace(out) != ""
}

func (p *Page) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	v := &view{Version: p.Version, SID: r.FormValue("sid")}
	if !p.session(v.SID) {
		w.WriteHeader(http.StatusForbidden)
		_ = tmpl.Execute(w, v)
		return
	}
	v.Authenticated = true
	old, err := config.Load(p.ConfigPath)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			v.Warnings = append(v.Warnings, "Die gespeicherte Konfiguration ist ungültig: "+err.Error())
		}
		old = nil
	}
	v.C = config.Default()
	v.C.ReadOnly = true // a new installation must not switch anything by surprise
	if old != nil {
		c := *old
		v.C = &c
	}
	if r.Method == http.MethodPost {
		p.save(v, old, r)
	}
	v.NotYetSaved = old == nil && v.OK == ""
	v.HasPassword = v.C.MQTT.Password != ""
	for _, i := range interfaces {
		v.Interfaces = append(v.Interfaces, option{i.ID, i.Label, slices.Contains(v.C.CCU.Interfaces, i.ID)})
	}
	_ = tmpl.Execute(w, v)
}

func (p *Page) save(v *view, old *config.Config, r *http.Request) {
	c := v.C
	c.MQTT.Broker = r.PostFormValue("broker")
	c.MQTT.Username = strings.TrimSpace(r.PostFormValue("username"))
	if pw := r.PostFormValue("password"); pw != "" {
		c.MQTT.Password = pw
	}
	if r.PostFormValue("no_password") != "" {
		c.MQTT.Password = ""
	}
	c.TopicPrefix = r.PostFormValue("topic_prefix")
	c.DiscoveryPrefix = r.PostFormValue("discovery_prefix")
	c.ReadOnly = r.PostFormValue("read_only") != ""
	c.CCU.Interfaces = nil
	for _, i := range interfaces {
		if slices.Contains(r.PostForm["interface"], i.ID) {
			c.CCU.Interfaces = append(c.CCU.Interfaces, i.ID)
		}
	}
	if err := c.Validate(); err != nil {
		v.Err = "Nicht gespeichert: " + err.Error()
		return
	}
	// Remove what was published under the previous names.
	if old != nil && (old.MQTT.Broker != c.MQTT.Broker || old.TopicPrefix != c.TopicPrefix || old.DiscoveryPrefix != c.DiscoveryPrefix) {
		_ = p.service("stop")
		if b, err := bridge.New(old, p.Version); err == nil {
			if _, err := b.Purge(); err != nil {
				v.Warnings = append(v.Warnings, "Die alten Einträge auf dem Broker konnten nicht gelöscht werden: "+err.Error())
			}
		}
	}
	if err := c.Save(p.ConfigPath); err != nil {
		v.Err = "Nicht gespeichert: " + err.Error()
		_ = p.service("restart")
		return
	}
	if err := p.service("restart"); err != nil {
		v.Err = "Gespeichert, aber der Dienst ließ sich nicht neu starten: " + err.Error()
		return
	}
	v.OK = "Gespeichert, der Dienst wurde neu gestartet."
	if b, err := bridge.New(c, p.Version); err == nil {
		if err := b.Check(); err != nil {
			v.Warnings = append(v.Warnings, "Der MQTT-Broker ist nicht erreichbar: "+err.Error())
		}
	}
}

func (p *Page) service(action string) error {
	if out, err := exec.Command(p.Service, action).Output(); err != nil {
		return fmt.Errorf("%w %s", err, out)
	}
	return nil
}
