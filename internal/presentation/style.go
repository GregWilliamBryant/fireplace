package presentation

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
)

var plainFill = lipgloss.NewStyle()

var (
	accent = role("accent")
	muted  = role("muted")
	good   = role("success")
	bad    = role("error")
	warn   = role("warning")

	promptStyle = lipgloss.NewStyle().Foreground(accent).Bold(true)
	mutedStyle  = lipgloss.NewStyle().Foreground(muted)
	warnStyle   = lipgloss.NewStyle().Foreground(warn)
)

type skin struct {
	bg, fg, soft lipgloss.Color
	bg256        lipgloss.Color // the box fill where the terminal lacks 24-bit colour
	dim          bool
}

func boxSkin(r string) skin {
	return skin{bg: tint(r), bg256: fallback256[r], fg: role("text"), soft: role("subtext")}
}

var (
	caramel  = boxSkin("accent")
	espresso = skin{bg: blend(role("text"), role("background"), 0.08), bg256: fallback256["text"], fg: role("text"), soft: role("subtext")}
	sand     = boxSkin("muted")
	plum     = boxSkin("keyword")
	stone    = skin{bg: blend(role("border"), role("background"), 0.6), bg256: fallback256["border"], fg: role("text"), soft: role("subtext")}
	honey    = boxSkin("warning")
	brick    = boxSkin("error")
	sky      = boxSkin("function")
	coral    = boxSkin("accent-alt")
	frost    = boxSkin("info")
	boxSkins = []skin{caramel, espresso, sand, plum, stone, honey, brick, sky, coral, frost}
)

var (
	okInk      = role("success")
	failInk    = role("error")
	cautionInk = role("warning")
)

func (s skin) style(fg lipgloss.Color) lipgloss.Style {
	bg := s.bg
	if lipgloss.ColorProfile() != termenv.TrueColor && s.bg256 != "" {
		bg = s.bg256
	}
	return lipgloss.NewStyle().Background(bg).Foreground(fg).Faint(s.dim)
}

func (s skin) plain() lipgloss.Style   { return s.style(s.fg) }
func (s skin) quiet() lipgloss.Style   { return s.style(s.soft) }
func (s skin) strong() lipgloss.Style  { return s.style(s.fg).Bold(true) }
func (s skin) ok() lipgloss.Style      { return s.style(okInk) }
func (s skin) fail() lipgloss.Style    { return s.style(failInk) }
func (s skin) caution() lipgloss.Style { return s.style(cautionInk) }
func (s skin) fill() lipgloss.Style    { return s.style(s.fg) }

func (s skin) dimmed(dim bool) skin {
	s.dim = dim
	return s
}

func skinOf(a activity.Activity) skin {
	switch a.Kind {
	case activity.Prompt:
		return caramel
	case activity.Thinking:
		return sand
	case activity.Message:
		return espresso
	case activity.Result:
		if a.Failed {
			return brick
		}
		return stone
	case activity.Danger:
		return brick
	case activity.Notice:
		if a.Failed {
			return brick
		}
		return honey
	case activity.Boundary:
		if a.Failed {
			return brick
		}
		return caramel
	}
	if a.Failing() {
		return brick
	}
	switch a.Kind {
	case activity.Investigate:
		return sky
	case activity.Execute:
		return coral
	case activity.Delegate:
		return frost
	}
	return plum
}
