package flags

import (
	"fmt"
	"strings"
)

// ShellSplit splits a string using POSIX-like shell quoting rules.
//
// It supports single quotes, double quotes, and backslash escapes. It does not
// perform variable expansion, globbing, or command substitution.
func ShellSplit(s string) ([]string, error) {
	var (
		result   []string
		buf      strings.Builder
		started  bool
		inSingle bool
		inDouble bool
		escaped  bool
	)

	flush := func() {
		if started {
			result = append(result, buf.String())
			buf.Reset()
			started = false
		}
	}

	for _, r := range s {
		switch {
		case escaped:
			buf.WriteRune(r)
			started = true
			escaped = false
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				buf.WriteRune(r)
				started = true
			}
		case inDouble:
			switch r {
			case '\\':
				escaped = true
			case '"':
				inDouble = false
			default:
				buf.WriteRune(r)
				started = true
			}
		default:
			switch r {
			case '\\':
				escaped = true
			case '\'':
				inSingle = true
				started = true
			case '"':
				inDouble = true
				started = true
			case ' ', '\t', '\n', '\r':
				flush()
			default:
				buf.WriteRune(r)
				started = true
			}
		}
	}

	if escaped {
		return nil, fmt.Errorf("unterminated escape sequence")
	}
	if inSingle {
		return nil, fmt.Errorf("unterminated single quote")
	}
	if inDouble {
		return nil, fmt.Errorf("unterminated double quote")
	}

	flush()
	return result, nil
}
