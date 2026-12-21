package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"transreader-go/internal/apperr"
	"transreader-go/internal/config"
)

const (
	skillReleaseSchema = "transreader.skill/1"
	skillManifestMax   = 1 << 20
	skillArchiveMax    = 32 << 20
)

// skillReleaseFile is one file in a published skill.
type skillReleaseFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// skillReleaseManifest is the signed description of one skill release. Its
// signature lives beside it in <manifest>.sig, over the exact bytes of the
// manifest file, so no canonical JSON is needed.
type skillReleaseManifest struct {
	Schema        string              `json:"schema"`
	Name          string              `json:"name"`
	Version       string              `json:"version"`
	MinAppVersion string              `json:"minAppVersion"`
	Requires      []string            `json:"requires"`
	PublishedAt   string              `json:"publishedAt"`
	Archive       skillReleaseArchive `json:"archive"`
	Files         []skillReleaseFile  `json:"files"`
}

type skillReleaseArchive struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// skillState is the small local record the updater keeps: pin, cached check,
// and the previous version for rollback.
type skillState struct {
	PinnedVersion    string `json:"pinnedVersion,omitempty"`
	Channel          string `json:"channel,omitempty"`
	LastCheck        string `json:"lastCheck,omitempty"`
	LatestVersion    string `json:"latestVersion,omitempty"`
	LatestCompatible bool   `json:"latestCompatible,omitempty"`
	PreviousVersion  string `json:"previousVersion,omitempty"`
	PreviousPath     string `json:"previousPath,omitempty"`
}

func skillStatePath() string { return filepath.Join(config.Dir(), "skill-state.json") }

