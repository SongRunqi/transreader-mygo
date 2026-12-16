package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"transreader-go/modules/desktop"
)

// guideSeq numbers the guides, so the log tells them apart.
var guideSeq atomic.Int64

// permissionGuide is the panel that walks the user through granting a
// permission: it opens the page of System Settings that lists the app, and
// shows the app itself to drag into that list.
type permissionGuide struct {
	win        *mygo.Window
	id         int64
	perm       desktop.Permission
	sys        desktop.System
	title      string
	detail     string
	granted    bool
	forced     bool // shown for testing: does not close itself
	arrowRight bool
	dragging   bool
	checked    bool // the user asked us to check, and it was not granted
	closing    bool
	opacity    float64
	shownAt    time.Time

	icon   *ui.Bitmap
	drag   transfer.Data
	closed chan struct{}
}

// showPermissionGuide brings up the guide for a permission, and opens the page
// of System Settings that grants it.
func (a *app) showPermissionGuide(perm desktop.Permission) {
	a.showPermissionGuideForced(perm, false)
}

// showPermissionGuideForced opens the guide even when the permission is
// already granted, which is how the guide is tested and how support asks for
// it to be shown.
func (a *app) showPermissionGuideForced(perm desktop.Permission, force bool) {
	if a.desktop == nil {
		a.setStatus("原生模块不可用，无法打开权限引导")
		return
	}
	if a.desktop.Trusted(perm) && !force {
		a.setStatus("该权限已授予")
		return
	}

	g := &permissionGuide{
		id:      guideSeq.Add(1),
		perm:    perm,
		sys:     a.desktop,
		forced:  force,
		opacity: 0,
		shownAt: time.Now(),
		closed:  make(chan struct{}),
	}
	switch perm {
	case desktop.Accessibility:
		g.title = "授予「辅助功能」权限"
		g.detail = "把下面的 TransReader 拖进系统设置的「辅助功能」列表，然后勾选它。"
	default:
		g.title = "授予「屏幕录制」权限"
		g.detail = "把下面的 TransReader 拖进系统设置的「屏幕录制」列表，然后勾选它。"
	}

	// The app bundle is what the user drags onto the list.
	if bundle := appBundlePath(); bundle != "" {
		if data, err := transfer.FileData(bundle); err == nil {
			g.drag = data
		}
		if png, err := mygo.Shell.FileIcon(bundle, 256); err == nil {
			if bitmap, err := ui.DecodeBitmap(png); err == nil {
				g.icon = bitmap
			}
		}
	}

	// Close a guide still open for the other permission.
	if a.guide != nil && a.guide.win != nil && !a.guide.win.IsDestroyed() {
		a.guide.win.Close()
	}
	a.guide = g

	const width, height = 380, 300
	x, y := a.anchorFor(width, height)
	g.win = mygo.NewWindow(mygo.WindowOptions{
		Title:             "授予权限",
		Width:             width,
		Height:            height,
		X:                 x,
		Y:                 y,
		Panel:             true,
		AlwaysOnTop:       true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		TitleBarStyle:     mygo.TitleBarHidden,
		HideWindowButtons: true,
		Transparent:       true,
		Content:           ui.View(g.view),
	})

	// The page of System Settings that lists apps for this permission.
	g.openSettingsPane()

	g.win.OnClose(func(e *mygo.CloseEvent) {
		a.mu.Lock()
		quitting := a.quitting
		a.mu.Unlock()
		if quitting {
			return
		}
		e.PreventDefault()
		g.dismiss()
	})

	// Keep the panel clear of System Settings, wherever the user puts it.
	go func() {
		placed := false
		for {
			time.Sleep(400 * time.Millisecond)
			if g.win == nil || g.win.IsDestroyed() || g.closing {
				return
			}
			x, y := a.anchorFor(width, height)
			b := g.win.Bounds()
			if x == b.X && y == b.Y {
				continue
			}
			if !placed {
				log.Printf("guide %d: moving to (%d,%d) to stay clear of System Settings", g.id, x, y)
				placed = true
			}
			g.win.Update(func() { g.arrowRight = x < g.win.Bounds().X })
			g.win.SetPosition(x, y)
			g.win.Invalidate()
		}
	}()

	// Fade the panel in, and let it fade out again when it closes.
	go func() {
		for i := 1; i <= 12; i++ {
			if g.win == nil || g.win.IsDestroyed() {
				return
			}
			g.opacity = float64(i) / 12
			g.win.SetOpacity(g.opacity)
			time.Sleep(16 * time.Millisecond)
		}
		if force {
			// Shown for testing or support: leave it open until closed.
			return
		}
		for range time.Tick(400 * time.Millisecond) {
			if g.win == nil || g.win.IsDestroyed() {
				return
			}
			if a.desktop.Trusted(g.perm) {
				g.win.Update(func() { g.granted = true })
				g.win.Invalidate()
				if g.perm == desktop.Accessibility {
					a.setStatus("辅助功能权限已开启，划词与写作辅助可用")
				} else {
					a.setStatus("屏幕录制权限已开启，截图翻译可用")
				}
				time.Sleep(1400 * time.Millisecond)
				g.dismiss()
				return
			}
			g.win.Invalidate()
		}
	}()
}

