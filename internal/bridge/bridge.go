// Package bridge connects the CCU to MQTT.
package bridge

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/config"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ha"
)

type entry struct {
	dev *ccu.Device
	ch  *ccu.Channel
}

type message struct{ topic, payload string }

// Bridge is the running service.
type Bridge struct {
	cfg     *config.Config
	version string
	topics  ha.Topics
	ccu     *ccu.Client
	mqtt    mqtt.Client
	cmds    chan message
	refresh chan struct{}
	sysPoll chan struct{}

	mu       sync.Mutex
	channels map[string]entry
	configs  map[string]string    // current discovery messages
	states   map[string]string    // last retained states
	seen     map[string]bool      // own discovery topics found on the broker
	eventAt  map[string]time.Time // last event of a state topic
	loadedAt time.Time            // last time all values were loaded
	keys     []string             // datapoints of all keys
	sysVars  map[string]*ccu.SysVar
	sysGone  map[string]string // platforms of deleted system variables
}

// New creates a bridge without connecting.
func New(cfg *config.Config, version string) (*Bridge, error) {
	c, err := ccu.NewClient(cfg.CCU.Host, cfg.CCU.Interfaces)
	if err != nil {
		return nil, err
	}
	return &Bridge{cfg: cfg, version: version, ccu: c,
		topics: ha.Topics{Prefix: cfg.TopicPrefix, Discovery: cfg.DiscoveryPrefix},
		cmds:   make(chan message, 256), refresh: make(chan struct{}, 1), sysPoll: make(chan struct{}, 1),
		channels: map[string]entry{}, configs: map[string]string{}, states: map[string]string{}, seen: map[string]bool{},
		eventAt: map[string]time.Time{}, sysGone: map[string]string{}}, nil
}

func (b *Bridge) options(clientID string) (*mqtt.ClientOptions, error) {
	o := mqtt.NewClientOptions().AddBroker(b.cfg.MQTT.Broker).SetClientID(clientID).
		SetUsername(b.cfg.MQTT.Username).SetPassword(b.cfg.MQTT.Password).
		SetConnectRetry(true).SetConnectRetryInterval(10 * time.Second).SetMaxReconnectInterval(time.Minute)
	if f := b.cfg.MQTT.CAFile; f != "" {
		pem, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificate in %s", f)
		}
		o.SetTLSConfig(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12})
	}
	return o, nil
}

func (b *Bridge) publish(topic, payload string, retain bool) {
	b.mqtt.Publish(topic, 1, retain, payload)
}

func (b *Bridge) state(topic, payload string) {
	b.mu.Lock()
	b.states[topic] = payload
	b.eventAt[topic] = time.Now()
	b.mu.Unlock()
	b.publish(topic, payload, true)
}

func (b *Bridge) requestRefresh() {
	select {
	case b.refresh <- struct{}{}:
	default:
	}
}

func (b *Bridge) onConnect(c mqtt.Client) {
	slog.Info("mqtt connected", "broker", b.cfg.MQTT.Broker)
	c.Subscribe(b.topics.Prefix+"/set/#", 1, func(_ mqtt.Client, m mqtt.Message) {
		// A retained command would act again on every reconnect.
		if m.Retained() {
			slog.Warn("retained command ignored", "topic", m.Topic())
			return
		}
		select {
		case b.cmds <- message{m.Topic(), string(m.Payload())}:
		default:
			slog.Error("command queue full", "topic", m.Topic())
		}
	})
	c.Subscribe(b.topics.Discovery+"/status", 1, func(_ mqtt.Client, m mqtt.Message) {
		if string(m.Payload()) == "online" {
			b.requestRefresh()
		}
	})
	c.Subscribe(b.topics.Discovery+"/device/+/config", 1, func(_ mqtt.Client, m mqtt.Message) {
		if len(m.Payload()) > 0 && b.own(m.Topic(), m.Payload()) {
			b.mu.Lock()
			b.seen[m.Topic()] = true
			b.mu.Unlock()
			b.removeStale()
		}
	})
	b.requestRefresh()
}