func loadSkillState() skillState {
	var s skillState
	data, err := os.ReadFile(skillStatePath())
	if err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func saveSkillState(s skillState) error {
	if err := os.MkdirAll(config.Dir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := skillStatePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, skillStatePath())
}

// compareVersions compares dotted versions. A prerelease sorts before the
// release, and extra numeric components break ties.
func compareVersions(a, b string) int {
	an, ap := splitVersion(a)
	bn, bp := splitVersion(b)
	for i := 0; i < len(an) || i < len(bn); i++ {
		var x, y int
		if i < len(an) {
			x = an[i]
		}
		if i < len(bn) {
			y = bn[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case ap == "" && bp == "":
		return 0
	case ap == "":
		return 1
	case bp == "":
		return -1
	case ap < bp:
		return -1
	case ap > bp:
		return 1
	default:
		return 0
	}
}

func splitVersion(v string) ([]int, string) {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	pre := ""
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		pre = v[i+1:]
		v = v[:i]
	}
	var nums []int
	for _, part := range strings.Split(v, ".") {
		n, _ := strconv.Atoi(part)
		nums = append(nums, n)
	}
	return nums, pre
}

// skillManifestURL is where skill check/update find the latest manifest. Same
// repository: a small branch named skill-latest holds just the manifest, so
// releases/latest stays the app's.
func skillManifestURL() string {
	if v := strings.TrimSpace(os.Getenv("TR_SKILL_MANIFEST_URL")); v != "" {
		return v
	}
	meta := appMetadata()
	if v := strings.TrimSpace(meta.SkillUpdates.ManifestURL); v != "" {
		return v
	}
	if repo := strings.TrimSpace(meta.Updates.GitHub); repo != "" {
		return "https://raw.githubusercontent.com/" + repo + "/skill-latest/skill-manifest.json"
	}
	return ""
}

func skillSignatureURL(manifestURL string) string { return manifestURL + ".sig" }

// skillPublicKey reads the key that signs skill manifests. It defaults to the
// app update key so the same CI secret can sign both; set skillUpdates.publicKey
// to separate them.
func skillPublicKey() (ed25519.PublicKey, error) {
	text := strings.TrimSpace(os.Getenv("TR_SKILL_PUBLIC_KEY"))
	if text == "" {
		meta := appMetadata()
		text = strings.TrimSpace(meta.SkillUpdates.PublicKey)
		if text == "" {
			text = strings.TrimSpace(meta.Updates.PublicKey)
		}
	}
	if text == "" {
		return nil, apperr.WithHint("config", "没有配置 skill 签名公钥",
			"在 mygo.json 的 skillUpdates.publicKey 或 updates.publicKey 里填写")
	}
	raw, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, apperr.New("config", "skill 公钥不是合法的 Ed25519 公钥")
	}
	return ed25519.PublicKey(raw), nil
}

func skillHTTPClient() *http.Client {
	cfg := config.Load()
	if client, err := newChatClient(cfg); err == nil && client.http != nil {
		return &http.Client{Transport: client.http.Transport, Timeout: 30 * time.Second}
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func fetchSkillBytes(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, apperr.New("network", "下载地址无效：%s", err)
	}
	req.Header.Set("User-Agent", "transreader/"+appVersion())
	resp, err := client.Do(req)
	if err != nil {
		return nil, apperr.WithHint("network", "下载失败："+err.Error(), "检查网络或代理设置")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, apperr.New("network", "下载返回 HTTP %d：%s", resp.StatusCode, url)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, apperr.New("network", "读取下载内容失败：%s", err)
	}
	if int64(len(data)) > limit {
		return nil, apperr.New("network", "下载内容超过 %d 字节", limit)
	}
	return data, nil
}

// fetchSkillRelease downloads and verifies a release manifest. With
// allowUnsigned, a missing signature is tolerated for local development.
func fetchSkillRelease(ctx context.Context, manifestURL string, allowUnsigned bool) (skillReleaseManifest, []byte, error) {
	var out skillReleaseManifest
	if strings.TrimSpace(manifestURL) == "" {
		return out, nil, apperr.WithHint("config", "没有配置 skill 更新地址",
			"在 mygo.json 的 skillUpdates.manifestURL 里填写")
	}
	client := skillHTTPClient()
	raw, err := fetchSkillBytes(ctx, client, manifestURL, skillManifestMax)
	if err != nil {
		return out, nil, err
	}
	if !allowUnsigned {
		pub, err := skillPublicKey()
		if err != nil {
			return out, nil, err
		}
		sigText, err := fetchSkillBytes(ctx, client, skillSignatureURL(manifestURL), 4096)
		if err != nil {
			return out, nil, apperr.WithHint("skill_signature", "没有下载到签名："+err.Error(),
				"确认发布时上传了 "+filepath.Base(manifestURL)+".sig")
		}
		sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigText)))
		if err != nil || len(sig) != ed25519.SignatureSize {
			return out, nil, apperr.New("skill_signature", "签名格式不对")
		}
		if !ed25519.Verify(pub, raw, sig) {
			return out, nil, apperr.WithHint("skill_signature", "skill manifest 签名校验失败",
				"可能下载被篡改，或发布密钥与 App 内置公钥不一致")
		}
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, nil, apperr.New("skill_invalid", "skill manifest 不是合法 JSON：%s", err)
	}
	if out.Schema != skillReleaseSchema {
		return out, nil, apperr.New("skill_invalid", "不支持的 manifest schema：%s", out.Schema)
	}
	if out.Name != skillName {
		return out, nil, apperr.New("skill_invalid", "manifest 的 name 是 %q，应为 %q", out.Name, skillName)
	}
	if compareVersions(out.Version, "0") <= 0 {
		return out, nil, apperr.New("skill_invalid", "manifest 缺少合法版本号")
	}
	if len(out.Files) == 0 {
		return out, nil, apperr.New("skill_invalid", "manifest 没有文件列表")
	}
	if !strings.HasPrefix(out.Archive.URL, "https://") && !strings.HasPrefix(out.Archive.URL, "http://") {
		return out, nil, apperr.New("skill_invalid", "archive.url 必须是 http(s) 地址")
	}
	return out, raw, nil
}

