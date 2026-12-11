package tui

import "github.com/charmbracelet/lipgloss"

// theme is one built-in palette (config.Themes lists the names). Every color
// has a light and a dark value; the terminal background (or ui.background)
// picks one.
type theme struct {
	accent, text, muted, subtle lipgloss.AdaptiveColor
	ok, warn, danger            lipgloss.AdaptiveColor
	local, cloud                lipgloss.AdaptiveColor
	bar                         lipgloss.AdaptiveColor // status bar background
	badge                       lipgloss.AdaptiveColor // text on the side and bypass badges
	bg                          lipgloss.AdaptiveColor // background with ui.background = "theme"
}

func ac(light, dark string) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: light, Dark: dark}
}

var themes = map[string]theme{
	// ocak: the original palette (violet accent).
	"ocak": {
		accent: ac("#5A3FD6", "#A08CFF"), text: ac("#1C1C22", "#E6E6EC"),
		muted: ac("#6B6B76", "#8A8A96"), subtle: ac("#D9D9E0", "#3A3A44"),
		ok: ac("#1F8A4C", "#4CC38A"), warn: ac("#A86400", "#F0B429"), danger: ac("#C62828", "#FF6B6B"),
		local: ac("#0B7A75", "#3CC8C0"), cloud: ac("#1E5BB8", "#6EA8FF"),
		bar: ac("#ECECF1", "#24242C"), badge: ac("#FFFFFF", "#FFFFFF"), bg: ac("#FAFAFC", "#16161C"),
	},
	// ember: warm orange, like a hearth (ocak).
	"ember": {
		accent: ac("#B5520B", "#FF9A3C"), text: ac("#2A1E16", "#EDE6DF"),
		muted: ac("#7A6A5E", "#9A8F86"), subtle: ac("#E3D5C8", "#4A3F38"),
		ok: ac("#3E7D1E", "#8BC34A"), warn: ac("#9A6400", "#FFC857"), danger: ac("#C0392B", "#FF5E5B"),
		local: ac("#8A5A00", "#E9C46A"), cloud: ac("#2D6A9F", "#7FB3D5"),
		bar: ac("#F3E9DF", "#2B231E"), badge: ac("#FFFFFF", "#1C1714"), bg: ac("#FFF8F1", "#1C1714"),
	},
	// ocean: blues and teals.
	"ocean": {
		accent: ac("#0B6E99", "#4FC3F7"), text: ac("#0F2A36", "#E0F2F7"),
		muted: ac("#5B7684", "#7FA3B3"), subtle: ac("#CFE3EC", "#2A4452"),
		ok: ac("#16815A", "#5ED3A1"), warn: ac("#9A6200", "#F6C177"), danger: ac("#B3261E", "#F2777A"),
		local: ac("#00796B", "#80CBC4"), cloud: ac("#3F51B5", "#A5B4FC"),
		bar: ac("#E3F1F7", "#12303D"), badge: ac("#FFFFFF", "#0B1F2A"), bg: ac("#F4FAFD", "#0B1F2A"),
	},
	// forest: greens and earth tones.
	"forest": {
		accent: ac("#4E7D1E", "#9CCC65"), text: ac("#1E2A18", "#E4EBDD"),
		muted: ac("#66735C", "#8C9A80"), subtle: ac("#D8E2CE", "#3A4733"),
		ok: ac("#2E7D32", "#81C784"), warn: ac("#8D6E00", "#E6C84F"), danger: ac("#B23B3B", "#E57373"),
		local: ac("#00796B", "#4DB6AC"), cloud: ac("#3B5BA5", "#90A4D4"),
		bar: ac("#EDF2E6", "#1F2A1A"), badge: ac("#FFFFFF", "#141C12"), bg: ac("#F7FAF3", "#141C12"),
	},
	// nord: the Nord palette (MIT).
	"nord": {
		accent: ac("#5E81AC", "#88C0D0"), text: ac("#2E3440", "#ECEFF4"),
		muted: ac("#4C566A", "#9AA5B8"), subtle: ac("#D8DEE9", "#4C566A"),
		ok: ac("#5E8A4A", "#A3BE8C"), warn: ac("#B5862A", "#EBCB8B"), danger: ac("#BF616A", "#BF616A"),
		local: ac("#4C8C8B", "#8FBCBB"), cloud: ac("#3B6E9E", "#81A1C1"),
		bar: ac("#E5E9F0", "#3B4252"), badge: ac("#FFFFFF", "#2E3440"), bg: ac("#ECEFF4", "#2E3440"),
	},
	// gruvbox: the gruvbox palette (MIT).
	"gruvbox": {
		accent: ac("#AF3A03", "#FE8019"), text: ac("#3C3836", "#EBDBB2"),
		muted: ac("#7C6F64", "#A89984"), subtle: ac("#D5C4A1", "#504945"),
		ok: ac("#79740E", "#B8BB26"), warn: ac("#B57614", "#FABD2F"), danger: ac("#9D0006", "#FB4934"),
		local: ac("#427B58", "#8EC07C"), cloud: ac("#076678", "#83A598"),
		bar: ac("#EBDBB2", "#3C3836"), badge: ac("#FBF1C7", "#282828"), bg: ac("#FBF1C7", "#282828"),
	},
	// mono: grays only; meaning comes from symbols (+/-, ✗, ⚠) and bold.
	"mono": {
		accent: ac("#000000", "#FFFFFF"), text: ac("#202020", "#D0D0D0"),
		muted: ac("#707070", "#808080"), subtle: ac("#C8C8C8", "#444444"),
		ok: ac("#202020", "#D0D0D0"), warn: ac("#000000", "#FFFFFF"), danger: ac("#000000", "#FFFFFF"),
		local: ac("#404040", "#B0B0B0"), cloud: ac("#404040", "#B0B0B0"),
		bar: ac("#E6E6E6", "#262626"), badge: ac("#FFFFFF", "#000000"), bg: ac("#FFFFFF", "#000000"),
	},
	// contrast: high contrast for bright rooms and low vision.
	"contrast": {
		accent: ac("#0000C0", "#FFFF00"), text: ac("#000000", "#FFFFFF"),
		muted: ac("#404040", "#C0C0C0"), subtle: ac("#000000", "#FFFFFF"),
		ok: ac("#006400", "#00FF00"), warn: ac("#8B4500", "#FFD700"), danger: ac("#B00000", "#FF4040"),
		local: ac("#006B6B", "#00FFFF"), cloud: ac("#0030A0", "#80A0FF"),
		bar: ac("#E8E8E8", "#1A1A1A"), badge: ac("#FFFFFF", "#000000"), bg: ac("#FFFFFF", "#000000"),
	},
}

func themeByName(name string) theme {
	if t, ok := themes[name]; ok {
		return t
	}
	return themes["ocak"]
}
