package format

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
	"gopkg.in/yaml.v3"
)

// Snap reads and writes snap packages using the squashfs utilities.
type Snap struct{ pax.NopFormat }

func (Snap) Type() string { return "snap" }

func (Snap) Options() []flags.Option {
	return []flags.Option{
		flags.Str("yaml", "Custom snap.yaml file").WithFormat("snap").WithKey("snap_yaml"),
		flags.Str("confinement", "Snap confinement mode").WithFormat("snap").WithKey("snap_confinement").WithDefault("devmode").WithNormalize(func(value string) (string, error) {
			switch value {
			case "strict", "devmode", "classic":
				return value, nil
			default:
				return "", fmt.Errorf("unsupported confinement type %q", value)
			}
		}),
		flags.Str("grade", "Snap grade").WithFormat("snap").WithKey("snap_grade").WithDefault("devel").WithNormalize(func(value string) (string, error) {
			switch value {
			case "stable", "devel":
				return value, nil
			default:
				return "", fmt.Errorf("unsupported grade %q", value)
			}
		}),
	}
}

func (Snap) Input(p *pax.Package, path string) error {
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	if err := sourceRunner(p).Run(p.Context, "unsquashfs", "-f", "-d", root, path); err != nil {
		return err
	}
	metadataPath := filepath.Join(root, "meta", "snap.yaml")
	data, err := os.ReadFile(metadataPath)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read snap metadata %q: %v", metadataPath, err)}
	}
	var metadata map[string]any
	if err := yaml.Unmarshal(data, &metadata); err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Invalid snap metadata: %v", err)}
	}
	p.Name = snapString(metadata["name"])
	p.Version = snapString(metadata["version"])
	summary := snapString(metadata["summary"])
	description := snapString(metadata["description"])
	if summary == "" {
		summary = "no summary given"
	}
	p.Description = summary + "\n" + description
	architectures := snapStrings(metadata["architectures"])
	if len(architectures) == 0 {
		return &pax.InvalidConfigurationError{Message: "Snap metadata has no architectures"}
	}
	p.Architecture = architectures[0]
	p.Attrs["snap_confinement"] = snapString(metadata["confinement"])
	p.Attrs["snap_grade"] = snapString(metadata["grade"])
	p.Attrs["snap_apps"] = snapOptionalMap(metadata["apps"])
	p.Attrs["snap_hooks"] = snapOptionalMap(metadata["hooks"])
	return nil
}

func (Snap) OutputName(p *pax.Package, format string) string {
	if format == "" {
		format = "NAME_FULLVERSION_ARCH.EXTENSION"
	}
	return p.ToString(format)
}

func (Snap) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	data, err := snapMetadata(p)
	if err != nil {
		return err
	}
	metaDir := filepath.Join(root, "meta")
	if err := os.MkdirAll(metaDir, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(metaDir, "snap.yaml"), data, 0644); err != nil {
		return err
	}
	if p.Attrs.Bool("edit") {
		if err := p.EditFile(filepath.Join(metaDir, "snap.yaml")); err != nil {
			return err
		}
	}
	return sourceRunner(p).Run(p.Context, "mksquashfs", root, path, "-noappend", "-comp", "xz", "-no-xattrs", "-no-fragments", "-all-root")
}

func snapMetadata(p *pax.Package) ([]byte, error) {
	if custom := p.Attrs.String("snap_yaml"); custom != "" {
		data, err := os.ReadFile(custom)
		if err != nil {
			return nil, err
		}
		return data, nil
	}
	summary, description, found := strings.Cut(p.Description, "\n")
	if !found {
		description = "no description given"
	}
	if summary == "" {
		summary = "no summary given"
	}
	metadata := map[string]any{
		"name":          p.Name,
		"version":       p.Version,
		"summary":       summary,
		"description":   description,
		"architectures": []string{p.Architecture},
		"confinement":   p.Attrs.String("snap_confinement"),
		"grade":         p.Attrs.String("snap_grade"),
	}
	if value, ok := p.Attrs["snap_apps"]; ok && !snapEmpty(value) {
		metadata["apps"] = value
	}
	if value, ok := p.Attrs["snap_hooks"]; ok && !snapEmpty(value) {
		metadata["hooks"] = value
	}
	return yaml.Marshal(metadata)
}

func snapString(value any) string {
	text, _ := value.(string)
	return text
}

func snapStrings(value any) []string {
	switch value := value.(type) {
	case []string:
		return value
	case []any:
		result := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok {
				result = append(result, text)
			}
		}
		return result
	case string:
		return []string{value}
	default:
		return nil
	}
}

func snapOptionalMap(value any) any {
	if value == nil {
		return []any{}
	}
	return value
}

func snapEmpty(value any) bool {
	switch value := value.(type) {
	case nil:
		return true
	case []any:
		return len(value) == 0
	case []string:
		return len(value) == 0
	case map[string]any:
		return len(value) == 0
	case map[string]string:
		return len(value) == 0
	default:
		return false
	}
}