// own reports whether a discovery message was written by this configuration.
func (b *Bridge) own(topic string, payload []byte) bool {
	var p struct {
		Origin       struct{ Name string }
		Availability []struct{ Topic string }
	}
	return strings.HasPrefix(topic, b.topics.Discovery+"/device/hm_") && json.Unmarshal(payload, &p) == nil &&
		p.Origin.Name == ha.Origin && len(p.Availability) > 0 && p.Availability[0].Topic == b.topics.Bridge()
}

// removeStale deletes discovery messages of devices that no longer exist.
func (b *Bridge) removeStale() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.channels) == 0 {
		return // devices not loaded yet
	}
	for t := range b.seen {
		if t == b.topics.Config(ha.SysDevice) && b.sysVars == nil {
			continue // not read yet
		}
		if _, ok := b.configs[t]; !ok {
			slog.Info("removing stale device", "topic", t)
			b.publish(t, "", true)
			delete(b.seen, t)
		}
	}
}

func (b *Bridge) publishAll() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.publish(b.topics.Bridge(), "online", true)
	for t, p := range b.configs {
		b.publish(t, p, true)
		b.seen[t] = true
	}
	for t, p := range b.states {
		b.publish(t, p, true)
	}
}

func (b *Bridge) load(ctx context.Context, l *ccu.Listener) error {
	devices, _, err := b.ccu.Load(ctx)
	if err != nil {
		return err
	}
	channels, configs := map[string]entry{}, map[string]string{}
	for _, d := range devices {
		for _, c := range d.Channels {
			channels[c.Address] = entry{d, c}
		}
		if p := ha.Device(b.topics, d, b.version); p != nil {
			j, err := json.Marshal(p)
			if err != nil {
				return err
			}
			configs[b.topics.Config(d.Address)] = string(j)
		}
	}
	b.mu.Lock()
	sys := b.topics.Config(ha.SysDevice)
	if p, ok := b.configs[sys]; ok {
		configs[sys] = p
	}
	b.channels, b.configs, b.keys = channels, configs, ccu.Keys(devices)
	b.mu.Unlock()
	l.SetDevices(devices)
	slog.Info("devices loaded", "devices", len(devices), "channels", len(channels), "discovery", len(configs))
	return nil
}

// loadValues publishes the values cached by the CCU.
func (b *Bridge) loadValues(ctx context.Context) error {
	values, err := b.ccu.Values(ctx)
	if err != nil {
		return err
	}
	b.mu.Lock()
	// A device without a cached UNREACH value would stay unavailable forever.
	for a, e := range b.channels {
		if _, ok := e.ch.Params["UNREACH"]; ok {
			if t := b.topics.State(a, "UNREACH"); b.states[t] == "" {
				b.states[t] = "false"
			}
		}
	}
	for _, v := range values {
		if _, p, ok := b.cached(v); ok {
			b.states[b.topics.State(v.Channel, v.Param)] = ccu.Format(v.Param, p, v.Raw)
		}
	}
	for _, e := range b.channels {
		if t, s, ok := b.cover(e.ch); ok {
			b.states[t] = s
		}
	}
	b.loadedAt = time.Now()
	b.mu.Unlock()
	return nil
}

// cached returns the datapoint of a value read from ReGa if it has a state topic. b.mu must be held.
func (b *Bridge) cached(v ccu.Value) (entry, ccu.Param, bool) {
	e, ok := b.channels[v.Channel]
	if !ok || ccu.IsVirtualRemote(e.dev.Type) {
		return entry{}, ccu.Param{}, false
	}
	p, ok := e.ch.Params[v.Param]
	return e, p, ok && p.Readable() && p.Type != "ACTION"
}

