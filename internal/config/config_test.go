package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zeylos/g9t/internal/ui/theme"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDefault(t *testing.T) {
	c := Default()
	if c.Refresh.StatusInterval != 2*time.Second || c.Refresh.RefsInterval != 2*time.Second ||
		c.Tree.Side != "right" || c.Tree.Width != 40 || !c.Diff.FullFile || !c.Diff.Wrap || c.Diff.Context != 3 || c.Theme.Mode != "auto" || c.Theme.Name != "opencode" ||
		c.Copy.File != "{path}" || c.Copy.Line != "{path}:{line}" || c.Copy.Range != "{path}:{start}-{end}" {
		t.Errorf("wrong defaults: %+v", c)
	}
}

func TestLoadExample(t *testing.T) {
	p := write(t, `
[refresh]
status_interval = "2s"
refs_interval = "500ms"

[tree]
side = "left"
width = 36

[diff]
full_file = false
wrap = false
context = 5

[theme]
mode = "light"

[copy]
file = "@{path}"
line = "@{path}#L{line}"
range = "@{path}#L{start}-{end}"
`)
	c, w, err := Load(p)
	if err != nil || len(w) != 0 {
		t.Fatalf("err %v, warnings %v", err, w)
	}
	if c.Refresh.RefsInterval != 500*time.Millisecond || c.Tree.Side != "left" || c.Tree.Width != 36 ||
		c.Diff.FullFile || c.Diff.Wrap || c.Diff.Context != 5 || c.Theme.Mode != "light" || c.Copy.File != "@{path}" ||
		c.Copy.Line != "@{path}#L{line}" || c.Copy.Range != "@{path}#L{start}-{end}" {
		t.Errorf("wrong values: %+v", c)
	}
}

func TestLoadZeroDuration(t *testing.T) {
	c, w, err := Load(write(t, "[refresh]\nstatus_interval = \"0\"\n"))
	if err != nil || len(w) != 0 || c.Refresh.StatusInterval != 0 || c.Refresh.RefsInterval != 2*time.Second {
		t.Errorf("got %+v, %v, %v", c.Refresh, w, err)
	}
}

func TestLoadMissing(t *testing.T) {
	c, w, err := Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil || len(w) != 0 || c != Default() {
		t.Errorf("got %v, %v", w, err)
	}
}

func TestLoadInvalidTOML(t *testing.T) {
	c, _, err := Load(write(t, "[tree\nside = "))
	if err == nil {
		t.Fatal("want an error")
	}
	if c != Default() {
		t.Error("want the defaults")
	}
}

func TestLoadWrongValue(t *testing.T) {
	cases := []struct{ name, toml, key string }{
		{"side value", "[tree]\nside = \"top\"", "tree.side"},
		{"side type", "[tree]\nside = 1", "tree.side"},
		{"width low", "[tree]\nwidth = 9", "tree.width"},
		{"width high", "[tree]\nwidth = 201", "tree.width"},
		{"width type", "[tree]\nwidth = \"40\"", "tree.width"},
		{"context negative", "[diff]\ncontext = -1", "diff.context"},
		{"context type", "[diff]\ncontext = 1.5", "diff.context"},
		{"full_file type", "[diff]\nfull_file = \"yes\"", "diff.full_file"},
		{"wrap type", "[diff]\nwrap = \"no\"", "diff.wrap"},
		{"status parse", "[refresh]\nstatus_interval = \"soon\"", "refresh.status_interval"},
		{"status negative", "[refresh]\nstatus_interval = \"-1s\"", "refresh.status_interval"},
		{"status type", "[refresh]\nstatus_interval = 2", "refresh.status_interval"},
		{"status too small", "[refresh]\nstatus_interval = \"50ms\"", "refresh.status_interval"},
		{"refs too small", "[refresh]\nrefs_interval = \"1ns\"", "refresh.refs_interval"},
		{"line without path", "[copy]\nline = \"{line}\"", "copy.line"},
		{"line without line", "[copy]\nline = \"{path}\"", "copy.line"},
		{"range without end", "[copy]\nrange = \"{path}:{start}\"", "copy.range"},
		{"range without start", "[copy]\nrange = \"{path}:{end}\"", "copy.range"},
		{"refs parse", "[refresh]\nrefs_interval = \"x\"", "refresh.refs_interval"},
		{"file template", "[copy]\nfile = \"name\"", "copy.file"},
		{"line template", "[copy]\nline = \"{line}\"", "copy.line"},
		{"range type", "[copy]\nrange = 3", "copy.range"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			other, check := "[tree]\nwidth = 50\n", func(c *Config) bool { return c.Tree.Width == 50 }
			if strings.HasPrefix(tc.key, "tree.") {
				other, check = "[refresh]\nrefs_interval = \"1s\"\n", func(c *Config) bool { return c.Refresh.RefsInterval == time.Second }
			}
			c, w, err := Load(write(t, tc.toml+"\n"+other))
			if err != nil {
				t.Fatal(err)
			}
			if len(w) != 1 || !strings.Contains(w[0], tc.key) {
				t.Fatalf("warnings %q, want one for %s", w, tc.key)
			}
			if !check(&c) {
				t.Error("a valid option did not apply")
			}
			c.Tree.Width, c.Refresh.RefsInterval = Default().Tree.Width, Default().Refresh.RefsInterval
			if c != Default() {
				t.Errorf("the wrong option did not keep its default: %+v", c)
			}
		})
	}
}

