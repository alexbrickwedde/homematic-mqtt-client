// Package config loads and stores the JSON configuration file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Config is the content of the configuration file.
type Config struct {
	CCU struct {
		Host       string   `json:"host"`
		Interfaces []string `json:"interfaces"`
	} `json:"ccu"`
	Callback struct {
		Host string `json:"host"` // empty: detect the address facing the CCU
		Port int    `json:"port"`
	} `json:"callback"`
	MQTT struct {
		Broker   string `json:"broker"`
		ClientID string `json:"client_id"`
		Username string `json:"username"`
		Password string `json:"password"`
		CAFile   string `json:"ca_file"`
	} `json:"mqtt"`
	TopicPrefix     string `json:"topic_prefix"`
	DiscoveryPrefix string `json:"discovery_prefix"`
	ReadOnly        bool   `json:"read_only"` // never write to the CCU
}

// Default returns the settings used for missing values.
func Default() *Config {
	c := &Config{TopicPrefix: "homematic", DiscoveryPrefix: "homeassistant"}
	c.CCU.Host = "127.0.0.1"
	c.CCU.Interfaces = []string{"BidCos-RF", "HmIP-RF"}
	c.Callback.Port = 9126
	c.MQTT.ClientID = "homematic-mqtt-client"
	return c
}

// Load reads the file, applies defaults and validates the result.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c := Default()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, c.Validate()
}

// Validate normalises and checks the settings.
func (c *Config) Validate() error {
	c.TopicPrefix = strings.Trim(strings.TrimSpace(c.TopicPrefix), "/")
	c.DiscoveryPrefix = strings.Trim(strings.TrimSpace(c.DiscoveryPrefix), "/")
	c.MQTT.Broker = strings.TrimSpace(c.MQTT.Broker)
	switch {
	case c.CCU.Host == "":
		return errors.New("ccu.host is missing")
	case len(c.CCU.Interfaces) == 0:
		return errors.New("no interface selected")
	case c.Callback.Port < 1 || c.Callback.Port > 65535:
		return errors.New("invalid callback port")
	case c.MQTT.Broker == "":
		return errors.New("mqtt.broker is missing")
	case c.MQTT.ClientID == "":
		return errors.New("mqtt.client_id is missing")
	case c.TopicPrefix == "" || c.DiscoveryPrefix == "":
		return errors.New("topic_prefix and discovery_prefix must not be empty")
	case strings.ContainsAny(c.TopicPrefix+c.DiscoveryPrefix, "+#\x00"):
		return errors.New("topic prefixes must not contain wildcards")
	}
	// Accept "host" and "host:port" as well as full URLs.
	if !strings.Contains(c.MQTT.Broker, "://") {
		c.MQTT.Broker = "tcp://" + c.MQTT.Broker
	}
	u, err := url.Parse(c.MQTT.Broker)
	if err != nil || u.Hostname() == "" {
		return errors.New("invalid broker address")
	}
	port := map[string]string{"tcp": "1883", "mqtt": "1883", "ssl": "8883", "tls": "8883", "mqtts": "8883"}[u.Scheme]
	if port == "" {
		return fmt.Errorf("unsupported broker protocol %q", u.Scheme)
	}
	if u.Port() == "" {
		u.Host += ":" + port
	}
	c.MQTT.Broker = u.String()
	return nil
}

// Save writes the file atomically; it contains the broker password.
func (c *Config) Save(path string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".config-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(b, '\n'))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