// cover returns the combined state of a blind. b.mu must be held.
func (b *Bridge) cover(c *ccu.Channel) (topic, state string, ok bool) {
	m, ok := ha.MotionParam(c)
	if !ok {
		return "", "", false
	}
	s := ha.CoverState(b.states[b.topics.State(c.Address, "LEVEL")], b.states[b.topics.State(c.Address, m)])
	return b.topics.State(c.Address, ha.CoverParam), s, true
}

func (b *Bridge) event(e ccu.Event) {
	b.mu.Lock()
	x, ok := b.channels[e.Channel]
	b.mu.Unlock()
	if !ok {
		return // central pseudo device or not loaded yet
	}
	p, ok := x.ch.Params[e.Param]
	if !ok {
		return
	}
	if t, ok := ha.KeyEvent(e.Param); ok {
		b.publish(b.topics.Event(e.Channel), `{"event_type":"`+t+`"}`, false)
		return
	}
	if p.Type != "ACTION" {
		b.state(b.topics.State(e.Channel, e.Param), ccu.Format(e.Param, p, e.Value))
		b.mu.Lock()
		t, s, ok := b.cover(x.ch)
		ok = ok && b.states[t] != s
		b.mu.Unlock()
		if ok {
			b.state(t, s)
		}
	}
}

type write struct {
	iface, channel, param string
	value                 any
}

// resolve validates a command and translates it to one datapoint write.
func (b *Bridge) resolve(c message) (*write, error) {
	f := strings.Split(strings.TrimPrefix(c.topic, b.topics.Prefix+"/set/"), "/")
	if len(f) != 3 {
		return nil, errors.New("topic must be set/<device>/<channel>/<datapoint>")
	}
	b.mu.Lock()
	e, ok := b.channels[f[0]+":"+f[1]]
	b.mu.Unlock()
	if !ok {
		return nil, errors.New("unknown channel")
	}
	param, payload := f[2], c.payload
	if param == ha.CoverParam {
		switch payload {
		case "OPEN":
			param, payload = "LEVEL", "1"
		case "CLOSE":
			param, payload = "LEVEL", "0"
		case "STOP":
			param, payload = "STOP", "true"
		default:
			return nil, fmt.Errorf("invalid cover command %q", payload)
		}
	}
	p, ok := e.ch.Params[param]
	if !ok || !p.Writable() {
		return nil, errors.New("datapoint is not writable")
	}
	// Channel 0 and internal datapoints trigger things like the bootloader.
	if e.ch.Index == 0 || p.Flags&ccu.FlagInternal != 0 {
		return nil, errors.New("internal datapoint")
	}
	v, err := ccu.Parse(p, payload)
	if err != nil {
		return nil, err
	}
	return &write{e.dev.Interface, e.ch.Address, param, v}, nil
}

