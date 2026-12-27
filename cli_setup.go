package main

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"transreader-go/internal/apperr"
	"transreader-go/internal/config"
)

type setupOptions struct {
	BinDir string
	Skill  string // auto, none, all
	Force  bool
}

type setupResult struct {
	Executable string              `json:"executable"`
	Link       string              `json:"link"`
	InPath     bool                `json:"inPath"`
	Skill      *skillInstallResult `json:"skill,omitempty"`
}

// cmdSetup installs the command line entry and the skill, which is what a
// person runs once after installing the app.
func cmdSetup(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("setup")
	binDir := fs.String("bin-dir", "", "where to create the transreader link (default ~/.local/bin)")
	skillMode := fs.String("skill", "auto", "auto, none, or all")
	force := fs.Bool("force", false, "replace an existing command or skill")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(*skillMode))
	if mode != "auto" && mode != "none" && mode != "all" {
		return nil, nil, apperr.WithHint("usage", "--skill 只能是 auto、none 或 all", "")
	}
	dir := *binDir
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, nil, apperr.New("config", "找不到用户目录")
		}
		dir = filepath.Join(home, ".local", "bin")
	}
	dir = expandHome(dir)
	result, err := setupTool(setupOptions{BinDir: dir, Skill: mode, Force: *force})
	if err != nil {
		return nil, nil, err
	}
	var warnings []string
	if !result.InPath {
		warnings = append(warnings, dir+" 不在 PATH 里；"+pathHint(dir))
	}
	if temporaryBuild(result.Executable) {
		warnings = append(warnings, "当前可执行文件在临时目录里（go run）；用安装后的 .app 运行 setup 才会得到长期入口")
	}
	return result, warnings, nil
}

func setupTool(opts setupOptions) (setupResult, error) {
	var result setupResult
	exe, err := os.Executable()
	if err != nil {
		return result, apperr.WithHint("io", "找不到当前可执行文件："+err.Error(), "")
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	result.Executable = exe
	link, err := installShim(opts.BinDir, exe, opts.Force)
	if err != nil {
		return result, err
	}
	result.Link = link
	result.InPath = dirInPath(opts.BinDir)
	if opts.Skill != "none" {
		targets := []string{"auto"}
		if opts.Skill == "all" {
			targets = []string{"all"}
		}
		installed, err := installSkill(skillInstallOptions{Targets: targets, Force: opts.Force})
		if err != nil {
			return result, err
		}
		result.Skill = &installed
	}
	return result, nil
}

// installShim links the current executable into binDir, or copies it on
// Windows where symlinks need special permission. A copy goes stale when the
// app updates, so on Windows an older copy of this app is replaced without
// --force; any other program of that name still needs it.
func installShim(binDir, exe string, force bool) (string, error) {
	dest := filepath.Join(expandHome(binDir), "transreader")
	if runtime.GOOS == "windows" {
		dest += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", apperr.WithHint("io", "创建目录失败："+err.Error(), "")
	}
	if _, err := os.Lstat(dest); err == nil {
		if sameProgram(dest, exe) {
			return dest, nil
		}
		ours := runtime.GOOS == "windows" && ourProgram(dest)
		if !force && !ours {
			return "", apperr.WithHint("skill_exists", "已存在同名命令："+dest,
				"用 --force 替换，或换 --bin-dir")
		}
		if runtime.GOOS != "windows" {
			if err := os.Remove(dest); err != nil {
				return "", apperr.WithHint("io", "替换命令失败："+err.Error(), "")
			}
		}
	}
	if runtime.GOOS == "windows" {
		if err := replaceCopy(exe, dest); err != nil {
			return "", apperr.WithHint("io", "写命令失败："+err.Error(), "")
		}
		return dest, nil
	}
	if err := os.Symlink(exe, dest); err != nil {
		return "", apperr.WithHint("io", "创建链接失败："+err.Error(), "")
	}
	return dest, nil
}

// replaceCopy puts a copy of exe at dest, in place of what is there. It
// writes beside dest first and swaps the two, so that a dest that is
// running, as the skill may be running the command, is moved aside rather
// than written over: Windows lets a running program be renamed, not
// changed. The old copy is removed once nothing runs it, at the next swap.
func replaceCopy(exe, dest string) error {
	data, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	tmp := dest + ".new"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	old := dest + ".old"
	_ = os.Remove(old)
	if _, err := os.Lstat(dest); err == nil {
		if err := os.Rename(dest, old); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Rename(old, dest)
		return err
	}
	_ = os.Remove(old) // fails while the old copy still runs: left for next time
	return nil
}

// ourProgram reports whether the program at path is a build of this app,
// by the module its build info names, whatever its version.
func ourProgram(path string) bool {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return false
	}
	return info.Main.Path == ownModule()
}

