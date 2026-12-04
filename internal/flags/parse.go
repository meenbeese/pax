package flags

import (
	"fmt"
	"strconv"
	"strings"
)

// Parser parses command-line arguments against a set of options.
type Parser struct {
	options []Option
	long    map[string]Option
	short   map[string]Option
}

// NewParser builds a parser and validates that names are unique.
func NewParser(options []Option) (*Parser, error) {
	p := &Parser{
		options: options,
		long:    make(map[string]Option),
		short:   make(map[string]Option),
	}
	for _, o := range options {
		for _, name := range o.Long {
			name = clean(name)
			if existing, ok := p.long[name]; ok {
				return nil, fmt.Errorf("duplicate option --%s (keys %q and %q)", name, existing.Key, o.Key)
			}
			p.long[name] = o
		}
		for _, name := range o.Short {
			name = clean(name)
			if existing, ok := p.short[name]; ok {
				return nil, fmt.Errorf("duplicate option -%s (keys %q and %q)", name, existing.Key, o.Key)
			}
			p.short[name] = o
		}
	}
	return p, nil
}

// Parse parses args and returns values plus positional arguments.
func (p *Parser) Parse(args []string) (*Values, []string, error) {
	values := NewValues(p.options)
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]

		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}

		switch {
		case strings.HasPrefix(arg, "--"):
			if err := p.parseLong(values, arg[2:], args, &i); err != nil {
				return nil, nil, err
			}
		case strings.HasPrefix(arg, "-") && arg != "-":
			if err := p.parseShort(values, arg[1:], args, &i); err != nil {
				return nil, nil, err
			}
		default:
			positional = append(positional, arg)
		}
	}

	return values, positional, nil
}

func (p *Parser) parseLong(values *Values, token string, args []string, index *int) error {
	name, raw, hasValue := token, "", false
	if eq := strings.IndexByte(token, '='); eq >= 0 {
		name, raw, hasValue = token[:eq], token[eq+1:], true
	}

	opt, ok := p.long[name]
	if !ok {
		// Support --no-<flag> for boolean options.
		if base, negated := strings.CutPrefix(name, "no-"); negated {
			if candidate, found := p.long[base]; found && candidate.Kind == Bool {
				value := false
				if hasValue {
					b, err := strconv.ParseBool(raw)
					if err != nil {
						return fmt.Errorf("invalid boolean for --%s: %q", name, raw)
					}
					value = !b
				}
				values.SetBool(candidate, value)
				return nil
			}
		}
		return fmt.Errorf("unknown option --%s", name)
	}

	if opt.Kind == Bool {
		value := true
		if hasValue {
			b, err := strconv.ParseBool(raw)
			if err != nil {
				return fmt.Errorf("invalid boolean for --%s: %q", name, raw)
			}
			value = b
		}
		values.SetBool(opt, value)
		return nil
	}

	if !hasValue {
		*index++
		if *index >= len(args) {
			return fmt.Errorf("option --%s requires a value", name)
		}
		raw = args[*index]
	}
	return values.SetFromString(opt, raw)
}

func (p *Parser) parseShort(values *Values, token string, args []string, index *int) error {
	for len(token) > 0 {
		name := token[:1]
		opt, ok := p.short[name]
		if !ok {
			return fmt.Errorf("unknown option -%s", name)
		}
		token = token[1:]

		if opt.Kind == Bool {
			if strings.HasPrefix(token, "=") {
				raw := token[1:]
				b, err := strconv.ParseBool(raw)
				if err != nil {
					return fmt.Errorf("invalid boolean for -%s: %q", name, raw)
				}
				values.SetBool(opt, b)
				return nil
			}
			values.SetBool(opt, true)
			continue
		}

		var raw string
		if len(token) > 0 {
			raw = strings.TrimPrefix(token, "=")
			token = ""
		} else {
			*index++
			if *index >= len(args) {
				return fmt.Errorf("option -%s requires a value", name)
			}
			raw = args[*index]
		}
		return values.SetFromString(opt, raw)
	}
	return nil
}

// Options returns the parser's options.
func (p *Parser) Options() []Option {
	return p.options
}

// Lookup returns the option matching a long or short flag token.
//
// The token may include leading dashes and, for long options, an "=value"
// suffix. For boolean options, --no-<name> resolves to the option.
func (p *Parser) Lookup(token string) (Option, bool) {
	name := strings.TrimLeft(token, "-")
	if eq := strings.IndexByte(name, '='); eq >= 0 {
		name = name[:eq]
	}

	if strings.HasPrefix(token, "--") {
		if option, ok := p.long[name]; ok {
			return option, true
		}
		if base, negated := strings.CutPrefix(name, "no-"); negated {
			if option, ok := p.long[base]; ok && option.Kind == Bool {
				return option, true
			}
		}
		return Option{}, false
	}

	if strings.HasPrefix(token, "-") {
		if option, ok := p.short[name]; ok {
			return option, true
		}
	}

	return Option{}, false
}