func (b *Bridge) execute(ctx context.Context, c message) {
	if key, ok := strings.CutPrefix(c.topic, b.topics.SysSet("")); ok {
		b.setSysVar(ctx, key, c.payload)
		return
	}
	w, err := b.resolve(c)
	if err != nil {
		slog.Warn("command rejected", "topic", c.topic, "payload", c.payload, "err", err)
		return
	}
	if b.cfg.ReadOnly {
		slog.Warn("read-only mode, command not sent", "channel", w.channel, "param", w.param, "value", w.value)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := b.ccu.SetValue(ctx, w.iface, w.channel, w.param, w.value); err != nil {
		slog.Error("command failed", "channel", w.channel, "param", w.param, "value", w.value, "err", err)
		return
	}
	slog.Info("command sent", "channel", w.channel, "param", w.param, "value", w.value)
}

func (b *Bridge) callbackHost() (string, error) {
	if b.cfg.Callback.Host != "" {
		return b.cfg.Callback.Host, nil
	}
	c, err := net.Dial("udp", net.JoinHostPort(b.cfg.CCU.Host, "2001"))
	if err != nil {
		return "", err
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

// syncKeys makes the CCU receive all key presses and returns when to check again.
func (b *Bridge) syncKeys(ctx context.Context) time.Duration {
	b.mu.Lock()
	keys := b.keys
	b.mu.Unlock()
	name := ccu.KeyProgramName(b.cfg.MQTT.ClientID)
	added, removed, err := b.ccu.SyncKeyProgram(ctx, name, keys)
	if err != nil {
		slog.Warn("updating the program for the keys failed", "program", name, "err", err)
		return keysRetry
	}
	if added > 0 || removed > 0 {
		slog.Info("program for the keys updated", "program", name, "added", added, "removed", removed)
	}
	return keysEvery
}

const (
	keysEvery = time.Hour // somebody may have changed the program
	keysRetry = 5 * time.Minute

	pingAfter   = time.Minute
	resubscribe = 3 * time.Minute
)

// Run works until ctx is cancelled.
func (b *Bridge) Run(ctx context.Context) error {
	host, err := b.callbackHost()
	if err != nil {
		return err
	}
	l, err := ccu.NewListener(b.cfg.CCU.Host, b.cfg.MQTT.ClientID)
	if err != nil {
		return err
	}
	// On the CCU itself the callback server needs not be reachable from outside.
	bind := ""
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		bind = host
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(bind, fmt.Sprint(b.cfg.Callback.Port)))
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://%s:%d", host, b.cfg.Callback.Port)
	srv := &http.Server{Handler: l, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	o, err := b.options(b.cfg.MQTT.ClientID)
	if err != nil {
		return err
	}
	o.SetWill(b.topics.Bridge(), "offline", 1, true).SetOnConnectHandler(b.onConnect).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) { slog.Warn("mqtt connection lost", "err", err) })
	b.mqtt = mqtt.NewClient(o)
	b.mqtt.Connect()

	subscribed := map[string]bool{}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for i := range subscribed {
			if err := b.ccu.Unsubscribe(c, i, url); err != nil {
				slog.Warn("unsubscribe failed", "interface", i, "err", err)
			}
		}
		if b.mqtt.IsConnectionOpen() {
			b.mqtt.Publish(b.topics.Bridge(), 1, true, "offline").WaitTimeout(2 * time.Second)
		}
		b.mqtt.Disconnect(500)
	}()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case c := <-b.cmds:
				b.execute(ctx, c)
			}
		}
	}()

	loaded := false
	// sync brings everything up to date and (re)subscribes dead interfaces.
	sync := func(reload bool) {
		if reload || !loaded {
			if err := b.load(ctx, l); err != nil {
				slog.Error("loading devices failed", "err", err)
				loaded = false
				return
			}
			loaded = true
		}
		for _, i := range b.cfg.CCU.Interfaces {
			if subscribed[i] {
				continue
			}
			if err := b.ccu.Subscribe(ctx, i, url, l.ID(i)); err != nil {
				slog.Error("subscribe failed", "interface", i, "err", err)
				continue
			}
			subscribed[i] = true
			l.Touch(i)
			slog.Info("subscribed", "interface", i, "callback", url)
		}
		if err := b.loadValues(ctx); err != nil {
			slog.Error("loading values failed", "err", err)
		}
		select { // a refresh requested meanwhile is covered by publishAll
		case <-b.refresh:
		default:
		}
		b.publishAll()
		b.removeStale()
	}
	sync(true)

	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	snapshots := make(chan snapshot, 1)
	// Writing to ReGa may take a while, so the events must not wait for it.
	keysDone := make(chan time.Duration, 1)
	keys := time.NewTimer(0)
	defer keys.Stop()
	if b.cfg.ReadOnly {
		keys.Stop()
		slog.Warn("read-only mode, no program for the keys: the CCU may not receive all key presses")
	}
	keysBusy, keysAgain := false, false
	sysVars := make(chan sysSnapshot, 1)
	sys := time.NewTimer(0)
	defer sys.Stop()
	sysBusy, sysAgain := false, false
	check := time.NewTimer(checkEvery)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case e := <-l.Events:
			b.event(e)
		case <-check.C:
			if loaded {
				go b.readSnapshot(ctx, snapshots)
			} else {
				check.Reset(checkEvery)
			}
		case s := <-snapshots:
			b.reconcile(s, l.Events)
			check.Reset(nextCheck(s.took))
		case <-sys.C:
			if !loaded {
				sys.Reset(sysEvery)
				break
			}
			sysBusy = true
			go func() { sysVars <- b.readSysVars(ctx) }()
		case s := <-sysVars:
			b.updateSysVars(s)
			next := max(sysEvery, checkLoad*s.took)
			if sysAgain {
				next = 0
			}
			sysBusy, sysAgain = false, false
			sys.Reset(next)
		case <-b.sysPoll:
			if sysAgain = sysBusy; !sysBusy {
				sys.Reset(0)
			}
		case <-b.refresh:
			if loaded {
				b.publishAll()
			}
		case <-l.Changed:
			slog.Info("device list changed")
			sync(true)
			if keysAgain = keysBusy; !keysBusy && !b.cfg.ReadOnly {
				keys.Reset(0)
			}
		case <-keys.C:
			if !loaded {
				keys.Reset(time.Minute)
				break
			}
			keysBusy = true
			go func() { keysDone <- b.syncKeys(ctx) }()
		case next := <-keysDone:
			if keysAgain {
				next = 0
			}
			keysBusy, keysAgain = false, false
			keys.Reset(next)
		case <-tick.C:
			lost := !loaded
			for _, i := range b.cfg.CCU.Interfaces {
				idle := time.Since(l.LastSeen(i))
				switch {
				case !subscribed[i]:
					lost = true
				case idle > resubscribe:
					slog.Warn("interface silent, subscribing again", "interface", i, "idle", idle.Round(time.Second))
					delete(subscribed, i)
					lost = true
				case idle > pingAfter:
					if err := b.ccu.Ping(ctx, i, l.ID(i)); err != nil {
						slog.Warn("ping failed", "interface", i, "err", err)
					}
				}
			}
			if lost {
				sync(true)
			}
		}
	}
}

