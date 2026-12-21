package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"transreader-go/internal/apperr"
)

// The skill is embedded so the installed app carries it: no separate download
// and no network on install.
//
//go:embed all:resources/skills/transreader-coach
var skillFS embed.FS

const (
	skillName         = "transreader-coach"
	skillSourceRoot   = "resources/skills/transreader-coach"
	skillManifestFile = ".transreader-manifest.json"
)

type skillManifest struct {
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Source      string            `json:"source,omitempty"` // bundled | remote | local
	InstalledAt time.Time         `json:"installedAt"`
	Files       map[string]string `json:"files"`
}

type skillTarget struct {
	Name string
	Dir  string
}

type skillInstallOptions struct {
	Targets        []string // auto, all, agents, claude-code, ...
	Project        bool
	Copy           bool
	Force          bool
	AllowDowngrade bool
}

type skillInstallResult struct {
	Version   string   `json:"version"`
	Source    string   `json:"source"`
	Canonical string   `json:"canonical"`
	Paths     []string `json:"paths"`
	Linked    []string `json:"linked"`
}

// embeddedSkillVersion reads the VERSION file that ships with the skill.
func embeddedSkillVersion() string {
	data, err := skillFS.ReadFile(skillSourceRoot + "/VERSION")
	if err != nil {
		return "0"
	}
	return strings.TrimSpace(string(data))
}

