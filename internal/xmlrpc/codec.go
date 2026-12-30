// Package xmlrpc implements the subset of XML-RPC spoken by the CCU
// interface processes (rfd, HmIPServer, ...), which use ISO-8859-1.
package xmlrpc

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Fault is an XML-RPC fault response.
type Fault struct {
	Code   int
	String string
}

func (f *Fault) Error() string { return fmt.Sprintf("xmlrpc fault %d: %s", f.Code, f.String) }

// Latin1ToUTF8 converts ISO-8859-1 bytes to a UTF-8 string.
func Latin1ToUTF8(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func charsetReader(charset string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(charset) {
	case "iso-8859-1", "latin1", "windows-1252":
		b, err := io.ReadAll(in)
		if err != nil {
			return nil, err
		}
		return strings.NewReader(Latin1ToUTF8(b)), nil
	case "utf-8", "us-ascii", "":
		return in, nil
	}
	return nil, fmt.Errorf("unsupported charset %q", charset)
}

func writeString(b *bytes.Buffer, s string) {
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r > 126:
			fmt.Fprintf(b, "&#%d;", r)
		default:
			b.WriteRune(r)
		}
	}
}

func writeValue(b *bytes.Buffer, v any) error {
	b.WriteString("<value>")
	switch x := v.(type) {
	case string:
		b.WriteString("<string>")
		writeString(b, x)
		b.WriteString("</string>")
	case bool:
		n := 0
		if x {
			n = 1
		}
		fmt.Fprintf(b, "<boolean>%d</boolean>", n)
	case int:
		fmt.Fprintf(b, "<i4>%d</i4>", x)
	case float64:
		// The CCU only accepts plain decimal notation.
		b.WriteString("<double>" + strconv.FormatFloat(x, 'f', 6, 64) + "</double>")
	case []any:
		b.WriteString("<array><data>")
		for _, e := range x {
			if err := writeValue(b, e); err != nil {
				return err
			}
		}
		b.WriteString("</data></array>")
	case map[string]any:
		b.WriteString("<struct>")
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString("<member><name>")
			writeString(b, k)
			b.WriteString("</name>")
			if err := writeValue(b, x[k]); err != nil {
				return err
			}
			b.WriteString("</member>")
		}
		b.WriteString("</struct>")
	default:
		return fmt.Errorf("xmlrpc: cannot encode %T", v)
	}
	b.WriteString("</value>")
	return nil
}

const header = `<?xml version="1.0" encoding="ISO-8859-1"?>`

// EncodeCall serialises a method call.
func EncodeCall(method string, args ...any) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(header + "<methodCall><methodName>")
	writeString(&b, method)
	b.WriteString("</methodName><params>")
	for _, a := range args {
		b.WriteString("<param>")
		if err := writeValue(&b, a); err != nil {
			return nil, err
		}
		b.WriteString("</param>")
	}
	b.WriteString("</params></methodCall>")
	return b.Bytes(), nil
}

// EncodeResponse serialises a successful method response.
func EncodeResponse(v any) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(header + "<methodResponse><params><param>")
	if err := writeValue(&b, v); err != nil {
		return nil, err
	}
	b.WriteString("</param></params></methodResponse>")
	return b.Bytes(), nil
}

// EncodeFault serialises a fault response.
func EncodeFault(code int, msg string) []byte {
	var b bytes.Buffer
	b.WriteString(header + "<methodResponse><fault>")
	_ = writeValue(&b, map[string]any{"faultCode": code, "faultString": msg})
	b.WriteString("</fault></methodResponse>")
	return b.Bytes()
}

type node struct {
	name     string
	text     strings.Builder
	children []*node
}

func (n *node) child(name string) *node {
	for _, c := range n.children {
		if c.name == name {
			return c
		}
	}
	return nil
}

func parse(r io.Reader) (*node, error) {
	d := xml.NewDecoder(r)
	d.CharsetReader = charsetReader
	root := &node{}
	stack := []*node{root}
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch e := t.(type) {
		case xml.StartElement:
			n := &node{name: e.Name.Local}
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			top.text.Write(e)
		}
	}
	if len(root.children) == 0 {
		return nil, errors.New("xmlrpc: empty document")
	}
	return root.children[0], nil
}

func decodeValue(n *node) (any, error) {
	if n == nil {
		return nil, errors.New("xmlrpc: missing value")
	}
	if len(n.children) == 0 {
		return n.text.String(), nil
	}
	c := n.children[0]
	s := c.text.String()
	switch c.name {
	case "string", "dateTime.iso8601", "base64":
		return s, nil
	case "i4", "int", "i8":
		return strconv.Atoi(strings.TrimSpace(s))
	case "boolean":
		s = strings.TrimSpace(s)
		return s == "1" || s == "true", nil
	case "double":
		return strconv.ParseFloat(strings.TrimSpace(s), 64)
	case "nil":
		return nil, nil
	case "array":
		out := []any{}
		if data := c.child("data"); data != nil {
			for _, e := range data.children {
				v, err := decodeValue(e)
				if err != nil {
					return nil, err
				}
				out = append(out, v)
			}
		}
		return out, nil
	case "struct":
		out := map[string]any{}
		for _, m := range c.children {
			name := m.child("name")
			if name == nil {
				return nil, errors.New("xmlrpc: struct member without name")
			}
			v, err := decodeValue(m.child("value"))
			if err != nil {
				return nil, err
			}
			out[name.text.String()] = v
		}
		return out, nil
	}
	return nil, fmt.Errorf("xmlrpc: unknown type %q", c.name)
}

func decodeParams(n *node) ([]any, error) {
	var out []any
	if n == nil {
		return out, nil
	}
	for _, p := range n.children {
		v, err := decodeValue(p.child("value"))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// DecodeCall parses a method call.
func DecodeCall(r io.Reader) (string, []any, error) {
	n, err := parse(r)
	if err != nil {
		return "", nil, err
	}
	m := n.child("methodName")
	if n.name != "methodCall" || m == nil {
		return "", nil, errors.New("xmlrpc: not a method call")
	}
	args, err := decodeParams(n.child("params"))
	return strings.TrimSpace(m.text.String()), args, err
}

// DecodeResponse parses a method response; faults are returned as *Fault.
func DecodeResponse(r io.Reader) (any, error) {
	n, err := parse(r)
	if err != nil {
		return nil, err
	}
	if n.name != "methodResponse" {
		return nil, errors.New("xmlrpc: not a method response")
	}
	if f := n.child("fault"); f != nil {
		v, err := decodeValue(f.child("value"))
		if err != nil {
			return nil, err
		}
		m, _ := v.(map[string]any)
		code, _ := m["faultCode"].(int)
		msg, _ := m["faultString"].(string)
		return nil, &Fault{Code: code, String: msg}
	}
	p, err := decodeParams(n.child("params"))
	if err != nil || len(p) == 0 {
		return nil, err
	}
	return p[0], nil
}
