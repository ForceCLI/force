package sf

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// linkManifestPlugin links a plugin whose executable prints the manifest
// in the file manifestFile and prints its arguments when run.
func linkManifestPlugin(t *testing.T, name, manifestFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake plugin is a shell script")
	}
	manifest, err := os.ReadFile(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif [ \"$#\" = 1 ] && [ \"$1\" = \"sf-plugin-manifest\" ]; then\n\tcat <<'EOF'\n" + string(manifest) + "\nEOF\n\texit 0\nfi\necho \"args: $*\"\n"
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, errOut, status := run("plugins", "link", path); status != 0 {
		t.Fatalf("plugins link failed: status %d, stdout %s, stderr %s", status, out, errOut)
	}
}

// TestPluginTopicHelpMatchesSf compares the help of a plugin topic with the
// output of "sf help code-analyzer" (sf 2.138.6, code-analyzer 5.16.0) in
// testdata/plugin-topic, captured with stdout redirected to a file, at the
// default width of 80 columns and with OCLIF_COLUMNS, and with
// FORCE_COLOR=1 for the colors of sf's theme.  The manifest is the one the
// code-analyzer plugin of the sf-compatible mode prints.
func TestPluginTopicHelpMatchesSf(t *testing.T) {
	testdata, err := filepath.Abs(filepath.Join("testdata", "plugin-topic"))
	if err != nil {
		t.Fatal(err)
	}
	useTempHome(t)
	linkManifestPlugin(t, "code-analyzer", filepath.Join(testdata, "code-analyzer-manifest.json"))
	cases := []struct {
		golden, columns, forceColor string
	}{
		{"code-analyzer-80.txt", "", ""},
		{"code-analyzer-120.txt", "120", ""},
		{"code-analyzer-50.txt", "50", ""},
		// At 30 columns a summary needs more than five lines, so every
		// command is written on lines of its own.
		{"code-analyzer-30.txt", "30", ""},
		{"code-analyzer-80-color.txt", "", "1"},
	}
	for _, tc := range cases {
		t.Run(tc.golden, func(t *testing.T) {
			t.Setenv("OCLIF_COLUMNS", tc.columns)
			t.Setenv("FORCE_COLOR", tc.forceColor)
			t.Setenv("NO_COLOR", "")
			want, err := os.ReadFile(filepath.Join(testdata, tc.golden))
			if err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"help", "code-analyzer"}, {"code-analyzer"}} {
				out, errOut, status := run(args...)
				if status != 0 || errOut != "" || out != string(want) {
					t.Errorf("%v: status %d, stderr %q, stdout\n%s\nwant\n%s", args, status, errOut, out, want)
				}
			}
		})
	}
}

func TestPluginTopicHelpNamesTheBin(t *testing.T) {
	testdata, err := filepath.Abs(filepath.Join("testdata", "plugin-topic"))
	if err != nil {
		t.Fatal(err)
	}
	useTempHome(t)
	linkManifestPlugin(t, "code-analyzer", filepath.Join(testdata, "code-analyzer-manifest.json"))
	t.Setenv("OCLIF_COLUMNS", "")
	t.Setenv("FORCE_COLOR", "")
	saved := binName
	binName = "force --sf"
	t.Cleanup(func() { binName = saved })
	out, _, status := run("help", "code-analyzer")
	if status != 0 || !strings.Contains(out, "\nUSAGE\n  $ force --sf code-analyzer COMMAND\n\nCOMMANDS\n") {
		t.Errorf("status %d, stdout\n%s", status, out)
	}
}

// TestWrapHard compares wrapHard with wrap-ansi(text, columns, {hard:
// true}) of the sf installation, whose results are the expected values.
func TestWrapHard(t *testing.T) {
	cases := []struct {
		text    string
		columns int
		want    string
	}{
		{"Dump the Abstract Syntax Tree (AST) for a given source file.", 24, "Dump the Abstract Syntax\nTree (AST) for a given\nsource file."},
		{"exactly ten", 11, "exactly ten"},
		{"a bbbbbbbbbbbb c", 5, "a bbb\nbbbbb\nbbbb\nc"},
		{"bbbbbbbbbbbb", 5, "bbbbb\nbbbbb\nbb"},
		{"one\ntwo three", 5, "one\ntwo\nthree"},
		{"  lead and trail  ", 20, "lead and trail"},
		{"ab cdefghij", 5, "ab\ncdefg\nhij"},
		{"abcd efghijklmn", 5, "abcd\nefghi\njklmn"},
	}
	for _, tc := range cases {
		if got := wrapHard(tc.text, tc.columns); got != tc.want {
			t.Errorf("wrapHard(%q, %d) = %q, want %q", tc.text, tc.columns, got, tc.want)
		}
	}
}
