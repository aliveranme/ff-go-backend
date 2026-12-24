// Command contentpack validates the generated JSON content snapshots and
// writes/checks the compiled content manifest.
//
// The JSON files under internal/modules/*/assets are compiled snapshots of
// client content tables. This tool is deliberately not a Lua parser: it locks
// down the snapshot set, validates JSON, and computes a deterministic content
// digest that release/update tooling can verify.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

func main() {
	root := flag.String("root", ".", "repository root")
	out := flag.String("out", "internal/platform/contentmeta/manifest.json", "manifest path (relative to root unless absolute)")
	version := flag.String("version", "", "content version; when writing, keeps the existing version if empty")
	write := flag.Bool("write", false, "write manifest.json")
	check := flag.Bool("check", false, "verify manifest.json against current assets")
	flag.Parse()
	if *write == *check {
		fmt.Fprintln(os.Stderr, "contentpack: specify exactly one of -write or -check")
		os.Exit(2)
	}
	if err := run(*root, *out, *version, *write); err != nil {
		fmt.Fprintln(os.Stderr, "contentpack:", err)
		os.Exit(1)
	}
}

func run(root, out, version string, write bool) error {
	files, err := collectFiles(root)
	if err != nil {
		return err
	}
	manifestPath := out
	if !filepath.IsAbs(manifestPath) {
		manifestPath = filepath.Join(root, manifestPath)
	}
	if write {
		if version == "" {
			if existing, err := readManifest(manifestPath); err == nil {
				version = existing.Version
			}
		}
		if version == "" {
			version = "dev"
		}
		manifest := contentmeta.Manifest{
			Schema:  contentmeta.SchemaVersion,
			Version: version,
			Digest:  contentmeta.ComputeDigest(files),
			Files:   files,
		}
		if err := contentmeta.Validate(manifest); err != nil {
			return err
		}
		raw, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return fmt.Errorf("encoding manifest: %w", err)
		}
		raw = append(raw, '\n')
		if err := os.MkdirAll(filepath.Dir(manifestPath), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(manifestPath, raw, 0o644); err != nil {
			return err
		}
		fmt.Printf("contentpack: wrote %d files, digest=%s version=%s\n", len(files), manifest.Digest, manifest.Version)
		return nil
	}

	existing, err := readManifest(manifestPath)
	if err != nil {
		return err
	}
	if version != "" && existing.Version != version {
		return fmt.Errorf("content version mismatch: manifest=%q requested=%q", existing.Version, version)
	}
	if existing.Digest != contentmeta.ComputeDigest(files) || !sameFiles(existing.Files, files) {
		return fmt.Errorf("content manifest is out of date; run: go run ./tools/contentpack -write -version %q", existing.Version)
	}
	fmt.Printf("contentpack: OK %d files, digest=%s version=%s\n", len(files), existing.Digest, existing.Version)
	return nil
}

func readManifest(path string) (contentmeta.Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return contentmeta.Manifest{}, fmt.Errorf("reading manifest: %w", err)
	}
	return contentmeta.Decode(raw)
}

func collectFiles(root string) ([]contentmeta.File, error) {
	base := filepath.Join(root, "internal", "modules")
	paths, err := filepath.Glob(filepath.Join(base, "*", "assets", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, fmt.Errorf("no content assets under %s", base)
	}
	files := make([]contentmeta.File, 0, len(paths))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !json.Valid(raw) {
			return nil, fmt.Errorf("invalid JSON content snapshot: %s", path)
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		files = append(files, contentmeta.File{
			Path:   filepath.ToSlash(rel),
			SHA256: hex.EncodeToString(sum[:]),
			Size:   int64(len(raw)),
		})
	}
	return files, nil
}

func sameFiles(a, b []contentmeta.File) bool {
	if len(a) != len(b) {
		return false
	}
	sort.Slice(a, func(i, j int) bool { return a[i].Path < a[j].Path })
	sort.Slice(b, func(i, j int) bool { return b[i].Path < b[j].Path })
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
