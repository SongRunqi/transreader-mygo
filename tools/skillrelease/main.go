// Command skillrelease builds the artifacts of a skill release: a deterministic
// zip, a manifest that lists every file's hash, and an Ed25519 signature over
// the manifest bytes.
//
// It is run by .github/workflows/skill-release.yml on a skill-v* tag:
//
//	go run ./tools/skillrelease -version 1.4.0 -tag skill-v1.4.0 -out dist
package main

import (
	"archive/zip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const skillName = "transreader-coach"

type releaseFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type archive struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type manifest struct {
	Schema        string        `json:"schema"`
	Name          string        `json:"name"`
	Version       string        `json:"version"`
	MinAppVersion string        `json:"minAppVersion"`
	Requires      []string      `json:"requires"`
	PublishedAt   string        `json:"publishedAt"`
	Archive       archive       `json:"archive"`
	Files         []releaseFile `json:"files"`
}

func main() {
	dir := flag.String("dir", "resources/skills/transreader-coach", "skill source directory")
	version := flag.String("version", "", "version, for example 1.4.0 (default: VERSION file)")
	tag := flag.String("tag", "", "release tag, for example skill-v1.4.0")
	repo := flag.String("repo", os.Getenv("GITHUB_REPOSITORY"), "GitHub repository, owner/name")
	out := flag.String("out", "dist", "output directory")
	minApp := flag.String("min-app", "0.2.0", "minimum App version")
	requires := flag.String("requires",
		"doctor/v1,translate/v1,word/v1,history.sentences/v1,history.words/v1,history.writing/v1,history.digest/v1,learn.save/v1,learn.due/v1,learn.answer/v1,learn.weak/v1,skill.install/v1,skill.update/v1,skill.print/v1",
		"comma-separated CLI capabilities the skill needs")
	keyText := flag.String("key", "", "Ed25519 private key as base64 (default: MYGO_UPDATER_PRIVATE_KEY)")
	allowUnsigned := flag.Bool("allow-unsigned", false, "write no signature (development only)")
	flag.Parse()

	if *version == "" {
		data, err := os.ReadFile(filepath.Join(*dir, "VERSION"))
		if err != nil {
			fail("read VERSION: %v", err)
		}
		*version = strings.TrimSpace(string(data))
	}
	if *tag == "" {
		*tag = "skill-v" + *version
	}
	if *repo == "" {
		fail("missing -repo or GITHUB_REPOSITORY")
	}
	if _, err := os.Stat(filepath.Join(*dir, "SKILL.md")); err != nil {
		fail("SKILL.md missing: %v", err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail("create output: %v", err)
	}

	names, err := filesUnder(*dir)
	if err != nil {
		fail("walk: %v", err)
	}
	archiveName := fmt.Sprintf("%s-%s.zip", skillName, *version)
	archivePath := filepath.Join(*out, archiveName)
	files, err := writeZip(*dir, names, archivePath)
	if err != nil {
		fail("write zip: %v", err)
	}
	archiveData, err := os.ReadFile(archivePath)
	if err != nil {
		fail("read zip: %v", err)
	}
	sum := sha256.Sum256(archiveData)

	var caps []string
	for _, c := range strings.Split(*requires, ",") {
		if c = strings.TrimSpace(c); c != "" {
			caps = append(caps, c)
		}
	}
	m := manifest{
		Schema:        "transreader.skill/1",
		Name:          skillName,
		Version:       *version,
		MinAppVersion: *minApp,
		Requires:      caps,
		PublishedAt:   time.Now().UTC().Format(time.RFC3339),
		Archive: archive{
			URL:    fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", *repo, *tag, archiveName),
			SHA256: hex.EncodeToString(sum[:]),
			Size:   int64(len(archiveData)),
		},
		Files: files,
	}
	manifestPath := filepath.Join(*out, "skill-manifest.json")
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		fail("marshal manifest: %v", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
		fail("write manifest: %v", err)
	}

	if !*allowUnsigned {
		text := *keyText
		if text == "" {
			text = os.Getenv("MYGO_UPDATER_PRIVATE_KEY")
		}
		if text == "" {
			fail("missing signing key: set -key or MYGO_UPDATER_PRIVATE_KEY, or pass -allow-unsigned")
		}
		priv, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
		if err != nil || len(priv) != ed25519.PrivateKeySize {
			fail("signing key is not a base64 Ed25519 private key")
		}
		sig := ed25519.Sign(ed25519.PrivateKey(priv), raw)
		if err := os.WriteFile(manifestPath+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
			fail("write signature: %v", err)
		}
	}

	fmt.Printf("skill %s\n", *version)
	fmt.Printf("  %s\n  %s\n", archivePath, manifestPath)
	if !*allowUnsigned {
		fmt.Printf("  %s.sig\n", manifestPath)
	}
}

func filesUnder(dir string) ([]string, error) {
	var names []string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if info.Name() == ".transreader-manifest.json" {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(names)
	return names, err
}

func writeZip(dir string, names []string, dest string) ([]releaseFile, error) {
	out, err := os.Create(dest)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	defer zw.Close()
	var files []releaseFile
	fixed := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: fixed}
		h.SetMode(0o644)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := io.Copy(w, strings.NewReader(string(data))); err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		files = append(files, releaseFile{Path: name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))})
	}
	return files, nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "skillrelease: "+format+"\n", args...)
	os.Exit(1)
}
