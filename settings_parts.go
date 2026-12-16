package main

import (
	"hash/fnv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The settings page's building blocks: cards of rows, a segmented control
// whose pill slides, keycaps, and the rows of its lists.

// card groups rows on a raised surface, with a line between them.
func (s *setCtx) card(fn func()) {
	ui.Column(s.c).Radius(10).Background(s.pal.tertiary).Border(1, s.pal.border).
		Dividers(1, s.pal.border).Clip().Children(fn)
}

// group is the small title over a card.
func (s *setCtx) group(title string) {
	ui.Text(s.c, title).FontSize(11.5).FontWeight(600).TextColor(s.pal.muted).
		PaddingStart(4).MarginY(-8)
}

// row is a setting: its name and a line about it on the left, its control
// on the right. A row the search matches is tinted.
func (s *setCtx) row(label, desc string, control func()) {
	c, pal := s.c, s.pal
	r := ui.Row(c).AlignItems(ui.Center).Gap(16).Padding(10, 14).MinHeight(48)
	if s.hit(label) {
		r.Background(pal.primary.Alpha(0.08))
	}
	r.Children(func() {
		ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
			ui.Text(c, label).FontSize(13).TextColor(pal.text)
			if desc != "" {
				ui.Text(c, desc).FontSize(11.5).TextColor(pal.muted)
			}
		})
		ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(control)
	})
}

// reveal shows fn's rows while show is true, unfolding them as they come
// and folding them as they go.
func (s *setCtx) reveal(key string, show bool, fn func()) {
	if !show {
		return
	}
	col := ui.Column(s.c.Key(key)).Gap(18)
	col.Transition(ui.ElementTransition{
		Duration: 260 * time.Millisecond,
		Ease:     ui.EaseInOut,
		Enter:    &ui.Motion{Opacity: 0, Collapse: true},
		Exit:     &ui.Motion{Opacity: 0, Collapse: true},
	})
	col.Children(fn)
}

// iconButton is a small borderless button showing icon, named tip.
func (s *setCtx) iconButton(icon *ui.SVG, tip string) bool {
	c, pal := s.c, s.pal
	b := ui.ButtonBase(c).Size(26, 26).Center().Radius(6).Cursor(ui.CursorPointer).
		Label(tip).Tooltip(tip)
	bg := ui.Color{}
	if b.Pressed() {
		bg = pal.border
	} else if b.Hovered() {
		bg = pal.secondaryBtn
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	b.Children(func() { ui.Icon(c, icon).FontSize(14).TextColor(pal.muted) })
	return b.Clicked()
}

// addButton is the quiet "+ …" button under a list.
func (s *setCtx) addButton(label string) ui.Element {
	c, pal := s.c, s.pal
	b := ui.ButtonBase(c).Gap(6).Padding(6, 8).Radius(6).AlignSelf(ui.Start).
		Cursor(ui.CursorPointer).Label(label)
	if b.Hovered() {
		b.Background(pal.primary.Alpha(0.08))
	}
	b.Children(func() {
		ui.Icon(c, lineIconPlus).FontSize(13).TextColor(pal.primary)
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(pal.primary)
	})
	return b
}

// listRow is an entry of a list: its icon and text, and a button removing
// it that shows as the pointer comes over the row. It slides in when added
// and folds away when removed. It reports a press of the button.
func (s *setCtx) listRow(text string, icon func(), removeLabel string) bool {
	c, pal := s.c, s.pal
	removed := false
	r := ui.Row(c.Key("item-"+text)).AlignItems(ui.Center).Gap(10).Padding(5, 6).Radius(7).MinHeight(34)
	r.Transition(ui.ElementTransition{
		Duration:     220 * time.Millisecond,
		ExitDuration: 180 * time.Millisecond,
		Enter:        &ui.Motion{Opacity: 0, X: -8},
		Exit:         &ui.Motion{Opacity: 0, Collapse: true},
		Position:     true,
	})
	hover := r.Hovered() || r.FocusWithin()
	if hover {
		r.Background(pal.hoverRow)
		if pal.hoverRow.A == 0 {
			r.Background(pal.secondaryBtn.Alpha(0.6))
		}
	}
	shown := float32(0)
	if hover {
		shown = 1
	}
	shown = r.AnimateTo("remove", shown, ui.Animation{Duration: 120 * time.Millisecond})
	r.Children(func() {
		icon()
		ui.Text(c, text).FontSize(12.5).TextColor(pal.text).Grow(1).Shrink(1).SingleLine()
		ui.Box(c).Opacity(0.25 + 0.75*shown).Children(func() {
			removed = s.iconButton(lineIconX, removeLabel)
		})
	})
	return removed
}

// pickRow is an entry of a picker's list, with a muted line under it when
// note is set. It reports a click.
func (s *setCtx) pickRow(text string, icon func(), note string) bool {
	c, pal := s.c, s.pal
	b := ui.ButtonBase(c).Gap(10).Padding(6, 8).Radius(6).Justify(ui.Start).
		Cursor(ui.CursorPointer).Label(text)
	if b.Hovered() || b.Focused() {
		b.Background(pal.primary.Alpha(0.10))
	}
	b.Children(func() {
		icon()
		ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
			ui.Text(c, text).FontSize(12.5).TextColor(pal.text).SingleLine()
			if note != "" {
				ui.Text(c, note).FontSize(11).TextColor(pal.muted).SingleLine()
			}
		})
	})
	return b.Clicked()
}

