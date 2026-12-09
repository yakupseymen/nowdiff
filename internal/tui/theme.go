package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// theme is a named color palette for the UI. Chroma is the matching syntax
// highlighting style.
type theme struct {
	name   string
	chroma string

	border      string
	focused     string
	selectedBG  string
	dir         string
	modified    string
	added       string
	deleted     string
	renamed     string
	addedLine   string
	deletedLine string
	context     string
	lineNo      string
	addedNo     string
	deletedNo   string
	oldLineFG   string
	oldLineBG   string
	newLineFG   string
	newLineBG   string
	sep         string
	err         string
	warn        string
	overlay     string
	modalBG     string
	recent      string
	branch      string
	addedBG     string
	deletedBG   string
}

var themeList = []theme{
	{
		name:        "default",
		chroma:      "monokai",
		border:      "240",
		focused:     "62",
		selectedBG:  "236",
		dir:         "39",
		modified:    "220",
		added:       "78",
		deleted:     "203",
		renamed:     "75",
		addedLine:   "78",
		deletedLine: "203",
		context:     "250",
		lineNo:      "240",
		addedNo:     "71",
		deletedNo:   "167",
		oldLineFG:   "210",
		oldLineBG:   "52",
		newLineFG:   "120",
		newLineBG:   "22",
		sep:         "240",
		err:         "203",
		warn:        "220",
		overlay:     "62",
		modalBG:     "235",
		recent:      "214",
		branch:      "75",
		addedBG:     "#163a1e",
		deletedBG:   "#3e1c1e",
	},
	{
		name:        "midnight",
		chroma:      "dracula",
		border:      "#44475a",
		focused:     "#bd93f9",
		selectedBG:  "#2b2e4a",
		dir:         "#8be9fd",
		modified:    "#ffb86c",
		added:       "#50fa7b",
		deleted:     "#ff5555",
		renamed:     "#bd93f9",
		addedLine:   "#50fa7b",
		deletedLine: "#ff5555",
		context:     "#c8ccd4",
		lineNo:      "#6272a4",
		addedNo:     "#50fa7b",
		deletedNo:   "#ff79c6",
		oldLineFG:   "#ffb8b8",
		oldLineBG:   "#4a1f26",
		newLineFG:   "#b8ffc8",
		newLineBG:   "#1f4a2a",
		sep:         "#44475a",
		err:         "#ff5555",
		warn:        "#ffb86c",
		overlay:     "#bd93f9",
		modalBG:     "#21222c",
		recent:      "#f1fa8c",
		branch:      "#8be9fd",
		addedBG:     "#1f4a2a",
		deletedBG:   "#4a1f26",
	},
	{
		name:        "nord",
		chroma:      "nord",
		border:      "#4c566a",
		focused:     "#88c0d0",
		selectedBG:  "#3b4252",
		dir:         "#88c0d0",
		modified:    "#ebcb8b",
		added:       "#a3be8c",
		deleted:     "#bf616a",
		renamed:     "#81a1c1",
		addedLine:   "#a3be8c",
		deletedLine: "#bf616a",
		context:     "#d8dee9",
		lineNo:      "#616e88",
		addedNo:     "#a3be8c",
		deletedNo:   "#bf616a",
		oldLineFG:   "#e5c7c9",
		oldLineBG:   "#4a2d31",
		newLineFG:   "#c9dfbc",
		newLineBG:   "#2e3d2c",
		sep:         "#4c566a",
		err:         "#bf616a",
		warn:        "#ebcb8b",
		overlay:     "#88c0d0",
		modalBG:     "#2e3440",
		recent:      "#ebcb8b",
		branch:      "#81a1c1",
		addedBG:     "#2e3d2c",
		deletedBG:   "#4a2d31",
	},
	{
		name:        "gruvbox",
		chroma:      "gruvbox",
		border:      "#504945",
		focused:     "#83a598",
		selectedBG:  "#3c3836",
		dir:         "#83a598",
		modified:    "#fabd2f",
		added:       "#b8bb26",
		deleted:     "#fb4934",
		renamed:     "#d3869b",
		addedLine:   "#b8bb26",
		deletedLine: "#fb4934",
		context:     "#ebdbb2",
		lineNo:      "#928374",
		addedNo:     "#b8bb26",
		deletedNo:   "#fb4934",
		oldLineFG:   "#f2b8b5",
		oldLineBG:   "#4a2020",
		newLineFG:   "#d5e8a8",
		newLineBG:   "#2f401f",
		sep:         "#504945",
		err:         "#fb4934",
		warn:        "#fabd2f",
		overlay:     "#83a598",
		modalBG:     "#282828",
		recent:      "#fe8019",
		branch:      "#d3869b",
		addedBG:     "#2f401f",
		deletedBG:   "#4a2020",
	},
	{
		name:        "solarized",
		chroma:      "solarized-dark",
		border:      "#586e75",
		focused:     "#268bd2",
		selectedBG:  "#073642",
		dir:         "#2aa198",
		modified:    "#b58900",
		added:       "#859900",
		deleted:     "#dc322f",
		renamed:     "#6c71c4",
		addedLine:   "#859900",
		deletedLine: "#dc322f",
		context:     "#93a1a1",
		lineNo:      "#586e75",
		addedNo:     "#859900",
		deletedNo:   "#dc322f",
		oldLineFG:   "#f2b8b5",
		oldLineBG:   "#3b2324",
		newLineFG:   "#d5e8a8",
		newLineBG:   "#26371b",
		sep:         "#586e75",
		err:         "#dc322f",
		warn:        "#b58900",
		overlay:     "#268bd2",
		modalBG:     "#002b36",
		recent:      "#cb4b16",
		branch:      "#6c71c4",
		addedBG:     "#26371b",
		deletedBG:   "#3b2324",
	},
}

func themeNames() []string {
	names := make([]string, 0, len(themeList))
	for _, t := range themeList {
		names = append(names, t.name)
	}
	return names
}

func themeByName(name string) theme {
	for _, t := range themeList {
		if t.name == name {
			return t
		}
	}
	return themeList[0]
}

func themeIndex(name string) int {
	for i, t := range themeList {
		if t.name == name {
			return i
		}
	}
	return 0
}

// bgANSI converts a #rrggbb color to a 24-bit background escape. Named
// terminal colors cannot be used for the diff backgrounds, so unknown values
// fall back to transparent.
func bgANSI(color string) string {
	color = strings.TrimPrefix(color, "#")
	if len(color) != 6 {
		return ""
	}
	r, errR := strconv.ParseInt(color[0:2], 16, 32)
	g, errG := strconv.ParseInt(color[2:4], 16, 32)
	b, errB := strconv.ParseInt(color[4:6], 16, 32)
	if errR != nil || errG != nil || errB != nil {
		return ""
	}
	return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r, g, b)
}

func color(c string) lipgloss.Color { return lipgloss.Color(c) }