// ownModule is the module this program was built from.
func ownModule() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Path != "" {
		return info.Main.Path
	}
	return "transreader-go"
}

// refreshCommandLine brings an installed copy of the command line tool up to
// this version of the app, on Windows where it is a copy: after an update the
// copy would still be the old app. Only a copy that is there already and is
// this app is replaced, in the default place and wherever the PATH finds
// transreader; nothing is installed that was not. A build from go run is
// left out, as it is not the installed app.
func refreshCommandLine() {
	if runtime.GOOS != "windows" {
		return
	}
	exe, err := os.Executable()
	if err != nil || temporaryBuild(exe) {
		return
	}
	var paths []string
	if home, err := os.UserHomeDir(); err == nil {
		paths = append(paths, filepath.Join(home, ".local", "bin", "transreader.exe"))
	}
	if found, err := exec.LookPath("transreader"); err == nil {
		paths = append(paths, found)
	}
	done := map[string]bool{}
	for _, p := range paths {
		key := strings.ToLower(filepath.Clean(p))
		if done[key] {
			continue
		}
		done[key] = true
		if !strings.EqualFold(filepath.Ext(p), ".exe") || !fileExists(p) || sameProgram(p, exe) || !ourProgram(p) {
			continue
		}
		if err := replaceCopy(exe, p); err != nil {
			log.Printf("命令行工具更新失败：%s：%v", p, err)
			continue
		}
		log.Printf("命令行工具已更新到当前版本：%s", p)
	}
}

// temporaryBuild reports whether exe is a build go run left in a temporary
// directory, not an installed app.
func temporaryBuild(exe string) bool {
	return strings.Contains(exe, "go-build") || strings.Contains(exe, os.TempDir())
}

func expandHome(path string) string {
	path = strings.TrimSpace(path)
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

func dirInPath(dir string) bool {
	want := filepath.Clean(expandHome(dir))
	if abs, err := filepath.Abs(want); err == nil {
		want = abs
	}
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if p == "" {
			continue
		}
		got := filepath.Clean(expandHome(p))
		if abs, err := filepath.Abs(got); err == nil {
			got = abs
		}
		if samePath(got, want) {
			return true
		}
	}
	return false
}

// installCommandLine is the menu bar entry: install the link and the skill,
// then say what happened in the status line.
// askInstallCommandLine opens the confirmation the menu and the settings
// button use. Installation only starts when the person clicks 安装: nothing
// writes to the home directory on its own.
func (a *app) askInstallCommandLine() {
	a.mu.Lock()
	a.installOpen = true
	a.mu.Unlock()
	a.focusWindow()
	a.refresh()
}

// installDialog draws the confirmation over whatever tab is showing.
func (a *app) installDialog(c *ui.Context) {
	a.mu.Lock()
	open := a.installOpen
	busy := a.installBusy
	a.mu.Unlock()
	if !open || busy {
		return
	}
	message := "会在 ~/.local/bin 创建 transreader 命令，并把 transreader-coach 安装到 " +
		"~/.agents/skills。已存在的 Claude Code、Codex 等目录会建立链接。\n\n" +
		"只在你点「安装」后执行，不会在后台自动安装。" + cliUpdateNote
	choice := ui.AlertDialog(c, &open, "安装命令行工具与 Skill", message, "取消", "安装")
	a.mu.Lock()
	a.installOpen = open
	a.mu.Unlock()
	if choice == 1 {
		a.startInstall()
	}
}