// skillCompatibility reports why a release cannot run here, or nil.
func skillCompatibility(m skillReleaseManifest) error {
	if m.MinAppVersion != "" && compareVersions(appVersion(), m.MinAppVersion) < 0 {
		return apperr.WithHint("skill_incompatible",
			fmt.Sprintf("skill %s 需要 App %s，当前是 %s", m.Version, m.MinAppVersion, appVersion()),
			"先升级 TransReader，或用 --force 忽略（不保证可用）")
	}
	if missing := missingCapabilities(m.Requires); len(missing) > 0 {
		return apperr.WithHint("skill_incompatible",
			fmt.Sprintf("skill %s 需要当前版本没有的 CLI 能力：%s", m.Version, strings.Join(missing, ", ")),
			"升级 TransReader，或等一个兼容的 skill 版本")
	}
	return nil
}

func downloadSkillArchive(ctx context.Context, m skillReleaseManifest) ([]byte, error) {
	client := skillHTTPClient()
	data, err := fetchSkillBytes(ctx, client, m.Archive.URL, skillArchiveMax)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if m.Archive.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(sum[:]), m.Archive.SHA256) {
		return nil, apperr.WithHint("skill_invalid", "skill 压缩包 sha256 校验失败",
			"不要重试，先检查发布是否被篡改")
	}
	return data, nil
}

// extractSkillArchive unpacks a release zip into dir, rejecting paths that
// escape it and any symlink.
func extractSkillArchive(data []byte, dir string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return apperr.New("skill_invalid", "skill 压缩包打不开：%s", err)
	}
	if len(zr.File) > 200 {
		return apperr.New("skill_invalid", "skill 压缩包文件过多")
	}
	var total int64
	for _, f := range zr.File {
		name := path.Clean(filepath.ToSlash(f.Name))
		if name == "." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
			return apperr.New("skill_invalid", "skill 压缩包里有不安全的路径：%s", f.Name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return apperr.New("skill_invalid", "skill 压缩包里有符号链接：%s", f.Name)
		}
		dest := filepath.Join(dir, filepath.FromSlash(name))
		if rel, relErr := filepath.Rel(dir, dest); relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return apperr.New("skill_invalid", "skill 压缩包里有不安全的路径：%s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return err
			}
			continue
		}
		if f.UncompressedSize64 > 2<<20 {
			return apperr.New("skill_invalid", "skill 文件过大：%s", f.Name)
		}
		total += int64(f.UncompressedSize64)
		if total > skillArchiveMax {
			return apperr.New("skill_invalid", "skill 解压后过大")
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 2<<20))
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

// verifySkillFiles checks the extracted tree against the manifest.
func verifySkillFiles(dir string, files []skillReleaseFile) error {
	for _, f := range files {
		name := path.Clean(filepath.ToSlash(f.Path))
		if name == "." || strings.HasPrefix(name, "../") || strings.HasPrefix(name, "/") {
			return apperr.New("skill_invalid", "manifest 里有不安全的路径：%s", f.Path)
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return apperr.New("skill_invalid", "skill 缺少文件：%s", f.Path)
		}
		if f.Size > 0 && int64(len(data)) != f.Size {
			return apperr.New("skill_invalid", "skill 文件大小不对：%s", f.Path)
		}
		if f.SHA256 != "" && !strings.EqualFold(hashBytes(data), f.SHA256) {
			return apperr.New("skill_invalid", "skill 文件哈希不对：%s", f.Path)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		return apperr.New("skill_invalid", "skill 压缩包里没有 SKILL.md")
	}
	return nil
}

// writeReleaseManifest writes the install manifest for a release tree.
func writeReleaseManifest(dir string, m skillReleaseManifest, source string, now time.Time) error {
	hashes := map[string]string{}
	for _, f := range m.Files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path.Clean(f.Path))))
		if err != nil {
			return err
		}
		hashes[path.Clean(f.Path)] = hashBytes(data)
	}
	manifest := skillManifest{
		Name: skillName, Version: m.Version, Source: source,
		InstalledAt: now, Files: hashes,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, skillManifestFile), data, 0o644)
}