func TestLoadUnknown(t *testing.T) {
	c, w, err := Load(write(t, "[tree]\nsdie = \"left\"\nwidth = 30\n[color]\nx = 1\n[refresh]\nfoo = 1\n[diff]\nbar = 1\n[copy]\nbaz = \"{path}\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(w) != 5 {
		t.Fatalf("warnings %q", w)
	}
	joined := strings.Join(w, "\n")
	for _, k := range []string{"tree.sdie", "color", "refresh.foo", "diff.bar", "copy.baz"} {
		if !strings.Contains(joined, k) {
			t.Errorf("no warning for %s", k)
		}
	}
	if c.Tree.Width != 30 {
		t.Error("a valid option did not apply")
	}
}

func TestLoadNotATable(t *testing.T) {
	_, w, err := Load(write(t, "tree = 3\n"))
	if err != nil || len(w) != 1 || !strings.Contains(w[0], "tree") {
		t.Errorf("got %q, %v", w, err)
	}
}

func TestPath(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"xdg", map[string]string{"XDG_CONFIG_HOME": "/x", "HOME": "/h"}, "/x/g9t/config.toml"},
		{"home", map[string]string{"HOME": "/h"}, "/h/.config/g9t/config.toml"},
		{"empty xdg", map[string]string{"XDG_CONFIG_HOME": "", "HOME": "/h"}, "/h/.config/g9t/config.toml"},
		{"none", nil, ""},
	}
	for _, tc := range cases {
		if got := Path(env(tc.env)); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLoadWarningNames(t *testing.T) {
	_, w, _ := Load(write(t, "[diff]\ncontext = -1\nwrap = 1\n[copy]\nrange = \"{path}\"\n"))
	joined := strings.Join(w, "\n")
	for _, want := range []string{"from 0 to 1048576", "diff.wrap must be true or false", "{path}, {start}, {end}"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings %q lack %q", w, want)
		}
	}
}

func TestLoadSmallIntervalBoundaries(t *testing.T) {
	c, w, err := Load(write(t, "[refresh]\nstatus_interval = \"100ms\"\nrefs_interval = \"0\"\n"))
	if err != nil || len(w) != 0 || c.Refresh.StatusInterval != 100*time.Millisecond || c.Refresh.RefsInterval != 0 {
		t.Errorf("got %+v, %q, %v", c.Refresh, w, err)
	}
}

func TestSyntaxErrorTexts(t *testing.T) {
	path := write(t, "[tree]\nside = \"left\"\nwidth = = 3\n")
	_, _, err := Load(path)
	var se *SyntaxError
	if !errors.As(err, &se) {
		t.Fatalf("error %v is not a SyntaxError", err)
	}
	if got := se.Short(); !strings.HasPrefix(got, "line 3: ") {
		t.Errorf("short text %q", got)
	}
	for _, want := range []string{path, "Line:   3", "Cause:", "default values"} {
		if !strings.Contains(se.Detail(), want) {
			t.Errorf("detail lacks %q:\n%s", want, se.Detail())
		}
	}
	if !strings.Contains(err.Error(), "invalid TOML in "+path) {
		t.Errorf("error text %q", err)
	}
}

func TestLoadThemeMode(t *testing.T) {
	for _, mode := range []string{"auto", "dark", "light"} {
		c, w, err := Load(write(t, "[theme]\nmode = \""+mode+"\"\n"))
		if err != nil || len(w) != 0 || c.Theme.Mode != mode {
			t.Errorf("%s: got %q, %v, %v", mode, c.Theme.Mode, w, err)
		}
	}
}