// dismiss fades the panel out and closes it.
func (g *permissionGuide) dismiss() {
	if g.closing {
		return
	}
	log.Printf("guide %d: dismissing", g.id)
	g.closing = true
	go func() {
		for i := 11; i >= 0; i-- {
			if g.win == nil || g.win.IsDestroyed() {
				return
			}
			g.win.SetOpacity(float64(i) / 12)
			time.Sleep(16 * time.Millisecond)
		}
		if g.win != nil && !g.win.IsDestroyed() {
			g.win.Destroy()
		}
	}()
}

// anchorFor places the panel beside the window of System Settings, clear of
// it: the panel floats above every window, and would swallow the drop if it
// covered the list the user drags into.
func (a *app) anchorFor(width, height int) (int, int) {
	area := mygo.Screen.PrimaryDisplay().WorkArea
	fallbackX, fallbackY := guideFallbackX(width), guideFallbackY()
	if a.desktop == nil {
		return fallbackX, fallbackY
	}
	settings, err := a.desktop.FindApp("com.apple.systempreferences")
	if err != nil {
		return fallbackX, fallbackY
	}
	bounds, err := a.desktop.WindowBounds(settings.PID)
	if err != nil || bounds.Width < 200 || bounds.Height < 150 {
		return fallbackX, fallbackY
	}

	gap := 18
	winX, winY := int(bounds.X), int(bounds.Y)
	winW, winH := int(bounds.Width), int(bounds.Height)

	clampY := func(y int) int {
		if min := area.Y + 24; y < min {
			y = min
		}
		if max := area.Y + area.Height - height - 24; y > max {
			y = max
		}
		return y
	}
	// Overlap is what breaks the drop: keep the panel wholly outside the
	// window of System Settings.
	clear := func(x, y int) bool {
		return x+width <= winX || x >= winX+winW || y+height <= winY || y >= winY+winH
	}
	fits := func(x, y int) bool {
		return x >= area.X+8 && x+width <= area.X+area.Width-8 &&
			y >= area.Y+8 && y+height <= area.Y+area.Height-8
	}

	candidates := [][2]int{
		{winX - width - gap, clampY(winY)},  // left
		{winX + winW + gap, clampY(winY)},   // right
		{winX, clampY(winY + winH + gap)},   // below
		{winX, clampY(winY - height - gap)}, // above
		{fallbackX, fallbackY},              // top right
		{area.X + 24, area.Y + 24},          // top left
	}
	for _, c := range candidates {
		if fits(c[0], c[1]) && clear(c[0], c[1]) {
			return c[0], c[1]
		}
	}
	return fallbackX, fallbackY
}

// guideFallbackX and guideFallbackY are where the panel sits when System
// Settings cannot be found.
func guideFallbackX(width int) int {
	area := mygo.Screen.PrimaryDisplay().WorkArea
	return area.X + area.Width - width - 24
}

