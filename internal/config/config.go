package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/zeylos/g9t/internal/diff"
)

var (
	themeModes = []string{"auto", "dark", "light"}
	themeNames = []string{"github", "opencode"}
)

const (
	maxContext  = 1 << 20
	minInterval = 100 * time.Millisecond
)

// Config holds the options of g9t.
type Config struct {
	Refresh struct{ StatusInterval, RefsInterval time.Duration }
	Tree    struct {
		Side  string
		Width int
	}
	Diff struct {
		FullFile bool
		Wrap     bool
		Context  int
	}
	Theme struct{ Mode, Name string }
	Copy  diff.Templates
}

// Default returns the default options.
func Default() Config {
	var c Config
	c.Refresh.StatusInterval = 2 * time.Second
	c.Refresh.RefsInterval = 2 * time.Second
	c.Tree.Side = "right"
	c.Tree.Width = 40
	c.Diff.FullFile = true
	c.Diff.Wrap = true
	c.Diff.Context = 3
	c.Theme.Mode = "auto"
	c.Theme.Name = "opencode"
	c.Copy = diff.DefaultTemplates()
	return c
}

// Path returns the path of the configuration file.
func Path(getenv func(string) string) string {
	if dir := getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "g9t", "config.toml")
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".config", "g9t", "config.toml")
	}
	return ""
}

// Load reads the file at path. A wrong option gives a warning and keeps its default.
func Load(path string) (Config, []string, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil, nil
	}
	if err != nil {
		return cfg, nil, err
	}
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return Default(), nil, &SyntaxError{Path: path, Err: err}
	}
	l := loader{cfg: &cfg}
	l.apply(raw)
	return cfg, l.warnings, nil
}

// SyntaxError is a configuration file that is not valid TOML.
type SyntaxError struct {
	Path string
	Err  error
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("invalid TOML in %s: %v", e.Path, e.Err) }

func (e *SyntaxError) Unwrap() error { return e.Err }

func (e *SyntaxError) parse() (toml.ParseError, bool) {
	var pe toml.ParseError
	ok := errors.As(e.Err, &pe)
	return pe, ok
}

// Short is the line number and the cause, for a one-line message.
func (e *SyntaxError) Short() string {
	pe, ok := e.parse()
	if !ok {
		return e.Err.Error()
	}
	return fmt.Sprintf("line %d: %s", pe.Position.Line, pe.Message)
}

// Detail is the path, the line, the cause and the text of the faulty line, for a text view.
func (e *SyntaxError) Detail() string {
	pe, ok := e.parse()
	if !ok {
		return "Configuration error\n\nFile: " + e.Path + "\n" + e.Err.Error() + "\n"
	}
	out := fmt.Sprintf("Configuration error\n\nFile:   %s\nLine:   %d, column %d\nCause:  %s\n", e.Path, pe.Position.Line, pe.Position.Col, pe.Message)
	if pe.Usage != "" {
		out += "\n" + strings.TrimSpace(pe.Usage) + "\n"
	}
	return out + "\nThe program uses the default values.\n"
}

type loader struct {
	cfg      *Config
	warnings []string
}

func (l *loader) warn(format string, args ...any) {
	l.warnings = append(l.warnings, "config: "+fmt.Sprintf(format, args...))
}

func (l *loader) apply(raw map[string]any) {
	tables := map[string]func(string, any){
		"refresh": l.refresh,
		"tree":    l.tree,
		"diff":    l.diff,
		"theme":   l.theme,
		"copy":    l.copy,
	}
	for _, name := range sortedKeys(raw) {
		set, ok := tables[name]
		if !ok {
			if table, isTable := raw[name].(map[string]any); isTable && len(table) > 0 {
				for _, key := range sortedKeys(table) {
					l.warn("unknown key %q", name+"."+key)
				}
				continue
			}
			l.warn("unknown key %q", name)
			continue
		}
		table, ok := raw[name].(map[string]any)
		if !ok {
			l.warn("%q must be a table", name)
			continue
		}
		for _, key := range sortedKeys(table) {
			set(key, table[key])
		}
	}
}

func (l *loader) refresh(key string, v any) {
	switch key {
	case "status_interval":
		l.duration("refresh.status_interval", v, &l.cfg.Refresh.StatusInterval)
	case "refs_interval":
		l.duration("refresh.refs_interval", v, &l.cfg.Refresh.RefsInterval)
	default:
		l.warn("unknown key %q", "refresh."+key)
	}
}

func (l *loader) tree(key string, v any) {
	switch key {
	case "side":
		s, ok := v.(string)
		if !ok || (s != "right" && s != "left") {
			l.warn("tree.side must be \"right\" or \"left\"")
			return
		}
		l.cfg.Tree.Side = s
	case "width":
		n, ok := v.(int64)
		if !ok || n < 10 || n > 200 {
			l.warn("tree.width must be an integer from 10 to 200")
			return
		}
		l.cfg.Tree.Width = int(n)
	default:
		l.warn("unknown key %q", "tree."+key)
	}
}

func (l *loader) diff(key string, v any) {
	switch key {
	case "full_file":
		b, ok := v.(bool)
		if !ok {
			l.warn("diff.full_file must be true or false")
			return
		}
		l.cfg.Diff.FullFile = b
	case "wrap":
		b, ok := v.(bool)
		if !ok {
			l.warn("diff.wrap must be true or false")
			return
		}
		l.cfg.Diff.Wrap = b
	case "context":
		n, ok := v.(int64)
		if !ok || n < 0 || n > maxContext {
			l.warn("diff.context must be an integer from 0 to %d", maxContext)
			return
		}
		l.cfg.Diff.Context = int(n)
	default:
		l.warn("unknown key %q", "diff."+key)
	}
}

func (l *loader) theme(key string, v any) {
	switch key {
	case "mode":
		s, ok := v.(string)
		if !ok || !slices.Contains(themeModes, s) {
			l.warn("theme.mode must be %s", `"auto", "dark" or "light"`)
			return
		}
		l.cfg.Theme.Mode = s
	case "name":
		s, ok := v.(string)
		if !ok || !slices.Contains(themeNames, s) {
			l.warn("theme.name must be %s", `"github" or "opencode"`)
			return
		}
		l.cfg.Theme.Name = s
	default:
		l.warn("unknown key %q", "theme."+key)
	}
}

func (l *loader) copy(key string, v any) {
	var dst *string
	var need []string
	switch key {
	case "file":
		dst, need = &l.cfg.Copy.File, []string{"{path}"}
	case "line":
		dst, need = &l.cfg.Copy.Line, []string{"{path}", "{line}"}
	case "range":
		dst, need = &l.cfg.Copy.Range, []string{"{path}", "{start}", "{end}"}
	default:
		l.warn("unknown key %q", "copy."+key)
		return
	}
	s, ok := v.(string)
	if !ok || slices.ContainsFunc(need, func(p string) bool { return !strings.Contains(s, p) }) {
		l.warn("copy.%s must be a string with %s", key, strings.Join(need, ", "))
		return
	}
	*dst = s
}

func (l *loader) duration(name string, v any, dst *time.Duration) {
	s, ok := v.(string)
	if !ok {
		l.warn("%s must be a string such as \"2s\"", name)
		return
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		l.warn("%s is not a valid duration of 0 or more: %q", name, s)
		return
	}
	if d > 0 && d < minInterval {
		l.warn("%s must be \"0\" or at least \"100ms\": %q", name, s)
		return
	}
	*dst = d
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
