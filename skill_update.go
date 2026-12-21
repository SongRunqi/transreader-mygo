package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"transreader-go/internal/apperr"
	"transreader-go/internal/config"
)

type skillCheckResult struct {
	InstalledVersion string   `json:"installedVersion"`
	InstalledSource  string   `json:"installedSource,omitempty"`
	BundledVersion   string   `json:"bundledVersion"`
	LatestVersion    string   `json:"latestVersion"`
	MinAppVersion    string   `json:"minAppVersion,omitempty"`
	Requires         []string `json:"requires,omitempty"`
	Missing          []string `json:"missing,omitempty"`
	Compatible       bool     `json:"compatible"`
	UpdateAvailable  bool     `json:"updateAvailable"`
	Pinned           string   `json:"pinned,omitempty"`
	CheckOnly        bool     `json:"checkOnly,omitempty"`
}

type skillUpdateOptions struct {
	Force         bool
	AllowUnsigned bool
	Copy          bool
	Channel       string
}

type skillUpdateResult struct {
	Updated     bool     `json:"updated"`
	FromVersion string   `json:"fromVersion,omitempty"`
	ToVersion   string   `json:"toVersion,omitempty"`
	Path        string   `json:"path"`
	Backup      string   `json:"backup,omitempty"`
	Missing     []string `json:"missing,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

func installedGlobalSkill() (skillManifest, bool) {
	m, err := readSkillManifest(globalSkillDir())
	if err != nil {
		return skillManifest{}, false
	}
	return *m, true
}

// checkSkillUpdate fetches the release manifest and compares it with what is
// installed. It only reads and caches; nothing is written to the skill.
func checkSkillUpdate(ctx context.Context, allowUnsigned bool) (skillCheckResult, error) {
	var out skillCheckResult
	m, _, err := fetchSkillRelease(ctx, skillManifestURL(), allowUnsigned)
	if err != nil {
		return out, err
	}
	out.BundledVersion = embeddedSkillVersion()
	out.LatestVersion = m.Version
	out.MinAppVersion = m.MinAppVersion
	out.Requires = m.Requires
	out.Missing = missingCapabilities(m.Requires)
	out.Compatible = len(out.Missing) == 0 &&
		(m.MinAppVersion == "" || compareVersions(appVersion(), m.MinAppVersion) >= 0)
	if installed, ok := installedGlobalSkill(); ok {
		out.InstalledVersion = installed.Version
		out.InstalledSource = installed.Source
		if out.InstalledSource == "" {
			out.InstalledSource = "unknown"
		}
	}
	out.UpdateAvailable = out.InstalledVersion == "" ||
		compareVersions(m.Version, out.InstalledVersion) > 0

	state := loadSkillState()
	out.Pinned = state.PinnedVersion
	state.LastCheck = time.Now().Format(time.RFC3339)
	state.LatestVersion = m.Version
	state.LatestCompatible = out.Compatible
	if optsChannel := state.Channel; optsChannel == "" {
		state.Channel = "stable"
	}
	if err := saveSkillState(state); err != nil {
		return out, apperr.WithHint("io", "写入 skill 状态失败："+err.Error(), "")
	}
	return out, nil
}

// applySkillUpdate checks compatibility, downloads the archive, verifies it
// and swaps the installed skill while keeping the old version for rollback.
func applySkillUpdate(ctx context.Context, opts skillUpdateOptions) (skillUpdateResult, error) {
	var out skillUpdateResult
	m, _, err := fetchSkillRelease(ctx, skillManifestURL(), opts.AllowUnsigned)
	if err != nil {
		return out, err
	}
	out.ToVersion = m.Version
	out.Path = globalSkillDir()

	state := loadSkillState()
	if opts.Channel != "" {
		state.Channel = opts.Channel
		_ = saveSkillState(state)
	}
	if state.PinnedVersion != "" && state.PinnedVersion != m.Version && !opts.Force {
		return out, apperr.WithHint("skill_pinned",
			fmt.Sprintf("skill 固定在 %s，最新是 %s", state.PinnedVersion, m.Version),
			"transreader skill unpin 后再更新，或加 --force")
	}

	if err := skillCompatibility(m); err != nil && !opts.Force {
		return out, err
	} else if err != nil {
		out.Warnings = append(out.Warnings, err.Error())
	}

	installed, ok := installedGlobalSkill()
	if ok {
		out.FromVersion = installed.Version
		if compareVersions(installed.Version, m.Version) == 0 && manifestMatches(globalSkillDir(), &installed) {
			out.Updated = false
			out.ToVersion = installed.Version
			return out, nil
		}
		if compareVersions(installed.Version, m.Version) > 0 && !opts.Force {
			return out, apperr.WithHint("skill_exists",
				fmt.Sprintf("已安装更新的 skill %s，远端是 %s", installed.Version, m.Version),
				"确实要降级就加 --force")
		}
	}

	data, err := downloadSkillArchive(ctx, m)
	if err != nil {
		return out, err
	}
	tree, err := os.MkdirTemp(config.Dir(), "skill-extract-")
	if err != nil {
		return out, apperr.WithHint("io", "创建临时目录失败："+err.Error(), "")
	}
	defer os.RemoveAll(tree)
	if err := extractSkillArchive(data, tree); err != nil {
		return out, err
	}
	if err := verifySkillFiles(tree, m.Files); err != nil {
		return out, err
	}
	from, backup, err := installSkillRelease(m, tree, time.Now())
	if err != nil {
		return out, apperr.WithHint("io", "安装 skill 失败："+err.Error(), "")
	}
	out.Updated = true
	out.FromVersion = from
	if out.FromVersion == "" {
		out.FromVersion = installed.Version
	}
	out.Backup = backup
	// A forced incompatible install is still recorded as incompatible, so
	// status and doctor keep saying so.
	state = loadSkillState()
	state.LatestCompatible = skillCompatibility(m) == nil
	_ = saveSkillState(state)
	// Links need no work; copies would otherwise stay on the old version.
	if err := refreshSkillCopies(); err != nil {
		out.Warnings = append(out.Warnings, "更新了主目录，但复制到 Agent 的副本失败："+err.Error())
	}
	return out, nil
}

func pinSkill(version string) (skillState, error) {
	version = trimVersion(version)
	if compareVersions(version, "0") <= 0 {
		return skillState{}, apperr.WithHint("usage", "版本号不合法："+version, "例如 transreader skill pin 1.4.0")
	}
	state := loadSkillState()
	state.PinnedVersion = version
	if err := saveSkillState(state); err != nil {
		return state, apperr.WithHint("io", "保存失败："+err.Error(), "")
	}
	return state, nil
}

func unpinSkill() (skillState, error) {
	state := loadSkillState()
	state.PinnedVersion = ""
	if err := saveSkillState(state); err != nil {
		return state, apperr.WithHint("io", "保存失败："+err.Error(), "")
	}
	return state, nil
}

func trimVersion(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	return v
}
