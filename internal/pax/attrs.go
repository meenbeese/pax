package pax

import (
	"fmt"
	"strconv"
)

// Attributes holds general and package-type-specific option values.
//
// Keys use underscore form, e.g. "deb_user" for --deb-user. Boolean options
// store a bool; repeatable options store []string.
type Attributes map[string]any

// Has reports whether key is present.
func (a Attributes) Has(key string) bool {
	_, ok := a[key]
	return ok
}

// String returns a string attribute.
func (a Attributes) String(key string) string {
	switch v := a[key].(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	default:
		return ""
	}
}

// Bool returns a boolean attribute.
func (a Attributes) Bool(key string) bool {
	b, _ := a[key].(bool)
	return b
}

// Int returns an integer attribute.
func (a Attributes) Int(key string) int {
	switch v := a[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(v)
		return n
	default:
		return 0
	}
}

// Strings returns a repeatable attribute.
func (a Attributes) Strings(key string) []string {
	s, _ := a[key].([]string)
	return s
}

// Set stores an attribute.
func (a Attributes) Set(key string, value any) {
	a[key] = value
}