func guideFallbackY() int { return mygo.Screen.PrimaryDisplay().WorkArea.Y + 24 }

// appBundlePath is the .app the running app is in, or "" when it runs as a
// bare binary.
func appBundlePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := exe
	for i := 0; i < 4; i++ {
		dir = filepath.Dir(dir)
		if filepath.Ext(dir) == ".app" {
			return dir
		}
	}
	return ""
}

// view draws the guide.
func (g *permissionGuide) view(c *ui.Context) {
	pal := paletteFor(c.Theme().Dark)

	// The card, rounded and shadowed, on a transparent panel.
	card := ui.Column(c).Fill().Padding(20).Gap(0).Radius(16).
		Background(pal.bg).Border(1, pal.border).
		Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.22))

	card.Children(func() {
		// Header, which drags the panel.
		ui.Row(c).Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Text(c, g.title).FontSize(14).FontWeight(600).TextColor(pal.text).Grow(1)
			closeButton := ui.Row(c).Size(22, 22).Center().Radius(11).Background(pal.text.Alpha(0.06))
			closeButton.Children(func() {
				ui.Icon(c, iconChevronRight).FontSize(11).TextColor(pal.muted).Rotate(45)
			})
			closeButton.Tooltip("关闭").Cursor(ui.CursorPointer)
			if closeButton.Clicked() {
				g.dismiss()
			}
		})

		ui.Text(c, g.detail).FontSize(12).LineHeight(1.5).TextColor(pal.muted).
			Margin(10, 0, 0, 0)

		// The app to drag, and what it means.
		ui.Row(c).Gap(14).AlignItems(ui.Center).Margin(18, 0, 0, 0).Children(func() {
			g.dragTile(c, pal)
			ui.Column(c).Gap(4).Grow(1).Children(func() {
				if g.checked && !g.granted {
					ui.Text(c, "仍未检测到授权").FontSize(12).FontWeight(600).TextColor(pal.orange)
					ui.Text(c, "确认列表里 TransReader 的开关是打开的").FontSize(11).TextColor(pal.muted)
					return
				}
				if g.granted {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "已授权").FontSize(13).FontWeight(600).TextColor(pal.roleV)
					})
					ui.Text(c, "窗口即将关闭").FontSize(11).TextColor(pal.muted)
					return
				}
				ui.Text(c, "拖住图标不放").FontSize(12).TextColor(pal.text)
				ui.Text(c, "移到系统设置的列表里松手").FontSize(11).TextColor(pal.muted)
			})
		})

		// The arrow that points from the icon toward the list, nudging the way
		// the user has to drag.
		ui.Row(c).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Margin(14, 0, 0, 0).
			Children(func() {
				if !g.granted {
					g.arrow(c, pal)
				}
				ui.Text(c, "或者手动添加后再勾选").FontSize(11).TextColor(pal.muted)
			})

		ui.Spacer(c)

		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			if g.granted {
				return
			}
			if ui.Button(c, "打开设置").Clicked() {
				g.openSettingsPane()
			}
			if ui.PrimaryButton(c, "我已勾选").Clicked() {
				g.checkNow()
			}
			if g.checked && !g.granted {
				if ui.Button(c, "重启应用").Clicked() {
					restartApp()
				}
			}
		})
	})
}

// openSettingsPane opens the page of System Settings that lists apps for this
// permission.
func (g *permissionGuide) openSettingsPane() {
	url := "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
	if g.perm == desktop.ScreenRecording {
		url = "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"
	}
	_ = mygo.Shell.OpenExternal(url)
}

// checkNow asks the app for the permission at once, and shows whether it took
// effect: macOS keeps the answer a process got at launch, so a permission
// granted while the app runs may need a restart.
func (g *permissionGuide) checkNow() {
	if g.win == nil || g.win.IsDestroyed() {
		return
	}
	granted := g.sys != nil && g.sys.Trusted(g.perm)
	log.Printf("guide %d: manual check, trusted=%v", g.id, granted)
	g.win.Update(func() {
		g.granted = granted
		g.checked = !granted
	})
	g.win.Invalidate()
}

