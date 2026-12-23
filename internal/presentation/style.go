package presentation

import (
	"github.com/charmbracelet/lipgloss"

	"fireplace/internal/activity"
)

var plainFill = lipgloss.NewStyle()

var (
	accent = lipgloss.Color("208")
	muted  = lipgloss.Color("244")
	good   = lipgloss.Color("42")
	bad    = lipgloss.Color("203")
	warn   = lipgloss.Color("220")

	promptStyle = lipgloss.NewStyle().Foreground(accent).Bold(true)
	mutedStyle  = lipgloss.NewStyle().Foreground(muted)
	warnStyle   = lipgloss.NewStyle().Foreground(warn)
)

type skin struct {
	bg, fg, soft lipgloss.Color
	dim          bool
}

var (
	caramel  = skin{bg: "#5C4430", fg: "#F3E5D2", soft: "#D4BB9F"}
	espresso = skin{bg: "#3A2E28", fg: "#EFE4D6", soft: "#AE9C8B"}
	sand     = skin{bg: "#4A4034", fg: "#EADFC8", soft: "#C6B89B"}
	plum     = skin{bg: "#41374F", fg: "#E8E0F2", soft: "#BCB0D6"}
	stone    = skin{bg: "#454240", fg: "#ECE8E3", soft: "#C0BAB1"}
	honey    = skin{bg: "#51442A", fg: "#F3E6BF", soft: "#CFBE86"}
	brick    = skin{bg: "#5E3733", fg: "#F7DCD7", soft: "#DDB3AD"}
	boxSkins = []skin{caramel, espresso, sand, plum, stone, honey, brick}
)

const (
	okInk      = lipgloss.Color("#86D4A3")
	failInk    = lipgloss.Color("#F8AAA2")
	cautionInk = lipgloss.Color("#E8BB63")
)

func (s skin) style(fg lipgloss.Color) lipgloss.Style {
	return lipgloss.NewStyle().Background(s.bg).Foreground(fg).Faint(s.dim)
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
	return plum
}
