package flags

import (
	"fmt"
	"strconv"
)

// Values stores parsed option values and tracks which options were explicitly
// given on the command line or loaded from config.
type Values struct {
	values map[string]any
	given  map[string]bool
}

// NewValues creates a value set with all option defaults applied.
func NewValues(options []Option) *Values {
	v := &Values{
		values: make(map[string]any),
		given:  make(map[string]bool),
	}
	for _, o := range options {
		if o.Default != nil {
			v.values[o.Key] = clone(o.Default)
		}
	}
	return v
}

func clone(v any) any {
	if s, ok := v.([]string); ok {
		return append([]string(nil), s...)
	}
	return v
}

// Given reports whether the option was explicitly set.
func (v *Values) Given(key string) bool {
	return v.given[key]
}

// Has reports whether a value exists for the key.
func (v *Values) Has(key string) bool {
	_, ok := v.values[key]
	return ok
}

// Get returns the value for key.
func (v *Values) Get(key string) (any, bool) {
	val, ok := v.values[key]
	return val, ok
}

// Set stores a value and marks the option as given.
func (v *Values) Set(key string, val any) {
	v.values[key] = val
	v.given[key] = true
}

// String returns a string value, or "" if unset.
func (v *Values) String(key string) string {
	s, _ := v.values[key].(string)
	return s
}

// Bool returns a boolean value, or false if unset.
func (v *Values) Bool(key string) bool {
	b, _ := v.values[key].(bool)
	return b
}

// Int returns an integer value, or 0 if unset.
func (v *Values) Int(key string) int {
	i, _ := v.values[key].(int)
	return i
}

// Strings returns a string-slice value.
func (v *Values) Strings(key string) []string {
	s, _ := v.values[key].([]string)
	return s
}

// SetFromString parses raw according to the option kind and stores it.
func (v *Values) SetFromString(o Option, raw string) error {
	switch o.Kind {
	case String:
		if o.Normalize != nil {
			normalized, err := o.Normalize(raw)
			if err != nil {
				return err
			}
			raw = normalized
		}
		v.Set(o.Key, raw)
	case Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("invalid boolean for --%s: %q", firstName(o.Long), raw)
		}
		v.Set(o.Key, b)
	case Int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("invalid integer for --%s: %q", firstName(o.Long), raw)
		}
		v.Set(o.Key, n)
	case StringSlice:
		values := v.Strings(o.Key)
		v.Set(o.Key, append(values, raw))
	}
	return nil
}

// SetBool stores a boolean value for a boolean option.
func (v *Values) SetBool(o Option, value bool) {
	v.Set(o.Key, value)
}

func firstName(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return names[0]
}
