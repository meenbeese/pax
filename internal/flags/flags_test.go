package flags

import (
	"reflect"
	"testing"
)

func TestKey(t *testing.T) {
	cases := map[string]string{
		"--output-type":      "output_type",
		"[no-]deb-user":      "deb_user",
		"--[no-]force":       "force",
		"no-template":        "no_template",
		"-t":                 "t",
		"--pax-options-file": "pax_options_file",
	}
	for input, want := range cases {
		if got := Key(input); got != want {
			t.Errorf("Key(%q) = %q, want %q", input, got, want)
		}
	}
}

func testOptions() []Option {
	return []Option{
		Str("name", "package name").WithShort("n"),
		Str("output-type", "output type").WithShort("t"),
		BoolOpt("force", "overwrite", false).WithShort("f"),
		BoolOpt("verbose", "verbose output", false),
		IntOpt("count", "a count", 1),
		Slice("depends", "a dependency").WithShort("d"),
	}
}

func TestParseLongAndShort(t *testing.T) {
	parser, err := NewParser(testOptions())
	if err != nil {
		t.Fatal(err)
	}

	values, positional, err := parser.Parse([]string{
		"--name", "hello", "-f", "--count=3", "-d", "one", "--depends", "two", "input",
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := values.String("name"); got != "hello" {
		t.Errorf("name = %q", got)
	}
	if !values.Bool("force") {
		t.Error("force should be true")
	}
	if got := values.Int("count"); got != 3 {
		t.Errorf("count = %d", got)
	}
	if got, want := values.Strings("depends"), []string{"one", "two"}; !reflect.DeepEqual(got, want) {
		t.Errorf("depends = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(positional, []string{"input"}) {
		t.Errorf("positional = %v", positional)
	}
}

func TestParseNegatedBool(t *testing.T) {
	options := []Option{
		BoolOpt("verbose", "", true),
		BoolOpt("force", "", true),
	}
	parser, err := NewParser(options)
	if err != nil {
		t.Fatal(err)
	}

	values, _, err := parser.Parse([]string{"--no-verbose", "--force=false"})
	if err != nil {
		t.Fatal(err)
	}
	if values.Bool("verbose") {
		t.Error("verbose should be false")
	}
	if values.Bool("force") {
		t.Error("force should be false")
	}
	if !values.Given("verbose") {
		t.Error("verbose should be marked given")
	}
}

func TestParseDefaults(t *testing.T) {
	options := append(testOptions(), BoolOpt("debug", "", false).WithDefault(true))
	parser, err := NewParser(options)
	if err != nil {
		t.Fatal(err)
	}

	values, _, err := parser.Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !values.Bool("debug") {
		t.Error("debug default should be true")
	}
	if values.Given("debug") {
		t.Error("debug should not be given")
	}
}

func TestParseDoubleDash(t *testing.T) {
	parser, err := NewParser(testOptions())
	if err != nil {
		t.Fatal(err)
	}

	_, positional, err := parser.Parse([]string{"--", "--name", "-f"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"--name", "-f"}; !reflect.DeepEqual(positional, want) {
		t.Errorf("positional = %v, want %v", positional, want)
	}
}

func TestParseUnknown(t *testing.T) {
	parser, err := NewParser(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := parser.Parse([]string{"--bogus"}); err == nil {
		t.Error("expected error for unknown option")
	}
	if _, _, err := parser.Parse([]string{"-z"}); err == nil {
		t.Error("expected error for unknown short option")
	}
}

func TestParseMissingValue(t *testing.T) {
	parser, err := NewParser(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := parser.Parse([]string{"--name"}); err == nil {
		t.Error("expected error for missing value")
	}
}

func TestDuplicateOption(t *testing.T) {
	if _, err := NewParser([]Option{Str("name", ""), Str("name", "")}); err == nil {
		t.Error("expected duplicate option error")
	}
}

func TestShellSplit(t *testing.T) {
	got, err := ShellSplit(`-n "hello world" --empty '' -x 'a b' foo\ bar`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-n", "hello world", "--empty", "", "-x", "a b", "foo bar"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ShellSplit = %#v, want %#v", got, want)
	}
}

func TestShellSplitErrors(t *testing.T) {
	for _, input := range []string{`"unterminated`, `'unterminated`, `trailing\`} {
		if _, err := ShellSplit(input); err == nil {
			t.Errorf("expected error for %q", input)
		}
	}
}
