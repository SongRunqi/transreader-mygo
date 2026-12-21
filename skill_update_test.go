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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"transreader-go/internal/apperr"
)

func testSkillZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func skillReleaseFor(t *testing.T, version string, archive []byte, files map[string]string) (skillReleaseManifest, []byte) {
	t.Helper()
	sum := sha256.Sum256(archive)
	m := skillReleaseManifest{
		Schema: skillReleaseSchema, Name: skillName, Version: version,
		MinAppVersion: "0.2.0",
		Requires:      []string{"learn.save/v1"},
		Archive:       skillReleaseArchive{URL: "", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(archive))},
	}
	for name, content := range files {
		m.Files = append(m.Files, skillReleaseFile{
			Path: name, SHA256: hashBytes([]byte(content)), Size: int64(len(content)),
		})
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return m, raw
}

func TestSkillUpdateVerifyInstallRollback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TR_CONFIG_DIR", t.TempDir())

	// Start from the bundled skill.
	if _, err := installSkill(skillInstallOptions{Targets: []string{"agents"}}); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{"SKILL.md": "# remote skill\n", "references/cli.md": "remote"}
	archive := testSkillZip(t, files)
	manifest, raw := skillReleaseFor(t, "1.1.0", archive, files)
	manifest.Archive.URL = "" // set after the server starts

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	manifest.Archive.URL = server.URL + "/skill.zip"
	raw, _ = json.MarshalIndent(manifest, "", "  ")

	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	mux.HandleFunc("/skill-manifest.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
	})
	mux.HandleFunc("/skill-manifest.json.sig", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sig))
	})
	mux.HandleFunc("/skill.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive)
	})
	t.Setenv("TR_SKILL_MANIFEST_URL", server.URL+"/skill-manifest.json")
	t.Setenv("TR_SKILL_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))

	ctx := context.Background()
	check, err := checkSkillUpdate(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if !check.Compatible || !check.UpdateAvailable || check.LatestVersion != "1.1.0" {
		t.Fatalf("check = %+v", check)
	}

	result, err := applySkillUpdate(ctx, skillUpdateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Updated || result.ToVersion != "1.1.0" || result.Backup == "" {
		t.Fatalf("update = %+v", result)
	}
	got, err := os.ReadFile(filepath.Join(globalSkillDir(), "SKILL.md"))
	if err != nil || string(got) != files["SKILL.md"] {
		t.Fatalf("SKILL.md = %q, %v", got, err)
	}
	status := skillStatus()
	if status.Version != "1.1.0" || status.Source != "remote" || status.UpdateAvailable {
		t.Fatalf("status = %+v", status)
	}

	from, to, err := rollbackSkill()
	if err != nil {
		t.Fatal(err)
	}
	if from != "1.1.0" || to != embeddedSkillVersion() {
		t.Fatalf("rollback from=%s to=%s", from, to)
	}
	got, err = os.ReadFile(filepath.Join(globalSkillDir(), "SKILL.md"))
	if err != nil || string(got) == files["SKILL.md"] {
		t.Fatalf("rollback did not restore the bundled skill: %q, %v", got, err)
	}
}

func TestSkillUpdateRejectsTamperedSignature(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	if _, err := installSkill(skillInstallOptions{Targets: []string{"agents"}}); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{"SKILL.md": "# remote\n"}
	archive := testSkillZip(t, files)
	_, raw := skillReleaseFor(t, "1.1.0", archive, files)

	pub, priv, _ := ed25519.GenerateKey(nil)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	// Corrupt one byte of the signature.
	decoded, _ := base64.StdEncoding.DecodeString(sig)
	decoded[0] ^= 0xff
	sig = base64.StdEncoding.EncodeToString(decoded)

	var manifest skillReleaseManifest
	_ = json.Unmarshal(raw, &manifest)
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	manifest.Archive.URL = server.URL + "/skill.zip"
	raw, _ = json.MarshalIndent(manifest, "", "  ")
	mux.HandleFunc("/m.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(raw) })
	mux.HandleFunc("/m.json.sig", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(sig)) })
	mux.HandleFunc("/skill.zip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archive) })
	t.Setenv("TR_SKILL_MANIFEST_URL", server.URL+"/m.json")
	t.Setenv("TR_SKILL_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))

	if _, err := applySkillUpdate(context.Background(), skillUpdateOptions{}); err == nil {
		t.Fatal("tampered signature was accepted")
	} else if ce, ok := err.(*apperr.Error); !ok || ce.Code != "skill_signature" {
		t.Fatalf("error = %#v", err)
	}
}

func TestSkillUpdateRejectsMissingCapability(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	if _, err := installSkill(skillInstallOptions{Targets: []string{"agents"}}); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{"SKILL.md": "# remote\n"}
	archive := testSkillZip(t, files)
	_, raw := skillReleaseFor(t, "2.0.0", archive, files)
	var manifest skillReleaseManifest
	_ = json.Unmarshal(raw, &manifest)
	manifest.Requires = []string{"future/v9"}

	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	manifest.Archive.URL = server.URL + "/skill.zip"
	raw, _ = json.MarshalIndent(manifest, "", "  ")
	pub, priv, _ := ed25519.GenerateKey(nil)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw))
	mux.HandleFunc("/m.json", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(raw) })
	mux.HandleFunc("/m.json.sig", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(sig)) })
	mux.HandleFunc("/skill.zip", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(archive) })
	t.Setenv("TR_SKILL_MANIFEST_URL", server.URL+"/m.json")
	t.Setenv("TR_SKILL_PUBLIC_KEY", base64.StdEncoding.EncodeToString(pub))

	check, err := checkSkillUpdate(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if check.Compatible || len(check.Missing) != 1 || check.Missing[0] != "future/v9" {
		t.Fatalf("check = %+v", check)
	}
	if _, err := applySkillUpdate(context.Background(), skillUpdateOptions{}); err == nil {
		t.Fatal("incompatible skill was installed")
	}
}

func TestSkillReleaseRequirementsAreKnown(t *testing.T) {
	required := []string{
		"doctor/v1", "translate/v1", "word/v1", "history.sentences/v1",
		"history.words/v1", "history.writing/v1", "history.digest/v1",
		"learn.save/v1", "learn.due/v1", "learn.answer/v1", "learn.weak/v1",
		"skill.install/v1", "skill.update/v1", "skill.print/v1",
	}
	for _, c := range required {
		if !hasCapability(c) {
			t.Errorf("cliCapabilities is missing %s", c)
		}
	}
}