// startInstall runs the install in the background and reports the result in
// the settings section.
func (a *app) startInstall() {
	a.mu.Lock()
	if a.installBusy {
		a.mu.Unlock()
		return
	}
	a.installBusy = true
	a.installMsg = "正在安装…"
	a.installOpen = false
	a.mu.Unlock()
	a.refresh()

	go func() {
		home, err := os.UserHomeDir()
		if err != nil {
			a.finishInstall("安装失败：找不到用户目录")
			return
		}
		result, err := setupTool(setupOptions{
			BinDir: filepath.Join(home, ".local", "bin"),
			Skill:  "auto",
		})
		if err != nil {
			a.finishInstall("安装失败：" + err.Error())
			return
		}
		msg := "已安装：" + result.Link
		if result.Skill != nil {
			msg += fmt.Sprintf("；skill %s，链接 %d 个 Agent", result.Skill.Version, len(result.Skill.Linked))
		}
		if !result.InPath {
			msg += "；" + filepath.Dir(result.Link) + " 不在 PATH，" + pathHint(filepath.Dir(result.Link))
		}
		a.mu.Lock()
		a.installBusy = false
		a.installMsg = msg
		a.tab = tabSettings
		a.mu.Unlock()
		a.setStatus("命令行与 Skill 已安装")
		a.refresh()
	}()
}

func (a *app) finishInstall(msg string) {
	a.mu.Lock()
	a.installBusy = false
	a.installMsg = msg
	a.tab = tabSettings
	a.mu.Unlock()
	a.setStatus(msg)
	a.refresh()
}

