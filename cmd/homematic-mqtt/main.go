// Command homematic-mqtt connects a Homematic CCU to Home Assistant via MQTT.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"log/syslog"
	"net/http/cgi"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexbrickwedde/homematic-mqtt-client/internal/bridge"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ccu"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/config"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/ha"
	"github.com/alexbrickwedde/homematic-mqtt-client/internal/settings"
)

var version = "dev"

const usage = `usage: homematic-mqtt [-config file] [-syslog] <command>

  run              run the bridge; waits until it is configured
  cgi <rc-script>  serve one request of the settings page on the CCU
  snapshot <file>  save all device descriptions of the CCU (read-only)
  anonymize <in> <out>  strip names and serial numbers from a snapshot
  plan <file>      print the discovery messages for a snapshot, offline
  purge            delete all retained messages and the program for the keys
  version          print the version
`

func main() {
	path := flag.String("config", "config.json", "configuration file")
	toSyslog := flag.Bool("syslog", false, "log to syslog instead of stderr")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if *toSyslog {
		if w, err := syslog.New(syslog.LOG_INFO|syslog.LOG_USER, "homematic-mqtt"); err == nil {
			slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
				if len(g) == 0 && a.Key == slog.TimeKey {
					return slog.Attr{} // syslog adds its own
				}
				return a
			}})))
		}
	}
	if err := run(*path, flag.Args()); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run(path string, args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch {
	case cmd == "version":
		fmt.Println(version)
		return nil
	case cmd == "anonymize" && len(args) == 3:
		d, err := ccu.ReadFile(args[1])
		if err != nil {
			return err
		}
		return ccu.WriteFile(args[2], ccu.Anonymize(d))
	case cmd == "cgi" && len(args) == 2:
		return cgi.Serve(&settings.Page{ConfigPath: path, Service: args[1], RegaURL: "http://127.0.0.1:8181/rega.exe", Version: version})
	case cmd == "run", cmd == "purge", cmd == "snapshot" && len(args) == 2, cmd == "plan" && len(args) == 2:
	default:
		flag.Usage()
		return fmt.Errorf("invalid command line")
	}
	cfg, err := config.Load(path)
	if err != nil && cmd == "run" {
		cfg, err = waitForConfig(ctx, path, err)
	}
	if err != nil || cfg == nil {
		return err
	}
	switch cmd {
	case "snapshot":
		c, err := ccu.NewClient(cfg.CCU.Host, cfg.CCU.Interfaces)
		if err != nil {
			return err
		}
		d, _, err := c.Load(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("%d devices\n", len(d))
		return ccu.WriteFile(args[1], d)
	case "plan":
		d, err := ccu.ReadFile(args[1])
		if err != nil {
			return err
		}
		t := ha.Topics{Prefix: cfg.TopicPrefix, Discovery: cfg.DiscoveryPrefix}
		out := map[string]any{}
		for _, x := range d {
			if p := ha.Device(t, x, version); p != nil {
				out[t.Config(x.Address)] = p
			}
		}
		e := json.NewEncoder(os.Stdout)
		e.SetIndent("", " ")
		return e.Encode(out)
	}
	b, err := bridge.New(cfg, version)
	if err != nil {
		return err
	}
	if cmd == "purge" {
		n, err := b.Purge()
		fmt.Printf("%d retained messages deleted\n", n)
		if cfg.ReadOnly {
			return err
		}
		return errors.Join(err, b.DeleteKeyProgram(ctx))
	}
	return b.Run(ctx)
}

// waitForConfig keeps the service alive until the settings page was saved.
func waitForConfig(ctx context.Context, path string, err error) (*config.Config, error) {
	slog.Warn("waiting for a valid configuration", "err", err)
	for {
		select {
		case <-ctx.Done():
			return nil, nil
		case <-time.After(5 * time.Second):
			if c, err := config.Load(path); err == nil {
				return c, nil
			}
		}
	}
}