// arrow draws a chevron that nudges toward the System Settings window, once
// per second, so the eye follows where the icon has to go.
func (g *permissionGuide) arrow(c *ui.Context, pal palette) {
	const period = 1100 * time.Millisecond
	holder := ui.Row(c).Size(40, 24).Center()
	nudge := holder.Loop("nudge", period, ui.EaseInOut)
	shove := 14 * nudge
	if !g.arrowRight {
		shove = -shove
	}
	holder.Translate(shove, 0)
	holder.Children(func() {
		icon := iconChevronRight
		rotation := float32(0)
		if !g.arrowRight {
			rotation = 180
		}
		ui.Icon(c, icon).FontSize(18).TextColor(pal.primary.Alpha(0.65)).
			Rotate(rotation).Opacity(0.4 + 0.6*nudge)
	})
}

// dragTile is the app icon the user drags into System Settings. It lifts as
// the pointer comes over it, dims while it is dragged, and pulses while the
// app waits for the permission.
func (g *permissionGuide) dragTile(c *ui.Context, pal palette) {
	tile := ui.Box(c).Size(84, 84).Center().Radius(20)
	lift := tile.AnimateTo("lift", 0, ui.Smooth)
	if tile.Hovered() {
		lift = tile.AnimateTo("lift", 1, ui.Smooth)
	}
	// A halo that breathes while the permission is missing.
	pulse := tile.Loop("pulse", 1600*time.Millisecond, ui.EaseInOut)
	tile.Margin(0, 0, -lift*3, 0)
	tile.Background(pal.tertiary)
	tile.Border(1, pal.border)
	tile.Shadow(0, 4+lift*10, 10+lift*18, 0, ui.RGBA(44, 42, 37, float32(0.10+float64(lift)*0.10)))

	tile.Children(func() {
		if g.granted {
			ui.Box(c).Absolute().Fill().Radius(20).Background(pal.roleV.Alpha(0.10)).PassThrough()
			scale := growIn(c, tile)
			ui.Icon(c, iconCheck).FontSize(36).TextColor(pal.roleV).Scale(scale, scale)
		} else if g.icon != nil {
			img := ui.Image(c, g.icon).Size(64, 64).PassThrough()
			if tile.Dragging() {
				img.Opacity(0.35)
			}
			// The halo: a ring that grows and fades, over and over. It lets the
			// pointer through, so a press reaches the icon and starts a drag.
			ui.Box(c).Absolute().Fill().Radius(20).PassThrough().
				Border(2, pal.primary.Alpha(float32(0.35*(1-pulse)))).
				Scale(1+0.08*pulse, 1+0.08*pulse)
		}
	})

	if len(g.drag.Items()) > 0 && !g.granted {
		tile.DragData(g.drag)
	} else if !g.granted {
		log.Printf("guide %d: no drag data (bundle=%q)", g.id, appBundlePath())
	}
	tile.Cursor(ui.CursorGrab)
	if dragging := tile.Dragging(); dragging != g.dragging {
		g.dragging = dragging
		log.Printf("guide %d: dragging=%v", g.id, dragging)
		if dragging {
			tile.Cursor(ui.CursorGrabbing)
		}
	}
	tile.Tooltip("拖到系统设置的列表里")
}

// growIn scales an element in the first moments after the permission is
// granted.
func growIn(c *ui.Context, tile ui.Element) float32 {
	return tile.AnimateTo("granted", 1, ui.Snappy)
}

// restartApp relaunches the app, which macOS may need to apply a permission
// granted while it runs.
func restartApp() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if onWindows {
		if err := exec.Command(exe).Start(); err == nil {
			mygo.App.Exit(0)
		}
		return
	}
	if bundle := appBundlePath(); bundle != "" {
		// Launch the bundle again once this process is gone.
		cmd := exec.Command("sh", "-c", "sleep 1; open -n "+shellQuote(bundle))
		if err := cmd.Start(); err == nil {
			mygo.App.Exit(0)
			return
		}
	}
	_ = exec.Command("open", "-n", exe).Start()
	mygo.App.Exit(0)
}

// shellQuote quotes a path for a shell command line.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
