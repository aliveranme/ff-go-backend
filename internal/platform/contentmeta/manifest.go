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
	"io/fs"
	"sort"
	"strings"
)

const SchemaVersion = 2

type File struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Source 记录生成内容快照所用的官方基线输入, 使快照可追溯到具体 APK 与热更包。
type Source struct {
	BaseAPKSHA256 string `json:"base_apk_sha256"`
	HotUpdateID   string `json:"hotupdate_id"`
	HotUpdateMD5  string `json:"hotupdate_md5"`
	HotUpdateSize int64  `json:"hotupdate_size"`
}

type Manifest struct {
	Schema  int    `json:"schema"`
	Version string `json:"version"`
	Source  Source `json:"source"`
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
	if err := validateSource(manifest.Source); err != nil {
		return err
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

func validateSource(source Source) error {
	if !isSHA256Hex(source.BaseAPKSHA256) {
		return errors.New("contentmeta: invalid base_apk_sha256")
	}
	if source.HotUpdateID == "" || strings.ContainsAny(source.HotUpdateID, `/\`) || strings.Contains(source.HotUpdateID, "..") {
		return fmt.Errorf("contentmeta: invalid hotupdate_id %q", source.HotUpdateID)
	}
	if !isLowerHex(source.HotUpdateMD5, 32) {
		return errors.New("contentmeta: invalid hotupdate_md5")
	}
	if source.HotUpdateSize <= 0 {
		return errors.New("contentmeta: invalid hotupdate_size")
	}
	return nil
}

// Verify checks that the asset files under fsys (rooted at internal/modules)
// match the manifest exactly: same file set, per-file SHA-256/size and digest.
func (m Manifest) Verify(fsys fs.FS) error {
	paths, err := fs.Glob(fsys, "*/assets/*.json")
	if err != nil {
		return fmt.Errorf("contentmeta: listing content files: %w", err)
	}
	sort.Strings(paths)
	listed := make(map[string]File, len(m.Files))
	for _, file := range m.Files {
		listed[file.Path] = file
	}
	if len(paths) != len(m.Files) {
		return fmt.Errorf("contentmeta: asset count %d does not match manifest %d", len(paths), len(m.Files))
	}
	for _, path := range paths {
		entry, ok := listed[path]
		if !ok {
			return fmt.Errorf("contentmeta: asset %s is not listed in manifest", path)
		}
		raw, err := fs.ReadFile(fsys, path)
		if err != nil {
			return fmt.Errorf("contentmeta: reading %s: %w", path, err)
		}
		if int64(len(raw)) != entry.Size {
			return fmt.Errorf("contentmeta: %s size %d does not match manifest %d", path, len(raw), entry.Size)
		}
		sum := sha256.Sum256(raw)
		if got := hex.EncodeToString(sum[:]); got != entry.SHA256 {
			return fmt.Errorf("contentmeta: %s sha256 %s does not match manifest %s", path, got, entry.SHA256)
		}
	}
	if got := ComputeDigest(m.Files); got != m.Digest {
		return fmt.Errorf("contentmeta: digest %s does not match manifest %s", got, m.Digest)
	}
	return nil
}

func isSHA256Hex(value string) bool {
	return isLowerHex(value, 64)
}

func isLowerHex(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
