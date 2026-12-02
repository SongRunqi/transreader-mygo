package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"
)

func TestBundlePathAndFileData(t *testing.T) {
	bundle, _ := filepath.Abs("build/darwin-arm64/TransReader.app")
	if _, err := os.Stat(bundle); err != nil {
		t.Skip("no bundle built")
	}
	data, err := transfer.FileData(bundle)
	if err != nil {
		t.Fatalf("FileData: %v", err)
	}
	t.Logf("items=%d formats=%v", len(data.Items()), data.Formats())
	files, _ := data.Files()
	t.Logf("files=%v", files)

	// appBundlePath resolves the bundle from the executable inside it.
	exe := filepath.Join(bundle, "Contents", "MacOS", "TransReader")
	dir := exe
	for i := 0; i < 4; i++ {
		dir = filepath.Dir(dir)
		if filepath.Ext(dir) == ".app" {
			if dir != bundle {
				t.Fatalf("resolved %q, want %q", dir, bundle)
			}
			return
		}
	}
	t.Fatal("did not resolve the bundle")
}
