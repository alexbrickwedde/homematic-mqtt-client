package ccu

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Unknown is the payload Home Assistant interprets as "state unknown".
const Unknown = "None"

func enumIndex(p Param, s string) (int, bool) {
	if n, err := strconv.Atoi(s); err == nil {
		return n, n >= 0 && (len(p.ValueList) == 0 || n < len(p.ValueList))
	}
	if i := slices.Index(p.ValueList, s); i >= 0 && s != "" {
		return i, true
	}
	return 0, false
}

// Format converts a value from an XML-RPC event or from ReGa to its MQTT payload.
func Format(name string, p Param, v any) string {
	switch p.Type {
	case "BOOL", "ACTION":
		switch x := v.(type) {
		case bool:
			return strconv.FormatBool(x)
		case int:
			return strconv.FormatBool(x != 0)
		}
		s := strings.ToLower(fmt.Sprint(v))
		return strconv.FormatBool(s == "true" || s == "1")
	case "ENUM":
		i, ok := enumIndex(p, fmt.Sprint(v))
		if !ok {
			return Unknown
		}
		if i < len(p.ValueList) && p.ValueList[i] != "" {
			return p.ValueList[i]
		}
		if len(p.ValueList) > 0 {
			return Unknown
		}
		return strconv.Itoa(i)
	case "FLOAT", "INTEGER":
		f, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(v)), 64)
		// RSSI is reported as a positive number while it is not known.
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || (strings.HasPrefix(name, "RSSI_") && f >= 0) {
			return Unknown
		}
		return strconv.FormatFloat(math.Round(f*1e6)/1e6, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// Parse converts an MQTT payload to the exact type the interface expects.
func Parse(p Param, s string) (any, error) {
	s = strings.TrimSpace(s)
	switch p.Type {
	case "BOOL", "ACTION":
		switch strings.ToLower(s) {
		case "true", "1", "on", "press":
			return true, nil
		case "false", "0", "off":
			return false, nil
		}
		return nil, fmt.Errorf("invalid boolean %q", s)
	case "ENUM":
		i, ok := enumIndex(p, s)
		if !ok {
			return nil, fmt.Errorf("invalid enum value %q", s)
		}
		return i, nil
	case "FLOAT", "INTEGER":
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("invalid number %q", s)
		}
		if lo, ok := Number(p.Min); ok && f < lo {
			return nil, fmt.Errorf("%v is below the minimum %v", f, lo)
		}
		if hi, ok := Number(p.Max); ok && f > hi {
			return nil, fmt.Errorf("%v is above the maximum %v", f, hi)
		}
		if p.Type == "INTEGER" {
			if f != math.Trunc(f) {
				return nil, fmt.Errorf("%v is not an integer", f)
			}
			return int(f), nil
		}
		return f, nil
	case "STRING":
		return s, nil
	}
	return nil, fmt.Errorf("unsupported type %q", p.Type)
}

// Number returns v as float64 if it is numeric.
func Number(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}
