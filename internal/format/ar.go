package format

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type arMember struct {
	Name string
	Data []byte
}

type arArchive struct {
	order   []string
	members map[string][]byte
}

func (a *arArchive) get(prefix string) (string, []byte, bool) {
	for _, name := range a.order {
		if name == prefix || strings.HasPrefix(name, prefix+".") || strings.HasPrefix(name, prefix) {
			return name, a.members[name], true
		}
	}
	return "", nil, false
}

// writeAr writes a System V/GNU ar archive. Debian packages use this layout
// with member names that are not terminated by a slash.
func writeAr(w io.Writer, members []arMember, mtime int64) error {
	if _, err := io.WriteString(w, "!<arch>\n"); err != nil {
		return err
	}
	for _, member := range members {
		header := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n",
			member.Name, mtime, 0, 0, "100644", len(member.Data))
		if len(header) != 60 {
			return fmt.Errorf("internal ar header size %d", len(header))
		}
		if _, err := io.WriteString(w, header); err != nil {
			return err
		}
		if _, err := w.Write(member.Data); err != nil {
			return err
		}
		if len(member.Data)%2 != 0 {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
	}
	return nil
}

func readAr(data []byte) (*arArchive, error) {
	if len(data) < 8 || string(data[:8]) != "!<arch>\n" {
		return nil, fmt.Errorf("not an ar archive")
	}

	result := &arArchive{members: map[string][]byte{}}
	var longNames []byte
	offset := 8

	for offset+60 <= len(data) {
		header := data[offset : offset+60]
		if string(header[58:60]) != "`\n" {
			return nil, fmt.Errorf("invalid ar member header")
		}
		name := strings.TrimSpace(string(header[0:16]))
		sizeField := strings.TrimSpace(string(header[48:58]))
		size, err := strconv.Atoi(sizeField)
		if err != nil || size < 0 {
			return nil, fmt.Errorf("invalid ar member size %q", sizeField)
		}
		offset += 60
		if offset+size > len(data) {
			return nil, fmt.Errorf("truncated ar member %s", name)
		}
		body := data[offset : offset+size]
		offset += size
		if size%2 != 0 {
			offset++
		}

		switch {
		case name == "/":
			continue
		case name == "//":
			longNames = body
			continue
		case strings.HasPrefix(name, "/") && len(name) > 1:
			index, err := strconv.Atoi(strings.TrimSpace(name[1:]))
			if err != nil || index < 0 || index >= len(longNames) {
				continue
			}
			end := bytes.IndexByte(longNames[index:], '\n')
			if end < 0 {
				end = len(longNames) - index
			}
			name = strings.TrimSuffix(string(longNames[index:index+end]), "/")
		}

		name = strings.TrimSuffix(name, "/")
		if name == "" {
			continue
		}
		result.order = append(result.order, name)
		result.members[name] = body
	}

	return result, nil
}
