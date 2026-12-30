package xmlrpc

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	in := []any{"Küche <&>", true, -3, 0.25, []any{"a", 1}, map[string]any{"X": false}}
	b, err := EncodeCall("event", in...)
	if err != nil {
		t.Fatal(err)
	}
	m, out, err := DecodeCall(bytes.NewReader(b))
	if err != nil || m != "event" || !reflect.DeepEqual(in, out) {
		t.Fatalf("%v %q %#v", err, m, out)
	}
}

func TestLatin1AndUntypedString(t *testing.T) {
	doc := "<?xml version=\"1.0\" encoding=\"iso-8859-1\"?><methodResponse><params><param><value>\xb0C</value></param></params></methodResponse>"
	v, err := DecodeResponse(strings.NewReader(doc))
	if err != nil || v != "°C" {
		t.Fatalf("%v %#v", err, v)
	}
}

func TestFault(t *testing.T) {
	_, err := DecodeResponse(bytes.NewReader(EncodeFault(-2, "Unknown instance")))
	var f *Fault
	if !errors.As(err, &f) || f.Code != -2 {
		t.Fatalf("%v", err)
	}
}
