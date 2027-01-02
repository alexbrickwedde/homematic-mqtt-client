package bridge

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ha"
)

// The CCU sends no events for system variables.
const sysEvery = 10 * time.Second

type sysSnapshot struct {
	vars []*ccu.SysVar
	took time.Duration
	err  error
}

func (b *Bridge) readSysVars(ctx context.Context) sysSnapshot {
	started := time.Now()
	vars, err := b.ccu.SysVars(ctx)
	return sysSnapshot{vars, time.Since(started), err}
}

// updateSysVars publishes what changed since the last time.
func (b *Bridge) updateSysVars(s sysSnapshot) {
	if s.err != nil {
		slog.Warn("reading system variables failed", "err", s.err)
		return
	}
	changed, gone, err := b.sysChanges(s.vars)
	if err != nil {
		slog.Error("system variables", "err", err)
		return
	}
	for _, m := range changed {
		b.publish(m.topic, m.payload, true)
	}
	for _, t := range gone {
		b.publish(t, "", true)
	}
}

// sysChanges takes over the variables and returns the changed messages, the
// discovery message first, and the topics of deleted variables.
func (b *Bridge) sysChanges(vars []*ccu.SysVar) (changed []message, gone []string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := map[string]*ccu.SysVar{}
	for _, v := range vars {
		now[v.Key] = v
		delete(b.sysGone, v.Key)
	}
	for key, v := range b.sysVars {
		if now[key] == nil {
			b.sysGone[key] = ha.SysPlatform(v)
			t := b.topics.SysState(key)
			delete(b.states, t)
			gone = append(gone, t)
		}
	}
	j, err := json.Marshal(ha.SysVars(b.topics, vars, b.sysGone, b.version))
	if err != nil {
		return nil, nil, err
	}
	b.sysVars = now
	if t := b.topics.Config(ha.SysDevice); b.configs[t] != string(j) {
		b.configs[t] = string(j)
		changed = append(changed, message{t, string(j)})
		slog.Info("system variables loaded", "count", len(vars))
	}
	for _, v := range vars {
		t := b.topics.SysState(v.Key)
		if old, ok := b.states[t]; !ok || old != v.Value {
			b.states[t] = v.Value
			changed = append(changed, message{t, v.Value})
		}
	}
	return changed, gone, nil
}

func (b *Bridge) setSysVar(ctx context.Context, key, payload string) {
	b.mu.Lock()
	v := b.sysVars[key]
	b.mu.Unlock()
	if v == nil || !v.Writable() {
		slog.Warn("command rejected", "variable", key, "payload", payload, "err", "unknown or read-only system variable")
		return
	}
	value, err := any(payload), error(nil)
	if v.Param.Type != "STRING" { // keeps the spaces of a text
		value, err = ccu.Parse(v.Param, payload)
	}
	if err != nil {
		slog.Warn("command rejected", "variable", key, "payload", payload, "err", err)
		return
	}
	if b.cfg.ReadOnly {
		slog.Warn("read-only mode, command not sent", "variable", key, "value", value)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := b.ccu.SetSysVar(ctx, v, value); err != nil {
		slog.Error("command failed", "variable", key, "value", value, "err", err)
		return
	}
	slog.Info("command sent", "variable", key, "value", value)
	select { // publish the new value
	case b.sysPoll <- struct{}{}:
	default:
	}
}
