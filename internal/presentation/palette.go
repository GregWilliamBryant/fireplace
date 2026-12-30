package presentation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/charmbracelet/lipgloss"
)

// The display takes every colour from the Cozy theme's semantic roles
// (vesper, dark flavour). This file is the only place colours are named: change
// a role here, or in the palette file, and no other display code changes.

// cozyColours are the named vesper colours the roles point at.
var cozyColours = map[string]string{
	"amber": "#f5a742", "coral": "#db8776", "crimson": "#e06c75", "gold": "#d2b956",
	"lavender": "#a8c4c2", "mauve": "#9d7cd8", "sky": "#8fb8cc", "teal": "#65b3a9",
	"base": "#0e0e11", "text": "#e8e7ee", "subtext1": "#b6b5c0", "overlay2": "#746487",
	"surface2": "#2c2a32",
}

// cozyRoles are the vesper roles the display uses.
var cozyRoles = map[string]string{
	"accent": "amber", "accent-alt": "coral", "keyword": "mauve", "function": "sky",
	"info": "lavender", "success": "teal", "warning": "gold", "error": "crimson",
	"background": "base", "text": "text", "subtext": "subtext1", "muted": "overlay2",
	"border": "surface2",
}

// cozyPath is where the owner's palette lives, relative to the home directory.
const cozyPath = "dev/theming/cozy-theme/palette.json"

// theme maps each role to a hex colour.
type theme map[string]string

// builtinTheme is the built-in copy of the vesper roles.
func builtinTheme() theme {
	t := theme{}
	for role, name := range cozyRoles {
		t[role] = cozyColours[name]
	}
	return t
}

// loadTheme reads the vesper roles from the Cozy palette file at path. Roles the
// file does not resolve keep their built-in colour, and an unreadable file leaves
// the built-in theme whole.
func loadTheme(path string) theme {
	t := builtinTheme()
	raw, err := os.ReadFile(path)
	if err != nil {
		return t
	}
	var file struct {
		Vesper struct {
			Roles  map[string]string                          `json:"roles"`
			Colors map[string]map[string]struct{ Hex string } `json:"colors"`
		} `json:"vesper"`
	}
	if json.Unmarshal(raw, &file) != nil {
		return t
	}
	hex := map[string]string{}
	for _, group := range file.Vesper.Colors {
		for name, c := range group {
			hex[name] = c.Hex
		}
	}
	for role := range cozyRoles {
		if h, ok := hex[file.Vesper.Roles[role]]; ok && validHex(h) {
			t[role] = h
		}
	}
	return t
}

func validHex(h string) bool {
	var r, g, b int
	n, err := fmt.Sscanf(h, "#%02x%02x%02x", &r, &g, &b)
	return err == nil && n == 3 && len(h) == 7
}

// palette is the theme the display uses.
var palette = func() theme {
	if home, err := os.UserHomeDir(); err == nil {
		return loadTheme(filepath.Join(home, cozyPath))
	}
	return builtinTheme()
}()

func role(name string) lipgloss.Color { return lipgloss.Color(palette[name]) }

// blend mixes colour a into b by fraction f of a. Both are #rrggbb.
func blend(a, b lipgloss.Color, f float64) lipgloss.Color {
	var ar, ag, ab, br, bg, bb int
	_, _ = fmt.Sscanf(string(a), "#%02x%02x%02x", &ar, &ag, &ab)
	_, _ = fmt.Sscanf(string(b), "#%02x%02x%02x", &br, &bg, &bb)
	mix := func(x, y int) int { return int(float64(x)*f + float64(y)*(1-f) + 0.5) }
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", mix(ar, br), mix(ag, bg), mix(ab, bb)))
}

// tint is a box background: the role's colour lowered into the terminal's own.
func tint(r string) lipgloss.Color { return blend(role(r), role("background"), 0.14) }

// fallback256 are the box fills for terminals without 24-bit colour, where the
// dark tints would collapse onto one another. Keyed by role.
var fallback256 = map[string]lipgloss.Color{
	"accent": "94", "text": "235", "muted": "60", "keyword": "54",
	"border": "234", "warning": "58", "error": "52",
	"function": "24", "accent-alt": "88", "info": "23",
}
