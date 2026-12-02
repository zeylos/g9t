// Package keys holds the key names, the actions, and the key bindings of g9t.
package keys

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// Name returns the key of msg in the notation of docs/keys.md.
func Name(msg tea.KeyPressMsg) string {
	k := tea.Key(msg)
	hasCtrlOrAlt := k.Mod.Contains(tea.ModCtrl) || k.Mod.Contains(tea.ModAlt)
	if k.Text != "" && !hasCtrlOrAlt {
		if k.Text == " " {
			return "<Space>"
		}
		return k.Text
	}
	var mods string
	for _, m := range modNames {
		if k.Mod.Contains(m.mod) {
			mods += m.name
		}
	}
	base := baseName(msg)
	if special, ok := specialNames[base]; ok {
		return "<" + mods + special + ">"
	}
	if mods == "" {
		return base
	}
	return "<" + mods + base + ">"
}

var modNames = []struct {
	mod  tea.KeyMod
	name string
}{
	{tea.ModCtrl, "C-"},
	{tea.ModAlt, "A-"},
	{tea.ModShift, "S-"},
	{tea.ModMeta, "M-"},
	{tea.ModHyper, "H-"},
	{tea.ModSuper, "D-"},
}

// baseName uses the key code, so the keyboard layout and the protocol flags do not change the name.
func baseName(msg tea.KeyPressMsg) string {
	k := tea.Key(msg)
	if unicode.IsPrint(k.Code) && k.Code != tea.KeySpace {
		return string(unicode.ToLower(k.Code))
	}
	stroke := msg.Keystroke()
	if i := strings.LastIndex(stroke, "+"); i >= 0 && i < len(stroke)-1 {
		return stroke[i+1:]
	}
	return stroke
}

var specialNames = map[string]string{
	"enter":     "CR",
	"esc":       "Esc",
	"tab":       "Tab",
	"space":     "Space",
	"backspace": "BS",
	"delete":    "Del",
	"insert":    "Insert",
	"up":        "Up",
	"down":      "Down",
	"left":      "Left",
	"right":     "Right",
	"home":      "Home",
	"end":       "End",
	"pgup":      "PageUp",
	"pgdown":    "PageDown",
}

// splitKeys splits a key entry such as "gg", "za" or "<C-x>" into key names.
func splitKeys(entry string) []string {
	var out []string
	for len(entry) > 0 {
		if entry[0] == '<' {
			if i := strings.IndexByte(entry, '>'); i > 1 {
				out = append(out, entry[:i+1])
				entry = entry[i+1:]
				continue
			}
		}
		n := 1
		for n < len(entry) && entry[n]&0xC0 == 0x80 {
			n++
		}
		out = append(out, entry[:n])
		entry = entry[n:]
	}
	return out
}
