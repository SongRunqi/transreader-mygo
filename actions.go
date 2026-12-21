package main

import (
	_ "embed"
	"os"
	"path/filepath"
	"time"

	"transreader-go/modules/desktop"
)

//go:embed resources/tray.png
var trayPNG []byte

func trayIconBytes() []byte { return trayPNG }

// tempPNG is a path in the system's temporary folder to capture into.
func tempPNG(prefix string) string {
	name := prefix + "-" + time.Now().Format("150405.000") + ".png"
	return filepath.Join(os.TempDir(), name)
}

// desktopAccessibility is the permission the writing assist and the selection
// monitor need.
const desktopAccessibility = desktop.Accessibility

// installPopClip copies the bundled PopClip extension into the user's
// extensions folder, where PopClip picks it up.
func (a *app) installPopClip() {
	home, err := os.UserHomeDir()
	if err != nil {
		a.setStatus("找不到用户目录")
		return
	}
	source, err := extensionPath("popclip/TransReader.popclipext")
	if err != nil {
		// Running from a build without the resources: use the folder beside
		// the executable, then the project's own resources.
		source = filepath.Join("resources", "popclip", "TransReader.popclipext")
	}
	target := filepath.Join(home, "Library", "Application Support", "PopClip", "Extensions", "TransReader.popclipext")
	if err := copyDir(source, target); err != nil {
		a.setStatus("安装失败：" + err.Error())
		return
	}
	// PopClip shows its own bar over a selection: with the monitor on as
	// well, two bars would come up for one selection.
	if a.cfg.MonitorEnabled {
		a.cfg.MonitorEnabled = false
		_ = a.cfg.Save()
		a.applyMonitorState()
		a.announce("PopClip 扩展已安装，重启 PopClip 后生效。划词监控已关闭，免得和 PopClip 同时出现；需要时可在设置里打开")
		return
	}
	a.announce("PopClip 扩展已安装，重启 PopClip 后生效")
}

// extensionPath finds a resource beside the app's executable.
func extensionPath(rel string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	for _, candidate := range []string{
		filepath.Join(dir, "..", "Resources", rel),
		filepath.Join(dir, rel),
	} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", os.ErrNotExist
}

// copyDir copies a directory tree.
func copyDir(from, to string) error {
	return filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		mode := info.Mode()
		return os.WriteFile(dest, data, mode)
	})
}