// skillFiles lists the embedded files relative to the skill root.
func skillFiles() ([]string, error) {
	var files []string
	err := fs.WalkDir(skillFS, skillSourceRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(skillSourceRoot, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(files)
	return files, err
}

// globalSkillTargets is the layout the skills CLI and the agents use.
func globalSkillTargets() []skillTarget {
	home, _ := os.UserHomeDir()
	join := func(parts ...string) string {
		return filepath.Join(append([]string{home}, parts...)...)
	}
	return []skillTarget{
		{Name: "agents", Dir: join(".agents", "skills")},
		{Name: "claude-code", Dir: join(".claude", "skills")},
		{Name: "codex", Dir: join(".codex", "skills")},
		{Name: "cursor", Dir: join(".cursor", "skills")},
		{Name: "gemini-cli", Dir: join(".gemini", "skills")},
		{Name: "opencode", Dir: join(".config", "opencode", "skills")},
		{Name: "windsurf", Dir: join(".codeium", "windsurf", "skills")},
	}
}

func projectSkillTargets() []skillTarget {
	return []skillTarget{
		{Name: "agents", Dir: filepath.Join(".agents", "skills")},
		{Name: "claude-code", Dir: filepath.Join(".claude", "skills")},
	}
}

// resolveSkillTargets picks the canonical directory and the agent directories
// to link into.
func resolveSkillTargets(opts skillInstallOptions) (canonical string, links []skillTarget, err error) {
	global := globalSkillTargets()
	project := projectSkillTargets()
	all := project
	if !opts.Project {
		all = global
	}
	byName := map[string]skillTarget{}
	for _, t := range all {
		byName[t.Name] = t
	}
	names := opts.Targets
	if len(names) == 0 {
		names = []string{"auto"}
	}
	if len(names) == 1 && names[0] == "auto" {
		// The canonical copy, plus the agents already present on this machine.
		chosen := []string{"agents"}
		for _, t := range all {
			if t.Name == "agents" {
				continue
			}
			if _, statErr := os.Stat(filepath.Dir(t.Dir)); statErr == nil {
				chosen = append(chosen, t.Name)
			}
		}
		names = chosen
	} else if len(names) == 1 && names[0] == "all" {
		names = nil
		for _, t := range all {
			names = append(names, t.Name)
		}
	}
	if len(names) == 0 {
		return "", nil, apperr.WithHint("usage", "没有可安装的 skill 目录", "")
	}
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		t, ok := byName[name]
		if !ok {
			return "", nil, apperr.WithHint("usage", "未知的 skill 目标："+name, "可用：auto, all, agents, claude-code, codex, cursor, gemini-cli, opencode, windsurf")
		}
		if name == "agents" {
			canonical = filepath.Join(t.Dir, skillName)
			continue
		}
		links = append(links, t)
	}
	if canonical == "" {
		// A caller that named only an agent directory still needs a canonical
		// copy to link to, so use the universal one.
		for _, t := range all {
			if t.Name == "agents" {
				canonical = filepath.Join(t.Dir, skillName)
				break
			}
		}
	}
	if canonical == "" {
		return "", nil, apperr.WithHint("usage", "至少需要一个 agents 目标来放 skill 文件", "")
	}
	return canonical, links, nil
}

// installSkill writes the embedded skill to the canonical directory and links
// it into the agent directories.
func installSkill(opts skillInstallOptions) (skillInstallResult, error) {
	result := skillInstallResult{Paths: []string{}, Linked: []string{}}
	canonical, links, err := resolveSkillTargets(opts)
	if err != nil {
		return result, err
	}
	version := embeddedSkillVersion()
	result.Version = version
	result.Source = "bundled"
	result.Canonical = canonical
	result.Paths = append(result.Paths, canonical)

	existing, _ := readSkillManifest(canonical)
	if _, statErr := os.Stat(canonical); statErr == nil {
		if existing == nil && !opts.Force {
			return result, apperr.WithHint("skill_exists", "目录已存在但不是 TransReader 安装的："+canonical,
				"用 --force 覆盖，或先移走该目录")
		}
		if existing != nil && existing.Version != version && !opts.Force {
			downgrade := opts.AllowDowngrade && compareVersions(existing.Version, version) > 0
			if !downgrade {
				if compareVersions(existing.Version, version) > 0 {
					return result, apperr.WithHint("skill_exists",
						fmt.Sprintf("已安装更新的 skill %s，不会用内置的 %s 覆盖", existing.Version, version),
						"确实要降级就加 --allow-downgrade")
				}
				return result, apperr.WithHint("skill_exists",
					fmt.Sprintf("已安装 %s，自带的是 %s", existing.Version, version),
					"用 transreader skill install --force 升级")
			}
		}
	}
	installed := existing != nil && existing.Version == version && !opts.Force
	if installed && !manifestMatches(canonical, existing) {
		return result, apperr.WithHint("skill_exists", "skill 文件被修改过："+canonical,
			"用 --force 覆盖，或先备份改动")
	}
	if !installed {
		if err := writeSkillFiles(canonical, version, "bundled"); err != nil {
			return result, apperr.WithHint("io", "写入 skill 失败："+err.Error(), "")
		}
	}

	for _, link := range links {
		target := filepath.Join(link.Dir, skillName)
		if err := os.MkdirAll(link.Dir, 0o755); err != nil {
			return result, apperr.WithHint("io", "创建目录失败："+err.Error(), "")
		}
		_, statErr := os.Lstat(target)
		switch {
		case statErr == nil:
			if sameFile(target, canonical) {
				result.Paths = append(result.Paths, target)
				continue
			}
			// A copied install (Windows, or --copy) has its own manifest rather
			// than a link to the canonical directory.
			if m, err := readSkillManifest(target); err == nil && m.Version == version && manifestMatches(target, m) {
				result.Paths = append(result.Paths, target)
				continue
			}
			if !opts.Force {
				return result, apperr.WithHint("skill_exists", "已有同名 skill："+target,
					"用 --force 替换")
			}
			if err := os.RemoveAll(target); err != nil {
				return result, apperr.WithHint("io", "替换 skill 失败："+err.Error(), "")
			}
		case !errors.Is(statErr, os.ErrNotExist):
			return result, apperr.WithHint("io", "检查目录失败："+statErr.Error(), "")
		}
		if opts.Copy || runtime.GOOS == "windows" {
			if err := copySkillDir(canonical, target); err != nil {
				return result, apperr.WithHint("io", "复制 skill 失败："+err.Error(), "")
			}
		} else {
			if err := os.Symlink(canonical, target); err != nil {
				return result, apperr.WithHint("io", "创建链接失败："+err.Error(), "")
			}
			result.Linked = append(result.Linked, target)
		}
		result.Paths = append(result.Paths, target)
	}
	return result, nil
}

// writeSkillFiles writes every embedded file and its manifest.
func writeSkillFiles(dir, version, source string) error {
	files, err := skillFiles()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	hashes := map[string]string{}
	for _, rel := range files {
		data, err := skillFS.ReadFile(skillSourceRoot + "/" + rel)
		if err != nil {
			return err
		}
		dest := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return err
		}
		hashes[rel] = hashBytes(data)
	}
	manifest := skillManifest{Name: skillName, Version: version, Source: source, InstalledAt: time.Now(), Files: hashes}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, skillManifestFile), data, 0o644)
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func readSkillManifest(dir string) (*skillManifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, skillManifestFile))
	if err != nil {
		return nil, err
	}
	var m skillManifest
	if json.Unmarshal(data, &m) != nil {
		return nil, err
	}
	return &m, nil
}

