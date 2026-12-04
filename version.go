package main

import (
	_ "embed"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
)

// mygoJSON carries the app version and release settings that mygo build
// reads, so the CLI reports the same version as the window.
//
//go:embed mygo.json
var mygoJSON []byte

// appMeta is the part of mygo.json the CLI reads: the version, the update
// repository, and where a skill release manifest lives.
type appMeta struct {
	Version string `json:"version"`
	Updates struct {
		PublicKey string `json:"publicKey"`
		GitHub    string `json:"github"`
	} `json:"updates"`
	SkillUpdates struct {
		ManifestURL string `json:"manifestURL"`
		PublicKey   string `json:"publicKey"`
	} `json:"skillUpdates"`
}

var parseAppMeta = sync.OnceValue(func() appMeta {
	var meta appMeta
	_ = json.Unmarshal(mygoJSON, &meta)
	return meta
})

func appMetadata() appMeta { return parseAppMeta() }

// cliCapabilities is what this build can do. A skill release lists the
// capabilities it needs, so a newer skill is not installed onto an older app
// that cannot run it.
var cliCapabilities = []string{
	"doctor/v1",
	"translate/v1",
	"word/v1",
	"vocab/v1",
	"history.sentences/v1",
	"history.words/v1",
	"history.writing/v1",
	"history.digest/v1",
	"history.search/v1",
	"learn.save/v1",
	"learn.due/v1",
	"learn.answer/v1",
	"learn.weak/v1",
	"learn.list/v1",
	"learn.export/v1",
	"learn.delete/v1",
	"skill.install/v1",
	"skill.update/v1",
	"skill.print/v1",
}

func hasCapability(name string) bool {
	for _, c := range cliCapabilities {
		if c == name {
			return true
		}
	}
	return false
}

func missingCapabilities(requires []string) []string {
	var missing []string
	for _, r := range requires {
		r = strings.TrimSpace(r)
		if r != "" && !hasCapability(r) {
			missing = append(missing, r)
		}
	}
	return missing
}

func cliVersionData() map[string]any {
	return map[string]any{
		"version":      appVersion(),
		"schema":       cliSchema,
		"go":           runtime.Version(),
		"platform":     runtime.GOOS + "/" + runtime.GOARCH,
		"skillVersion": embeddedSkillVersion(),
		"capabilities": cliCapabilities,
	}
}
