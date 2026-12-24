// Package release builds and verifies the local APK/hot-update delivery chain.
//
// It deliberately does not implement Android APK Signature Scheme v2 itself;
// SignAPK shells out to zipalign/apksigner, which are the authoritative tools.
package release

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// File is one hot-update payload entry.
type File struct {
	Path string `json:"path"`
	MD5  string `json:"md5"`
	Size int64  `json:"size"`
}

// Artifact describes a downloadable package.
type Artifact struct {
	File string `json:"file"`
	MD5  string `json:"md5"`
	Size int64  `json:"size"`
	URL  string `json:"url,omitempty"`
	// Format is "mzip" for an official client updatePackage. Empty means an APK.
	Format string `json:"format,omitempty"`
	// Verified is set only after the package matched the trusted MD5/size from
	// tools/officialupdate; the update gate never publishes unverified payloads.
	Verified bool `json:"verified,omitempty"`
}

// Manifest is the local update contract served by /local/update/manifest.json.
type Manifest struct {
	Version     int64     `json:"version"`
	VersionName string    `json:"version_name"`
	Force       bool      `json:"force"`
	GeneratedAt time.Time `json:"generated_at"`
	APK         *Artifact `json:"apk,omitempty"`
	HotUpdate   *Artifact `json:"hot_update,omitempty"`
	Files       []File    `json:"files,omitempty"`
	Signature   string    `json:"signature,omitempty"`
}

// Load reads manifest.json from dir.
func Load(dir string) (*Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("release: reading manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("release: decoding manifest: %w", err)
	}
	if manifest.Version <= 0 {
		return nil, errors.New("release: manifest version must be positive")
	}
	if manifest.HotUpdate != nil {
		if manifest.HotUpdate.Format != "mzip" || !manifest.HotUpdate.Verified {
			return nil, errors.New("release: hot_update must be a verified mzip updatePackage")
		}
		if !isMD5Hex(manifest.HotUpdate.MD5) || manifest.HotUpdate.Size <= 0 {
			return nil, errors.New("release: hot_update is missing its trusted md5/size")
		}
	}
	if manifest.APK != nil && (!isMD5Hex(manifest.APK.MD5) || manifest.APK.Size <= 0) {
		return nil, errors.New("release: apk is missing its trusted md5/size")
	}
	return &manifest, nil
}

// Save writes manifest.json deterministically.
func (m Manifest) Save(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("release: creating release dir: %w", err)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("release: encoding manifest: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o640); err != nil {
		return fmt.Errorf("release: writing manifest: %w", err)
	}
	return nil
}

// FileMD5 returns lowercase hex MD5 and size. It streams the file so a large
// APK does not have to fit in memory.
func FileMD5(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := md5.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

// ValidateArtifacts checks that manifest artifact files exist and match their
// recorded MD5/size. It is used by the server before publishing an update.
func ValidateArtifacts(dir string, manifest *Manifest) error {
	if manifest == nil {
		return errors.New("release: nil manifest")
	}
	for _, artifact := range []*Artifact{manifest.APK, manifest.HotUpdate} {
		if artifact == nil {
			continue
		}
		if artifact.File == "" {
			return errors.New("release: artifact has no file")
		}
		if artifact == manifest.HotUpdate && (artifact.Format != "mzip" || !artifact.Verified) {
			return errors.New("release: hot update is not a verified mzip package")
		}
		if !isMD5Hex(artifact.MD5) || artifact.Size <= 0 {
			return fmt.Errorf("release: artifact %s has no valid md5/size", artifact.File)
		}
		clean, err := SafeName(artifact.File)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, filepath.FromSlash(clean))
		md5sum, size, err := FileMD5(path)
		if err != nil {
			return fmt.Errorf("release: artifact %s: %w", artifact.File, err)
		}
		if !strings.EqualFold(artifact.MD5, md5sum) {
			return fmt.Errorf("release: artifact %s md5 mismatch", artifact.File)
		}
		if artifact.Size != size {
			return fmt.Errorf("release: artifact %s size mismatch", artifact.File)
		}
	}
	return nil
}

// OpenVerified opens a manifest artifact and verifies its current bytes
// against the trusted MD5 and size before returning a seeked-to-start file.
// Callers must close the returned file.
func OpenVerified(dir string, artifact *Artifact) (*os.File, error) {
	if artifact == nil || artifact.File == "" {
		return nil, errors.New("release: artifact is empty")
	}
	if !isMD5Hex(artifact.MD5) || artifact.Size <= 0 {
		return nil, fmt.Errorf("release: artifact %s has no valid md5/size", artifact.File)
	}
	clean, err := SafeName(artifact.File)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(filepath.Join(dir, filepath.FromSlash(clean)))
	if err != nil {
		return nil, err
	}
	hash := md5.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if size != artifact.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), artifact.MD5) {
		_ = file.Close()
		return nil, fmt.Errorf("release: artifact %s changed after manifest verification", artifact.File)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func isMD5Hex(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// SafeName rejects absolute or parent-traversing archive paths.
func SafeName(name string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))
	if clean == "." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") || strings.Contains(clean, "\x00") {
		return "", fmt.Errorf("release: unsafe path %q", name)
	}
	return clean, nil
}
