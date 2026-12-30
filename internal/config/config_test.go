package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSaveLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	c := Default()
	c.MQTT.Broker, c.MQTT.Password, c.TopicPrefix = "broker.local", `a"b<ü`, "/test/homematic/"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.MQTT.Broker != "tcp://broker.local:1883" || c.TopicPrefix != "test/homematic" {
		t.Fatalf("%+v", c)
	}
	if err := c.Save(p); err != nil {
		t.Fatal(err)
	}
	if s, _ := os.Stat(p); s.Mode().Perm() != 0o600 {
		t.Fatal(s.Mode())
	}
	if g, err := Load(p); err != nil || !reflect.DeepEqual(g, c) {
		t.Fatalf("%+v %v", g, err)
	}
}

func TestValidate(t *testing.T) {
	for in, want := range map[string]string{"10.0.0.1:1884": "tcp://10.0.0.1:1884", "ssl://b": "ssl://b:8883", "": "", "http://b": "", "tcp://": ""} {
		c := Default()
		c.MQTT.Broker = in
		if err := c.Validate(); (err == nil) != (want != "") || (err == nil && c.MQTT.Broker != want) {
			t.Errorf("%q: %q %v", in, c.MQTT.Broker, err)
		}
	}
	c := Default()
	c.MQTT.Broker, c.TopicPrefix = "b", "a/#"
	if c.Validate() == nil {
		t.Error("wildcard accepted")
	}
}
