package nativeshell

import (
	"image/color"
	"maps"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/skins"

	"github.com/Andrea-Cavallo/adOmnia/internal/themes"
)

// DefaultThemeID is the adOmnia default: the graphite dark palette.
const DefaultThemeID = "builtin-dark"

// graphite is the default dark palette. The web app applies it on top of
// builtin-dark in frontend/src/styles/graphitePalette.css; keep the two aligned.
var graphite = map[string]string{
	"surface-0": "#191919",
	"surface-1": "#1d1d1d",
	"surface-2": "#262729",
	"surface-3": "#303134",
	"surface-4": "#3a3b3e",
	"border-1":  "#343436",
	"border-2":  "#48484b",
	"border-3":  "#5a5a5e",
	"text-1":    "#efefed",
	"text-2":    "#d3d3d2",
	"text-3":    "#aaa9aa",
	"text-4":    "#959598",
	"success":   "#74df9f",
}

// Theme returns the FluidUI theme for an adOmnia theme id: builtin-dark
// (graphite), builtin-anthracite or builtin-light. Unknown ids get graphite.
// Colours come from internal/themes, the same tokens the web app paints with.
func Theme(id string) fluidui.Theme {
	tokens, dark := tokensFor(id)
	family, _ := skins.Lookup(skins.Borealis)
	base := family.Light
	if dark {
		base = family.Dark
	}
	return applyTokens(base, tokens)
}

// Skin is the widget skin the shell draws with.
func Skin() fluidui.Skin {
	family, _ := skins.Lookup(skins.Borealis)
	return family.Skin
}

func tokensFor(id string) (map[string]string, bool) {
	builtin := builtinTheme(id)
	if builtin == nil {
		builtin = builtinTheme(DefaultThemeID)
	}
	if builtin == nil {
		return graphite, true
	}
	tokens := maps.Clone(builtin.Colors)
	if tokens == nil {
		tokens = map[string]string{}
	}
	if builtin.ID == DefaultThemeID {
		maps.Copy(tokens, graphite)
	}
	return tokens, isDarkSurface(tokens["surface-0"])
}

// darkLuminance is the background brightness (0-255) below which a theme is dark.
const darkLuminance = 128

// isDarkSurface reads the mode from the background itself: the built-in themes
// do not all declare one, and a user theme may declare it wrong.
func isDarkSurface(hex string) bool {
	c, ok := parseHex(hex)
	if !ok {
		return true
	}
	luma := (299*int(c.R) + 587*int(c.G) + 114*int(c.B)) / 1000
	return luma < darkLuminance
}

func builtinTheme(id string) *themes.Theme {
	for _, theme := range (&themes.ThemeManager{}).GetBuiltinThemes() {
		if theme.ID == id {
			return &theme
		}
	}
	return nil
}

// applyTokens paints the adOmnia tokens over a FluidUI theme. Tokens that are
// not plain hex (oklch status colours) keep the skin's own value.
func applyTokens(theme fluidui.Theme, tokens map[string]string) fluidui.Theme {
	set := func(target *color.NRGBA, keys ...string) {
		for _, key := range keys {
			if c, ok := parseHex(tokens[key]); ok {
				*target = c
				return
			}
		}
	}
	set(&theme.Background, "surface-0")
	set(&theme.Foreground, "text-1")
	set(&theme.Card, "surface-1")
	set(&theme.CardForeground, "text-1")
	set(&theme.Popover, "surface-2")
	set(&theme.PopoverForeground, "text-1")
	set(&theme.Primary, "accent")
	set(&theme.PrimaryForeground, "on-accent", "surface-0")
	set(&theme.Secondary, "surface-2")
	set(&theme.SecondaryForeground, "text-2")
	set(&theme.Muted, "surface-2")
	set(&theme.MutedForeground, "text-3")
	set(&theme.Accent, "surface-3")
	set(&theme.AccentForeground, "text-1")
	set(&theme.Destructive, "error")
	set(&theme.Border, "border-1")
	set(&theme.Input, "border-2")
	set(&theme.Ring, "border-3")
	set(&theme.Sidebar, "surface-1")
	set(&theme.SidebarForeground, "text-2")
	set(&theme.SidebarAccent, "surface-3")
	set(&theme.SidebarAccentForeground, "text-1")
	set(&theme.SidebarBorder, "border-1")
	set(&theme.SidebarPrimary, "accent")
	set(&theme.SidebarPrimaryForeground, "on-accent", "surface-0")
	set(&theme.SidebarRing, "border-3")
	return theme
}

// parseHex reads #RRGGBB; anything else is not a colour this mapping uses.
func parseHex(value string) (color.NRGBA, bool) {
	value = strings.TrimSpace(value)
	if len(value) != 7 || value[0] != '#' {
		return color.NRGBA{}, false
	}
	rgb, err := strconv.ParseUint(value[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	return color.NRGBA{R: uint8(rgb >> 16), G: uint8(rgb >> 8), B: uint8(rgb), A: 0xff}, true
}