// cmdDoctor reports what the CLI and the skill can do here. It never fails on
// a missing key or an empty history: those are answers, not errors.
func cmdDoctor(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("doctor")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	cfg := config.Load()
	exe, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	var warnings []string
	cliInfo := map[string]any{"inPath": false, "executable": exe}
	if found, err := exec.LookPath("transreader"); err == nil {
		cliInfo["command"] = found
		cliInfo["inPath"] = sameProgram(found, exe)
	}
	data := map[string]any{
		"version":             appVersion(),
		"configPath":          config.Path(),
		"configExists":        fileExists(config.Path()),
		"provider":            cfg.ProviderName(),
		"model":               cfg.Model(),
		"apiKeyPresent":       cfg.APIKey() != "",
		"apiFormat":           cfg.APIFormat(),
		"baseURL":             cfg.BaseURL(),
		"engine":              cfg.Engine,
		"translateOnlyEngine": cfg.TranslateOnlyEngine,
		"tts":                 cfg.TTS,
		"deeplKeys":           len(cfg.DeepLKeys),
		"dbPath":              filepath.Join(config.Dir(), "translations.db"),
		"writingReview":       cfg.WritingReviewEnabled,
		"cli":                 cliInfo,
	}
	if !cfg.WritingReviewEnabled {
		warnings = append(warnings, "写作纠错记录未开启，语法诊断会少一类证据")
	}
	switch {
	case cfg.AnyDeepL() && len(cfg.DeepLKeys) == 0:
		warnings = append(warnings, "翻译引擎是 DeepL，但还没有 DeepL API Key")
	case cfg.Engine != config.EngineAI && cfg.APIKey() == "":
		warnings = append(warnings, "未配置 AI 服务商的 API Key："+config.EngineName(cfg.Engine)+"只给译文，没有语法分析")
	case cfg.APIKey() == "":
		warnings = append(warnings, "未配置 API Key：可以读历史、讲解、出题，但不能新翻译")
	}
	if found, err := exec.LookPath("transreader"); err == nil {
		if resolved, err := filepath.EvalSymlinks(found); err == nil && !sameProgram(resolved, exe) {
			warnings = append(warnings, "PATH 里的 transreader 指向另一个可执行文件："+resolved)
		}
	} else {
		warnings = append(warnings, "transreader 不在 PATH 里：在"+trayMenuName+"「安装命令行工具与 Skill…」里安装")
	}

	store, err := openHistory()
	if err != nil {
		data["dbWritable"] = false
		data["dbError"] = err.Error()
		warnings = append(warnings, "历史库打不开："+err.Error())
	} else {
		counts, writable := store.doctorCounts()
		_ = store.close()
		data["dbWritable"] = writable
		data["counts"] = counts
		if !writable {
			warnings = append(warnings, "历史库当前不可写：可能被另一个进程锁住")
		}
		if counts["sentences"] < 10 {
			warnings = append(warnings, "历史句子少于 10 条：先翻译几段真实材料，再让 Agent 诊断")
		}
	}

	status := skillStatus()
	data["skill"] = status
	if !status.Installed {
		warnings = append(warnings, "还没有安装 skill：运行 transreader skill install")
	} else if status.Version != status.EmbeddedVersion {
		warnings = append(warnings, fmt.Sprintf("skill 版本 %s 与自带的 %s 不一致：运行 skill install --force", status.Version, status.EmbeddedVersion))
	} else if len(status.Modified) > 0 {
		warnings = append(warnings, "skill 文件被修改过："+strings.Join(status.Modified, ", "))
	}
	if status.UpdateAvailable && status.LatestVersion != "" {
		if !status.LatestCompatible && status.LatestVersion != status.EmbeddedVersion {
			warnings = append(warnings, "skill "+status.LatestVersion+" 与当前 App 不兼容，未更新")
		} else if status.LatestVersion == status.EmbeddedVersion {
			warnings = append(warnings, "App 内置了更新的 skill "+status.LatestVersion+"：运行 transreader skill install --force")
		} else {
			warnings = append(warnings, "skill 有可用更新 "+status.LatestVersion+"：运行 transreader skill update")
		}
	}
	return data, warnings, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// doctorCounts reads the sizes the doctor reports, and proves the database is
// writable with a harmless meta write.
func (h *history) doctorCounts() (map[string]int, bool) {
	counts := map[string]int{}
	h.mu.Lock()
	defer h.mu.Unlock()
	var translations, words, sessions, quizzes, sentences int
	_ = h.db.QueryRow(`SELECT COUNT(*) FROM translations`).Scan(&translations)
	_ = h.db.QueryRow(`SELECT COUNT(*) FROM word_lookups`).Scan(&words)
	_ = h.db.QueryRow(`SELECT COUNT(*) FROM study_sessions`).Scan(&sessions)
	_ = h.db.QueryRow(`SELECT COUNT(*) FROM quizzes`).Scan(&quizzes)
	counts["translations"], counts["wordLookups"] = translations, words
	counts["studySessions"], counts["quizzes"] = sessions, quizzes
	rows, err := h.db.Query(`SELECT sentences FROM translations`)
	if err == nil {
		for rows.Next() {
			var raw string
			if rows.Scan(&raw) == nil {
				var list []Sentence
				if json.Unmarshal([]byte(raw), &list) == nil {
					sentences += len(list)
				}
			}
		}
		rows.Close()
	}
	counts["sentences"] = sentences
	_, writeErr := h.db.Exec(`INSERT INTO meta (key, value) VALUES ('doctor_ping', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, time.Now().Format(time.RFC3339))
	return counts, writeErr == nil
}

// checkSkillUpdates asks the release manifest whether a newer skill exists.
// It is manual, like installation; nothing is replaced.
func (a *app) checkSkillUpdates() {
	a.focusWindow()
	a.mu.Lock()
	if a.installBusy {
		a.mu.Unlock()
		return
	}
	a.installBusy = true
	a.installMsg = "正在检查 Skill 更新…"
	a.mu.Unlock()
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		res, err := checkSkillUpdate(ctx, false)
		if err != nil {
			a.finishInstall("检查 Skill 更新失败：" + err.Error())
			return
		}
		var msg string
		switch {
		case !res.Compatible:
			msg = "Skill " + res.LatestVersion + " 与当前 App 不兼容"
			if len(res.Missing) > 0 {
				msg += "，缺少：" + strings.Join(res.Missing, ", ")
			}
		case res.UpdateAvailable:
			msg = "有 Skill 更新：" + emptyVersion(res.InstalledVersion, "未安装") + " → " + res.LatestVersion
		default:
			msg = "Skill 已是最新：" + res.InstalledVersion
		}
		a.finishSkillMessage(msg)
	}()
}

// updateSkillNow applies the latest compatible skill release.
func (a *app) updateSkillNow() {
	a.focusWindow()
	a.mu.Lock()
	if a.installBusy {
		a.mu.Unlock()
		return
	}
	a.installBusy = true
	a.installMsg = "正在更新 Skill…"
	a.mu.Unlock()
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		res, err := applySkillUpdate(ctx, skillUpdateOptions{})
		if err != nil {
			a.finishSkillMessage("Skill 更新失败：" + err.Error())
			return
		}
		if !res.Updated {
			a.finishSkillMessage("Skill 已是最新：" + res.ToVersion)
			return
		}
		msg := "Skill 已更新到 " + res.ToVersion
		if res.Backup != "" {
			msg += "（可用 transreader skill rollback 回退）"
		}
		a.finishSkillMessage(msg)
	}()
}

func (a *app) finishSkillMessage(msg string) {
	a.mu.Lock()
	a.installBusy = false
	a.installMsg = msg
	a.tab = tabSettings
	a.mu.Unlock()
	a.setStatus(msg)
	a.refresh()
}

func emptyVersion(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