// Check tries to connect to the broker.
func (b *Bridge) Check() error {
	o, err := b.options(b.cfg.MQTT.ClientID + "-check")
	if err != nil {
		return err
	}
	c := mqtt.NewClient(o.SetConnectRetry(false).SetConnectTimeout(5 * time.Second))
	t := c.Connect()
	t.Wait()
	c.Disconnect(100)
	return t.Error()
}

// DeleteKeyProgram removes the program for the keys from the CCU.
func (b *Bridge) DeleteKeyProgram(ctx context.Context) error {
	return b.ccu.DeleteKeyProgram(ctx, ccu.KeyProgramName(b.cfg.MQTT.ClientID))
}

// Purge deletes all retained messages of this configuration from the broker.
func (b *Bridge) Purge() (int, error) {
	o, err := b.options(b.cfg.MQTT.ClientID + "-purge")
	if err != nil {
		return 0, err
	}
	c := mqtt.NewClient(o.SetConnectRetry(false).SetConnectTimeout(5 * time.Second))
	if t := c.Connect(); t.Wait() && t.Error() != nil {
		return 0, t.Error()
	}
	defer c.Disconnect(500)
	found := make(chan string, 65536)
	add := func(_ mqtt.Client, m mqtt.Message) {
		own := strings.HasPrefix(m.Topic(), b.topics.Prefix+"/") || b.own(m.Topic(), m.Payload())
		if m.Retained() && len(m.Payload()) > 0 && own {
			found <- m.Topic()
		}
	}
	for _, t := range []string{b.topics.Prefix + "/#", b.topics.Discovery + "/device/+/config"} {
		if s := c.Subscribe(t, 1, add); s.Wait() && s.Error() != nil {
			return 0, s.Error()
		}
	}
	time.Sleep(3 * time.Second)
	n := 0
	for len(found) > 0 {
		if t := c.Publish(<-found, 1, true, ""); t.Wait() && t.Error() != nil {
			return n, t.Error()
		}
		n++
	}
	return n, nil
}