func TestLoadThemeName(t *testing.T) {
	c, w, err := Load(write(t, "[theme]\nname = \"opencode\"\n"))
	if err != nil || len(w) != 0 || c.Theme.Name != "opencode" {
		t.Errorf("got %q, %v, %v", c.Theme.Name, w, err)
	}
}

func TestLoadThemeNameWrong(t *testing.T) {
	c, w, err := Load(write(t, "[theme]\nname = \"night\"\n"))
	if err != nil || len(w) != 1 || w[0] != `config: theme.name must be "github" or "opencode"` || c.Theme.Name != "opencode" {
		t.Errorf("got %q, %v, %v", c.Theme.Name, w, err)
	}
}

func TestThemeNamesMatchTheme(t *testing.T) {
	if !slices.Equal(themeNames, theme.Names) {
		t.Errorf("config lists %v, theme lists %v", themeNames, theme.Names)
	}
}

func TestLoadThemeModeWrong(t *testing.T) {
	for _, content := range []string{"[theme]\nmode = \"night\"\n", "[theme]\nmode = 3\n", "[theme]\nmode = \"Dark\"\n"} {
		c, w, err := Load(write(t, content))
		if err != nil || len(w) != 1 || w[0] != `config: theme.mode must be "auto", "dark" or "light"` || c.Theme.Mode != "auto" {
			t.Errorf("%q: got %q, %v, %v", content, c.Theme.Mode, w, err)
		}
	}
}

func TestLoadThemeStyleIsUnknownKey(t *testing.T) {
	c, w, err := Load(write(t, "[theme]\nstyle = \"night\"\n"))
	if err != nil || len(w) != 1 || w[0] != `config: unknown key "theme.style"` || c.Theme.Mode != "auto" {
		t.Errorf("got %q, %v, %v", c.Theme.Mode, w, err)
	}
}

func TestLoadThemeUnknownKey(t *testing.T) {
	_, w, _ := Load(write(t, "[theme]\ncolor = \"red\"\n"))
	if len(w) != 1 || !strings.Contains(w[0], `unknown key "theme.color"`) {
		t.Errorf("unknown key: %v", w)
	}
}

func TestLoadForgeSectionIsUnknown(t *testing.T) {
	c, w, err := Load(write(t, "[forge]\nkind = \"gitlab\"\n\n[tree]\nwidth = 50\n"))
	if err != nil || len(w) != 1 || !strings.Contains(w[0], `unknown key "forge.kind"`) || c.Tree.Width != 50 {
		t.Errorf("got width %d, %v, %v", c.Tree.Width, w, err)
	}
	_, w, _ = Load(write(t, "[forge]\nkind = \"gitlab\"\nremote = \"upstream\"\n"))
	if len(w) != 2 || !strings.Contains(w[0], `"forge.kind"`) || !strings.Contains(w[1], `"forge.remote"`) {
		t.Errorf("warnings %v", w)
	}
}

func TestLoadUnknownTablesAndKeys(t *testing.T) {
	cases := []struct {
		name, content string
		want          []string
	}{
		{"forge with no key", "[forge]\n", []string{`unknown key "forge"`}},
		{"forge with one key", "[forge]\nkind = \"gitlab\"\n", []string{`unknown key "forge.kind"`}},
		{"forge with two keys", "[forge]\nkind = \"gitlab\"\nremote = \"up\"\n", []string{`unknown key "forge.kind"`, `unknown key "forge.remote"`}},
		{"forge sub table", "[forge.x]\na = 1\n", []string{`unknown key "forge.x"`}},
		{"forge empty inline table", "forge = {}\n", []string{`unknown key "forge"`}},
		{"unknown table with no key", "[foo]\n", []string{`unknown key "foo"`}},
		{"array of tables", "[[foo]]\na = 1\n", []string{`unknown key "foo"`}},
		{"unknown top-level key", "x = 1\n", []string{`unknown key "x"`}},
		{"known table with an unknown key", "[tree]\ncolor = 1\n", []string{`unknown key "tree.color"`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, w, err := Load(write(t, c.content))
			if err != nil || len(w) != len(c.want) {
				t.Fatalf("warnings %v, err %v; want %v", w, err, c.want)
			}
			for i := range w {
				if !strings.Contains(w[i], c.want[i]) {
					t.Errorf("warning %d is %q, want %q", i, w[i], c.want[i])
				}
			}
		})
	}
}