// appAvatar is a rounded tile with the app's first letter, in a color its
// name picks, as the system has no icons to lend for a name typed by hand.
func appAvatar(c *ui.Context, pal palette, name string) {
	colors := []ui.Color{pal.roleS, pal.roleV, pal.roleO, pal.roleA, pal.roleD, pal.roleC}
	h := fnv.New32a()
	h.Write([]byte(name))
	color := colors[int(h.Sum32())%len(colors)]
	letter := "?"
	if r := []rune(strings.TrimSpace(name)); len(r) > 0 {
		letter = strings.ToUpper(string(r[0]))
	}
	ui.Box(c).Size(22, 22).Radius(6).Center().Background(color.Alpha(0.16)).Children(func() {
		ui.Text(c, letter).FontSize(11.5).FontWeight(600).TextColor(color)
	})
}

// pillSegmented is a segmented control whose chosen segment sits on a pill
// that slides to the next choice.
func pillSegmented(c *ui.Context, pal palette, sel *int, width float32, labels ...string) ui.Element {
	parts := ui.SegmentedBase(c, sel, len(labels))
	track := parts.Track
	track.Padding(2).Radius(8).Background(pal.secondaryBtn).Border(1, pal.border)
	pos := track.AnimateTo("pill", float32(*sel), ui.Animation{Duration: 260 * time.Millisecond, Ease: ui.EaseOut})
	n := float32(len(labels))
	pill, shadow := pal.bg, pal.shadow
	track.Draw(func(p *ui.Painter, r ui.Rect) {
		const inset = 3 // the border and the padding
		w := (r.W - 2*inset) / n
		box := ui.Rect{X: r.X + inset + pos*w, Y: r.Y + inset, W: w, H: r.H - 2*inset}
		p.Shadow(box, 6, 0, 1, 3, 0, shadow)
		p.Fill(box, pill, 6)
	})
	track.Children(func() {
		for i, label := range labels {
			seg := parts.Segment(i)
			seg.Padding(5, 10).Center().Radius(6).Cursor(ui.CursorPointer)
			color := pal.muted
			if i == *sel {
				color = pal.text
			} else if seg.Hovered() {
				color = pal.text.Alpha(0.8)
			}
			color = seg.AnimateColor("color", color, ui.Animation{Duration: 160 * time.Millisecond})
			seg.Children(func() {
				ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(color).SingleLine()
			})
		}
	})
	track.FillEqually().Width(width)
	return track
}

// keycaps shows a shortcut as one cap per key. The caps pop in one after
// another when the shortcut changes.
func keycaps(c *ui.Context, pal palette, accel string) {
	caps := shortcutCaps(accel)
	if len(caps) == 0 {
		ui.Text(c, "未设置").FontSize(12).TextColor(pal.muted)
		return
	}
	ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
		for i, k := range caps {
			cap := ui.Box(c.Key(accel+"#"+k)).MinWidth(20).Height(20).Padding(0, 5).Center().Radius(5).
				Background(pal.bg).Border(1, pal.border).Shadow(0, 1, 0, 0, pal.border)
			cap.Transition(ui.ElementTransition{
				Animation: &ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut,
					Delay: time.Duration(i) * 30 * time.Millisecond},
				Enter: &ui.Motion{Opacity: 0, Scale: 0.6, Y: 3},
			})
			cap.Children(func() {
				ui.Text(c, k).FontSize(11.5).FontWeight(500).TextColor(pal.text)
			})
		}
	})
}
