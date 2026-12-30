package bridge

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
)

const (
	checkEvery = time.Minute
	// ReGa answers one request at a time, so a slow CCU is asked less often.
	checkLoad = 20
	// ReGa receives the events on its own and may be a little behind.
	settleTime = 10 * time.Second
)

// snapshot is the result of reading the values cached by the CCU.
type snapshot struct {
	values  []ccu.Value
	started time.Time
	took    time.Duration
	err     error
}

// readSnapshot reads the values without blocking the events.
func (b *Bridge) readSnapshot(ctx context.Context, out chan<- snapshot) {
	started := time.Now()
	values, err := b.ccu.Values(ctx)
	out <- snapshot{values, started, time.Since(started), err}
}

// nextCheck returns the pause after a check that took this long.
func nextCheck(took time.Duration) time.Duration { return max(checkEvery, checkLoad*took) }

// reconcile publishes values that differ from the CCU because an event got
// lost. Otherwise e.g. a motion detector would report motion until its next event.
func (b *Bridge) reconcile(s snapshot, events <-chan ccu.Event) {
	if s.err != nil {
		slog.Warn("comparing values failed", "err", s.err)
		return
	}
	// Events that are still waiting are newer than the snapshot.
	for n := len(events); n > 0; n-- {
		b.event(<-events)
	}
	for _, m := range b.differences(s) {
		b.publish(m.topic, m.payload, true)
	}
}

// differences updates the states that are outdated and returns them.
func (b *Bridge) differences(s snapshot) []message {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.loadedAt.After(s.started) {
		return nil // everything was loaded again in the meantime
	}
	var out []message
	set := func(topic, payload string) {
		b.states[topic] = payload
		out = append(out, message{topic, payload})
	}
	for _, v := range s.values {
		e, p, ok := b.cached(v)
		// Texts may be cut off, and ReGa does not track the signal strength reliably.
		if !ok || p.Type == "STRING" || strings.HasPrefix(v.Param, "RSSI_") {
			continue
		}
		t, now := b.topics.State(v.Channel, v.Param), ccu.Format(v.Param, p, v.Raw)
		old, last := b.states[t], b.eventAt[t]
		if sameValue(old, now) || last.After(s.started.Add(-settleTime)) {
			continue
		}
		since := "never"
		if !last.IsZero() {
			since = s.started.Sub(last).Round(time.Second).String()
		}
		slog.Warn("missed event, state corrected", "name", e.dev.Name, "topic", t, "old", old, "new", now, "last_event", since)
		set(t, now)
		if t, c, ok := b.cover(e.ch); ok && b.states[t] != c {
			set(t, c)
		}
	}
	return out
}

// sameValue ignores rounding, because ReGa and the events format numbers differently.
func sameValue(a, b string) bool {
	if a == b {
		return true
	}
	x, errX := strconv.ParseFloat(a, 64)
	y, errY := strconv.ParseFloat(b, 64)
	return errX == nil && errY == nil && math.Abs(x-y) <= 1e-5*max(1, math.Abs(x))
}
