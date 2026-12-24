package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeAsset(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, "internal", "modules", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRunWritesAndChecksManifest(t *testing.T) {
	root := t.TempDir()
	writeAsset(t, root, "alpha/assets/a.json", `{"a":1}`)
	writeAsset(t, root, "beta/assets/b.json", `{"b":2}`)
	if err := run(root, "manifest.json", "test-v1", true); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := run(root, "manifest.json", "test-v1", false); err != nil {
		t.Fatalf("check: %v", err)
	}
	if err := run(root, "manifest.json", "other", false); err == nil {
		t.Fatal("version mismatch was accepted")
	}

	writeAsset(t, root, "alpha/assets/a.json", `{"a":2}`)
	if err := run(root, "manifest.json", "", false); err == nil {
		t.Fatal("changed asset did not invalidate manifest")
	}
	if err := run(root, "manifest.json", "test-v1", true); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if err := run(root, "manifest.json", "", false); err != nil {
		t.Fatalf("check after rewrite: %v", err)
	}
}

func TestCollectRejectsInvalidJSON(t *testing.T) {
	root := t.TempDir()
	writeAsset(t, root, "alpha/assets/bad.json", `{"broken":`)
	if _, err := collectFiles(root); err == nil {
		t.Fatal("invalid JSON was accepted")
	}
}