func globalSkillDir() string {
	targets := globalSkillTargets()
	for _, t := range targets {
		if t.Name == "agents" {
			return filepath.Join(t.Dir, skillName)
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".agents", "skills", skillName)
}

// installSkillRelease replaces the canonical skill with a verified release,
// keeping the old version for rollback.
func installSkillRelease(m skillReleaseManifest, tree string, now time.Time) (string, string, error) {
	canonical := globalSkillDir()
	old, _ := readSkillManifest(canonical)
	oldVersion := ""
	if old != nil {
		oldVersion = old.Version
	}
	if oldVersion != "" && compareVersions(oldVersion, m.Version) == 0 && manifestMatches(canonical, old) {
		return "", "", nil
	}

	staging, err := os.MkdirTemp(config.Dir(), "skill-staging-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(staging)
	if err := copySkillDir(tree, staging); err != nil {
		return "", "", err
	}
	if err := writeReleaseManifest(staging, m, "remote", now); err != nil {
		return "", "", err
	}

	backup := ""
	if oldVersion != "" {
		backup = filepath.Join(config.Dir(), "skill-backups", skillName,
			fmt.Sprintf("%s-%d", oldVersion, now.UnixNano()))
		if err := copySkillDir(canonical, backup); err != nil {
			return "", "", err
		}
	}

	if err := os.MkdirAll(filepath.Dir(canonical), 0o755); err != nil {
		return "", "", err
	}
	oldPath := canonical + ".old-" + strconv.FormatInt(now.UnixNano(), 10)
	if _, err := os.Stat(canonical); err == nil {
		if err := os.Rename(canonical, oldPath); err != nil {
			return "", "", err
		}
	}
	if err := os.Rename(staging, canonical); err != nil {
		if oldPath != "" {
			_ = os.Rename(oldPath, canonical)
		}
		return "", "", err
	}
	if oldPath != "" {
		_ = os.RemoveAll(oldPath)
	}

	state := loadSkillState()
	state.PreviousVersion = oldVersion
	state.PreviousPath = backup
	state.LatestVersion = m.Version
	state.LatestCompatible = true
	state.LastCheck = now.Format(time.RFC3339)
	if err := saveSkillState(state); err != nil {
		return "", "", err
	}
	return oldVersion, backup, nil
}

// rollbackSkill swaps the canonical skill with the backup recorded by the
// last update.
func rollbackSkill() (string, string, error) {
	state := loadSkillState()
	if state.PreviousPath == "" || state.PreviousVersion == "" {
		return "", "", apperr.WithHint("not_found", "没有可回滚的 skill 版本", "先运行 skill update")
	}
	if _, err := os.Stat(state.PreviousPath); err != nil {
		return "", "", apperr.WithHint("not_found", "备份目录不存在："+state.PreviousPath, "")
	}
	canonical := globalSkillDir()
	current, _ := readSkillManifest(canonical)
	currentVersion := ""
	if current != nil {
		currentVersion = current.Version
	}
	toVersion := state.PreviousVersion
	tmp := canonical + ".rollback-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err := os.Stat(canonical); err == nil {
		if err := os.Rename(canonical, tmp); err != nil {
			return "", "", err
		}
	}
	if err := os.Rename(state.PreviousPath, canonical); err != nil {
		_ = os.Rename(tmp, canonical)
		return "", "", err
	}
	_ = os.MkdirAll(filepath.Dir(state.PreviousPath), 0o755)
	if err := os.Rename(tmp, state.PreviousPath); err != nil {
		_ = os.RemoveAll(tmp)
	}
	state.PreviousVersion = currentVersion
	if err := saveSkillState(state); err != nil {
		return "", "", err
	}
	_ = refreshSkillCopies()
	return currentVersion, toVersion, nil
}

// refreshSkillCopies updates agent directories that hold a copy instead of a
// link, which is what --copy makes.
func refreshSkillCopies() error {
	canonical := globalSkillDir()
	for _, t := range globalSkillTargets() {
		if t.Name == "agents" {
			continue
		}
		target := filepath.Join(t.Dir, skillName)
		info, err := os.Lstat(target)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if _, err := readSkillManifest(target); err != nil {
			continue
		}
		tmp := target + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(target, tmp); err != nil {
			return err
		}
		if err := copySkillDir(canonical, target); err != nil {
			_ = os.Rename(tmp, target)
			return err
		}
		_ = os.RemoveAll(tmp)
	}
	return nil
}

func sortedSkillFiles(dir string) ([]string, error) {
	var files []string
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(files)
	return files, err
}