// skillInstallStatus reports where the skill is installed and whether its
// files still match the manifest.
type skillInstallStatus struct {
	Installed        bool     `json:"installed"`
	Version          string   `json:"version,omitempty"`
	Source           string   `json:"source,omitempty"`
	EmbeddedVersion  string   `json:"embeddedVersion"`
	Pinned           string   `json:"pinned,omitempty"`
	LatestVersion    string   `json:"latestVersion,omitempty"`
	LatestCompatible bool     `json:"latestCompatible,omitempty"`
	UpdateAvailable  bool     `json:"updateAvailable"`
	Paths            []string `json:"paths"`
	Modified         []string `json:"modified,omitempty"`
}

func skillStatus() skillInstallStatus {
	status := skillInstallStatus{EmbeddedVersion: embeddedSkillVersion(), Paths: []string{}}
	state := loadSkillState()
	status.Pinned = state.PinnedVersion
	status.LatestVersion = state.LatestVersion
	candidates := []string{}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".agents", "skills", skillName))
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, ".agents", "skills", skillName))
	}
	seen := map[string]bool{}
	for _, dir := range candidates {
		if seen[dir] {
			continue
		}
		seen[dir] = true
		manifest, err := readSkillManifest(dir)
		if err != nil {
			continue
		}
		status.Installed = true
		status.Version = manifest.Version
		status.Source = manifest.Source
		if status.Source == "" {
			status.Source = "unknown"
		}
		status.LatestCompatible = state.LatestCompatible
		status.UpdateAvailable = compareVersions(state.LatestVersion, manifest.Version) > 0
		if !status.UpdateAvailable && compareVersions(status.EmbeddedVersion, manifest.Version) > 0 {
			status.LatestVersion = status.EmbeddedVersion
			status.UpdateAvailable = true
		}
		status.Paths = append(status.Paths, dir)
		for rel, want := range manifest.Files {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
			if err != nil || hashBytes(data) != want {
				status.Modified = append(status.Modified, filepath.Join(dir, filepath.FromSlash(rel)))
			}
		}
	}
	sort.Strings(status.Modified)
	return status
}

// manifestMatches reports whether every file the manifest lists still has the
// recorded hash.
func manifestMatches(dir string, m *skillManifest) bool {
	for rel, want := range m.Files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil || hashBytes(data) != want {
			return false
		}
	}
	return true
}

func sameFile(a, b string) bool {
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		return false
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		return false
	}
	return ra == rb
}

func copySkillDir(from, to string) error {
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
		return os.WriteFile(dest, data, 0o644)
	})
}

// uninstallSkill removes the links and the canonical copy, refusing to delete
// files the user edited unless forced.
func uninstallSkill(force bool) ([]string, error) {
	var removed []string
	targets := append(globalSkillTargets(), projectSkillTargets()...)
	canonicals := []string{}
	for _, t := range targets {
		dir := filepath.Join(t.Dir, skillName)
		if _, err := os.Lstat(dir); err != nil {
			continue
		}
		if strings.HasSuffix(t.Dir, filepath.Join(".agents", "skills")) {
			canonicals = append(canonicals, dir)
		}
	}
	for _, canonical := range canonicals {
		manifest, _ := readSkillManifest(canonical)
		if manifest == nil && !force {
			return removed, apperr.WithHint("usage", "这个目录不是 TransReader 安装的 skill："+canonical,
				"确认要删就加 --force")
		}
		if manifest != nil && !force {
			for rel, want := range manifest.Files {
				data, err := os.ReadFile(filepath.Join(canonical, filepath.FromSlash(rel)))
				if err != nil || hashBytes(data) != want {
					return removed, apperr.WithHint("usage", "skill 文件被修改过，未删除："+canonical,
						"确认要删就加 --force")
				}
			}
		}
		for _, t := range targets {
			link := filepath.Join(t.Dir, skillName)
			remove := sameFile(link, canonical)
			if !remove && manifest != nil {
				if m, err := readSkillManifest(link); err == nil && m.Version == manifest.Version {
					remove = true
				}
			}
			if remove {
				if err := os.RemoveAll(link); err == nil {
					removed = append(removed, link)
				}
			}
		}
		if err := os.RemoveAll(canonical); err != nil {
			return removed, apperr.WithHint("io", "删除失败："+err.Error(), "")
		}
		removed = append(removed, canonical)
	}
	if len(removed) == 0 {
		return nil, apperr.WithHint("not_found", "没有安装 transreader-coach skill", "")
	}
	return removed, nil
}

func readSkillFile(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		rel = "SKILL.md"
	}
	rel = filepath.ToSlash(filepath.Clean(rel))
	if strings.HasPrefix(rel, "..") {
		return "", apperr.WithHint("usage", "路径不合法", "")
	}
	data, err := skillFS.ReadFile(skillSourceRoot + "/" + rel)
	if err != nil {
		return "", apperr.WithHint("not_found", "skill 里没有这个文件："+rel, "")
	}
	return string(data), nil
}
