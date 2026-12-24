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

const (
	firstHotupdateID  = "20591-64a20ff36b861824eaa5ab986435203d"
	secondHotupdateID = "20600-0123456789abcdef0123456789abcdef"
)

func writeBaseline(t *testing.T, root, updateBody string) {
	t.Helper()
	apkPath := filepath.Join(root, "third_party", "official", "base.apk")
	if err := os.MkdirAll(filepath.Dir(apkPath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apkPath, []byte("apk"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeHotupdate(t, root, firstHotupdateID, updateBody)
}

func writeHotupdate(t *testing.T, root, id, body string) {
	t.Helper()
	path := filepath.Join(root, "third_party", "official", "hotupdate", id, "updatePackage")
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
	if err := run(root, "manifest.json", "test-v1", "", true); err == nil {
		t.Fatal("write without official baseline succeeded")
	}
	writeBaseline(t, root, "MZIP-update")
	if err := run(root, "manifest.json", "test-v1", "", true); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := run(root, "manifest.json", "test-v1", "", false); err != nil {
		t.Fatalf("check: %v", err)
	}
	if err := run(root, "manifest.json", "other", "", false); err == nil {
		t.Fatal("version mismatch was accepted")
	}

	writeAsset(t, root, "alpha/assets/a.json", `{"a":2}`)
	if err := run(root, "manifest.json", "", "", false); err == nil {
		t.Fatal("changed asset did not invalidate manifest")
	}
	if err := run(root, "manifest.json", "test-v1", "", true); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if err := run(root, "manifest.json", "", "", false); err != nil {
		t.Fatalf("check after rewrite: %v", err)
	}

	writeBaseline(t, root, "MZIP-update-replaced")
	if err := run(root, "manifest.json", "", "", false); err == nil {
		t.Fatal("changed hotupdate package did not invalidate provenance")
	}
}

func TestMultipleCachedHotupdates(t *testing.T) {
	root := t.TempDir()
	writeAsset(t, root, "alpha/assets/a.json", `{"a":1}`)
	writeBaseline(t, root, "MZIP-first")
	if err := run(root, "manifest.json", "test-v1", "", true); err != nil {
		t.Fatalf("write: %v", err)
	}
	writeHotupdate(t, root, secondHotupdateID, "MZIP-second")

	// -check resolves the cached package from the manifest id, not from the cache count.
	if err := run(root, "manifest.json", "", "", false); err != nil {
		t.Fatalf("check with two cached hotupdates: %v", err)
	}
	manifest, err := readManifest(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Source.HotUpdateID != firstHotupdateID {
		t.Fatalf("manifest hotupdate id = %q, want %q", manifest.Source.HotUpdateID, firstHotupdateID)
	}

	// -write without an explicit id keeps the manifest's existing id.
	if err := run(root, "manifest.json", "", "", true); err != nil {
		t.Fatalf("rewrite keeping id: %v", err)
	}
	manifest, err = readManifest(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Source.HotUpdateID != firstHotupdateID {
		t.Fatalf("rewrite changed hotupdate id to %q", manifest.Source.HotUpdateID)
	}

	// An explicit id switches provenance to the other cached version.
	if err := run(root, "manifest.json", "", secondHotupdateID, true); err != nil {
		t.Fatalf("rewrite with explicit id: %v", err)
	}
	manifest, err = readManifest(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Source.HotUpdateID != secondHotupdateID {
		t.Fatalf("explicit rewrite hotupdate id = %q, want %q", manifest.Source.HotUpdateID, secondHotupdateID)
	}
	if err := run(root, "manifest.json", "", "", false); err != nil {
		t.Fatalf("check after explicit switch: %v", err)
	}

	// A fresh manifest with several cached versions requires an explicit choice.
	fresh := t.TempDir()
	writeAsset(t, fresh, "alpha/assets/a.json", `{"a":1}`)
	writeBaseline(t, fresh, "MZIP-first")
	writeHotupdate(t, fresh, secondHotupdateID, "MZIP-second")
	if err := run(fresh, "manifest.json", "test-v1", "", true); err == nil {
		t.Fatal("ambiguous hotupdate cache accepted without -hotupdate-id")
	}
	if err := run(fresh, "manifest.json", "test-v1", secondHotupdateID, true); err != nil {
		t.Fatalf("write with explicit id: %v", err)
	}
}

func TestCollectRejectsInvalidJSON(t *testing.T) {
	root := t.TempDir()
	writeAsset(t, root, "alpha/assets/bad.json", `{"broken":`)
	if _, err := collectFiles(root); err == nil {
		t.Fatal("invalid JSON was accepted")
	}
}

func TestCollectRejectsUnsafeJSON(t *testing.T) {
	cases := map[string]string{
		"large integer":  `{"id": 9007199254740993}`,
		"negative large": `{"id": -9007199254740993}`,
		"scalar top":     `123`,
		"trailing data":  `{"a":1} {"b":2}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeAsset(t, root, "alpha/assets/a.json", body)
			if _, err := collectFiles(root); err == nil {
				t.Fatalf("unsafe JSON accepted: %s", body)
			}
		})
	}
	root := t.TempDir()
	writeAsset(t, root, "alpha/assets/a.json", `{"id": 9007199254740991, "ratio": 1.25e3}`)
	if _, err := collectFiles(root); err != nil {
		t.Fatalf("safe JSON rejected: %v", err)
	}
}
