// Package styles defines TermiNote's colour themes and text styles.
package styles

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Styles is one resolved theme. Meaning is never carried by colour alone, so
// the interface also works with NO_COLOR.
type Styles struct {
	Background color.Color
	Selection  color.Color

	Text    lipgloss.Style
	Strong  lipgloss.Style
	Muted   lipgloss.Style
	Faint   lipgloss.Style // borders and separators only: low contrast
	Accent  lipgloss.Style
	Success lipgloss.Style
	Warning lipgloss.Style
	Danger  lipgloss.Style

	palette map[string]lipgloss.Style
}

// New builds the dark or light theme.
func New(dark bool) Styles {
	pick := func(light, darkHex string) color.Color {
		if dark {
			return lipgloss.Color(darkHex)
		}
		return lipgloss.Color(light)
	}
	fg := func(light, darkHex string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(pick(light, darkHex))
	}
	accent := fg("#3F5BD9", "#8AA4FF")
	return Styles{
		Background: pick("#FBFBFA", "#16181D"),
		Selection:  pick("#E3E8F8", "#283044"),
		Text:       fg("#24272E", "#D7DAE0"),
		Strong:     fg("#101216", "#F3F4F7").Bold(true),
		Muted:      fg("#646A76", "#8B919E"),
		Faint:      fg("#C9CDD4", "#3D434F"),
		Accent:     accent,
		Success:    fg("#23794F", "#7FC8A0"),
		Warning:    fg("#946200", "#E3B86B"),
		Danger:     fg("#B3303E", "#F08A95"),
		palette: map[string]lipgloss.Style{
			"blue": accent, "green": fg("#23794F", "#7FC8A0"), "amber": fg("#946200", "#E3B86B"),
			"red": fg("#B3303E", "#F08A95"), "violet": fg("#7A3FC0", "#BE9BF5"),
			"teal": fg("#0F7480", "#6FC7CF"), "gray": fg("#646A76", "#8B919E"),
		},
	}
}

// Project returns the style for a project's palette colour name.
func (s Styles) Project(name string) lipgloss.Style {
	if st, ok := s.palette[name]; ok {
		return st
	}
	return s.Muted
}
