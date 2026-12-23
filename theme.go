package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// palette holds the colors of the "Native Scholar" theme the web UI used:
// warm paper tones with muted, ink-inspired role colors.
type palette struct {
	bg, text, muted, tertiary, secondaryBtn, border ui.Color
	primary, accentLight, orange, orangeBorder      ui.Color
	roleS, roleV, roleO, roleA, roleD, roleC        ui.Color
	roleAp, roleCj, tense                           ui.Color
	star                                            ui.Color
	shadow                                          ui.Color
	hoverRow, selectionBorder                       ui.Color
}

func paletteFor(dark bool) palette {
	if dark {
		return palette{
			bg:           ui.Hex("#1C1B19"),
			text:         ui.Hex("#E5E3DD"),
			muted:        ui.Hex("#908D85"),
			tertiary:     ui.Hex("#262522"),
			secondaryBtn: ui.Hex("#2F2D2A"),
			border:       ui.Hex("#3A3835"),
			primary:      ui.Hex("#6BA3BD"),
			accentLight:  ui.Hex("#1F2D35"),
			orange:       ui.Hex("#D9A876"),
			orangeBorder: ui.Hex("#C27D4A"),
			roleS:        ui.Hex("#7B9FCC"),
			roleV:        ui.Hex("#82B885"),
			roleO:        ui.Hex("#D9A876"),
			roleA:        ui.Hex("#B196D0"),
			roleD:        ui.Hex("#74B5B7"),
			roleC:        ui.Hex("#D4899A"),
			roleAp:       ui.Hex("#D0B86A"),
			roleCj:       ui.Hex("#9A9890"),
			tense:        ui.Hex("#74B5B7"),
			star:         ui.Hex("#E8B84B"),
			shadow:       ui.RGBA(0, 0, 0, 0.15),
			hoverRow:     ui.RGBA(255, 255, 255, 0.04),
		}
	}
	return palette{
		bg:           ui.Hex("#FAF9F7"),
		text:         ui.Hex("#2C2A25"),
		muted:        ui.Hex("#87847C"),
		tertiary:     ui.Hex("#F3F2EF"),
		secondaryBtn: ui.Hex("#EEEDEA"),
		border:       ui.Hex("#E5E3DD"),
		primary:      ui.Hex("#3B6B8A"),
		accentLight:  ui.Hex("#E8F0F5"),
		orange:       ui.Hex("#B86E3A"),
		orangeBorder: ui.Hex("#D4915A"),
		roleS:        ui.Hex("#4A6FA5"),
		roleV:        ui.Hex("#5B8A5E"),
		roleO:        ui.Hex("#C27D4A"),
		roleA:        ui.Hex("#8B6BAE"),
		roleD:        ui.Hex("#4A8B8D"),
		roleC:        ui.Hex("#B35A6E"),
		roleAp:       ui.Hex("#A6873A"),
		roleCj:       ui.Hex("#7A7872"),
		tense:        ui.Hex("#4A8B8D"),
		star:         ui.Hex("#DDA324"),
		shadow:       ui.RGBA(44, 42, 37, 0.04),
		hoverRow:     ui.RGBA(0, 0, 0, 0.04),
	}
}

// roleColor maps a Chinese role name to its ink color, in the same order the
// web UI checked them: the more specific parts of a sentence first.
func (p palette) roleColor(role string) (ui.Color, bool) {
	if role == "" {
		return p.muted, false
	}
	for _, m := range []struct {
		key string
		col ui.Color
	}{
		{"主语", p.roleS},
		{"谓语", p.roleV},
		{"表语", p.roleV},
		// 宾语补足语 is a complement, not an object: it comes first.
		{"补足语", p.roleC},
		{"补语", p.roleC},
		{"宾语", p.roleO},
		{"状语", p.roleA},
		{"定语", p.roleD},
		{"同位语", p.roleAp},
		{"连词", p.roleCj},
		{"引导词", p.roleCj},
		{"并列", p.roleCj},
	} {
		if strings.Contains(role, m.key) {
			return m.col, true
		}
	}
	return p.muted, false
}

// withAlpha returns c blended with alpha, for role tags' tinted backgrounds.
func withAlpha(c ui.Color, a float32) ui.Color { return c.Alpha(a) }

// fontSerif is the family list the web UI used for the English sentence.
const fontSerif = `"Iowan Old Style", Georgia, serif`

// fontSans matches the web UI's body font stack; Windows, which has none
// of the Apple fonts, falls through to Segoe UI and Microsoft YaHei.
const fontSans = `-apple-system, BlinkMacSystemFont, "SF Pro Text", "Helvetica Neue", "PingFang SC", "Segoe UI", "Microsoft YaHei UI", sans-serif`
