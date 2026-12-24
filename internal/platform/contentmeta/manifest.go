// Package contentmeta exposes the compiled content-library manifest.
//
// The per-domain JSON files under internal/modules/*/assets are generated
// snapshots of client Lua/resource tables, not editable source. The manifest
// records their content version, SHA-256 hashes and deterministic digest so a
// release can identify exactly which content snapshot is embedded in a binary
// or APK.
package contentmeta

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

const SchemaVersion = 1

type File struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type Manifest struct {
	Schema  int    `json:"schema"`
	Version string `json:"version"`
	Digest  string `json:"digest"`
	Files   []File `json:"files"`
}

// Decode parses and validates a content manifest.
func Decode(raw []byte) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("contentmeta: decoding manifest: %w", err)
	}
	if err := Validate(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// Validate checks the schema, file entries and deterministic digest.
func Validate(manifest Manifest) error {
	if manifest.Schema != SchemaVersion {
		return fmt.Errorf("contentmeta: unsupported schema %d", manifest.Schema)
	}
	if strings.TrimSpace(manifest.Version) == "" {
		return errors.New("contentmeta: version is empty")
	}
	if len(manifest.Files) == 0 {
		return errors.New("contentmeta: no content files")
	}
	seen := make(map[string]struct{}, len(manifest.Files))
	for _, file := range manifest.Files {
		if file.Path == "" || strings.HasPrefix(file.Path, "/") || strings.Contains(file.Path, "..") {
			return fmt.Errorf("contentmeta: unsafe path %q", file.Path)
		}
		if _, ok := seen[file.Path]; ok {
			return fmt.Errorf("contentmeta: duplicate path %q", file.Path)
		}
		seen[file.Path] = struct{}{}
		if !isSHA256Hex(file.SHA256) {
			return fmt.Errorf("contentmeta: invalid sha256 for %s", file.Path)
		}
		if file.Size < 0 {
			return fmt.Errorf("contentmeta: negative size for %s", file.Path)
		}
	}
	if manifest.Digest != ComputeDigest(manifest.Files) {
		return errors.New("contentmeta: digest does not match file list")
	}
	return nil
}

// ComputeDigest returns a stable SHA-256 over sorted path/hash/size entries.
func ComputeDigest(files []File) string {
	sorted := append([]File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	hash := sha256.New()
	for _, file := range sorted {
		fmt.Fprintf(hash, "%s\x00%s\x00%d\n", file.Path, file.SHA256, file.Size)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
