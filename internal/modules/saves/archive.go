package saves

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// Format 是存档备份包的固定格式名。
	Format = "fzjh-save-export"
	// V1/V2 是当前支持的包版本；version 缺失时按路径推断。
	V1 = 1
	V2 = 2

	maxManifestBytes = 1 << 20
	maxArchiveFiles  = 500
	maxArchiveBytes  = 200 << 20
)

// ManifestFile 描述包内一个文件的字节事实。
type ManifestFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// RoleMeta 描述一个存档位角色。
type RoleMeta struct {
	RoleID        string `json:"roleId"`
	DisplayUserid int64  `json:"displayUserid"`
	SlotIndex     int    `json:"slotIndex"`
	Active        bool   `json:"active"`
}

// Manifest 是备份包的清单。
type Manifest struct {
	Format        string         `json:"format"`
	Version       int            `json:"version"`
	CreatedAt     string         `json:"createdAt,omitempty"`
	AccountID     string         `json:"accountId,omitempty"`
	DisplayUserid int64          `json:"displayUserid,omitempty"`
	Roles         []RoleMeta     `json:"roles,omitempty"`
	Files         []ManifestFile `json:"files"`
}

// ArchiveFile 是解包后的一个文件。
type ArchiveFile struct {
	Path string
	Data []byte
}

// Archive 是校验通过的备份包。
type Archive struct {
	Manifest      Manifest
	ManifestRaw   []byte
	ManifestExtra map[string]json.RawMessage
	README        []byte
	Files         []ArchiveFile
}

// ReadArchive 打开并完整校验一个备份包；任何路径、大小、哈希不一致都会拒绝。
func ReadArchive(filename string) (*Archive, error) {
	reader, err := zip.OpenReader(filename)
	if err != nil {
		return nil, fmt.Errorf("saves: opening archive: %w", err)
	}
	defer reader.Close()

	var manifestRaw, readme []byte
	entries := make(map[string]*zip.File, len(reader.File))
	for _, f := range reader.File {
		name := f.Name
		if f.FileInfo().IsDir() {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("saves: symlink entry %q is not allowed", name)
		}
		switch name {
		case "manifest.json":
			manifestRaw, err = readLimited(f, maxManifestBytes)
			if err != nil {
				return nil, fmt.Errorf("saves: reading manifest: %w", err)
			}
		case "README.txt":
			readme, err = readLimited(f, maxManifestBytes)
			if err != nil {
				return nil, fmt.Errorf("saves: reading README: %w", err)
			}
		default:
			if _, dup := entries[name]; dup {
				return nil, fmt.Errorf("saves: duplicate entry %q", name)
			}
			entries[name] = f
		}
	}
	if len(manifestRaw) == 0 {
		return nil, fmt.Errorf("saves: manifest.json missing")
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(manifestRaw, &fields); err != nil {
		return nil, fmt.Errorf("saves: manifest is not a JSON object: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return nil, fmt.Errorf("saves: decoding manifest: %w", err)
	}
	manifest.Version = detectVersion(manifest)
	if manifest.Format != Format {
		return nil, fmt.Errorf("saves: unexpected format %q", manifest.Format)
	}
	if manifest.Version != V1 && manifest.Version != V2 {
		return nil, fmt.Errorf("saves: unsupported version %d", manifest.Version)
	}
	if len(manifest.Files) == 0 {
		return nil, fmt.Errorf("saves: manifest has no files")
	}
	if len(manifest.Files) > maxArchiveFiles {
		return nil, fmt.Errorf("saves: too many files (%d)", len(manifest.Files))
	}

	listed := make(map[string]struct{}, len(manifest.Files))
	var total int64
	files := make([]ArchiveFile, 0, len(manifest.Files))
	for _, mf := range manifest.Files {
		if err := validateArchivePath(mf.Path); err != nil {
			return nil, err
		}
		if _, dup := listed[mf.Path]; dup {
			return nil, fmt.Errorf("saves: duplicate manifest path %q", mf.Path)
		}
		listed[mf.Path] = struct{}{}

		if mf.Size < 0 || mf.Size > maxArchiveBytes {
			return nil, fmt.Errorf("saves: invalid size for %q", mf.Path)
		}
		total += mf.Size
		if total > maxArchiveBytes {
			return nil, fmt.Errorf("saves: archive exceeds %d bytes", maxArchiveBytes)
		}
		if len(mf.SHA256) != 64 {
			return nil, fmt.Errorf("saves: invalid sha256 for %q", mf.Path)
		}

		zf, ok := entries[mf.Path]
		if !ok {
			return nil, fmt.Errorf("saves: listed file %q missing from zip", mf.Path)
		}
		data, err := readLimited(zf, mf.Size+1)
		if err != nil {
			return nil, fmt.Errorf("saves: reading %q: %w", mf.Path, err)
		}
		if int64(len(data)) != mf.Size {
			return nil, fmt.Errorf("saves: size mismatch for %q: got %d want %d", mf.Path, len(data), mf.Size)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != strings.ToLower(mf.SHA256) {
			return nil, fmt.Errorf("saves: sha256 mismatch for %q", mf.Path)
		}
		files = append(files, ArchiveFile{Path: mf.Path, Data: data})
	}

	for name := range entries {
		if _, ok := listed[name]; !ok {
			return nil, fmt.Errorf("saves: unlisted entry %q", name)
		}
	}

	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return &Archive{
		Manifest:      manifest,
		ManifestRaw:   manifestRaw,
		ManifestExtra: fields,
		README:        readme,
		Files:         files,
	}, nil
}

// WriteArchive 写出一个校验过的备份包。manifest 的 files 会被实际字节覆盖。
func WriteArchive(filename string, manifest Manifest, readme []byte, files []ArchiveFile) error {
	if manifest.Format == "" {
		manifest.Format = Format
	}
	if manifest.Format != Format {
		return fmt.Errorf("saves: unexpected format %q", manifest.Format)
	}
	if manifest.Version == 0 {
		manifest.Version = V2
	}
	if manifest.Version != V1 && manifest.Version != V2 {
		return fmt.Errorf("saves: unsupported version %d", manifest.Version)
	}
	if len(files) > maxArchiveFiles {
		return fmt.Errorf("saves: too many files (%d)", len(files))
	}

	manifest.Files = make([]ManifestFile, 0, len(files))
	seen := make(map[string]struct{}, len(files))
	var total int64
	for _, f := range files {
		if err := validateArchivePath(f.Path); err != nil {
			return err
		}
		if _, dup := seen[f.Path]; dup {
			return fmt.Errorf("saves: duplicate path %q", f.Path)
		}
		seen[f.Path] = struct{}{}
		total += int64(len(f.Data))
		if total > maxArchiveBytes {
			return fmt.Errorf("saves: archive exceeds %d bytes", maxArchiveBytes)
		}
		sum := sha256.Sum256(f.Data)
		manifest.Files = append(manifest.Files, ManifestFile{
			Path: f.Path, Size: int64(len(f.Data)), SHA256: hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Path < manifest.Files[j].Path })

	manifestRaw, err := json.MarshalIndent(manifest, "", " ")
	if err != nil {
		return fmt.Errorf("saves: encoding manifest: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(filename), 0o750); err != nil {
		return fmt.Errorf("saves: creating output directory: %w", err)
	}
	tmp := filename + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("saves: creating archive: %w", err)
	}
	defer os.Remove(tmp)

	zw := zip.NewWriter(out)
	for _, f := range files {
		w, err := zw.Create(f.Path)
		if err != nil {
			out.Close()
			return fmt.Errorf("saves: adding %q: %w", f.Path, err)
		}
		if _, err := w.Write(f.Data); err != nil {
			out.Close()
			return fmt.Errorf("saves: writing %q: %w", f.Path, err)
		}
	}
	readmeWriter, err := zw.Create("README.txt")
	if err != nil {
		out.Close()
		return fmt.Errorf("saves: adding README: %w", err)
	}
	if _, err := readmeWriter.Write(readme); err != nil {
		out.Close()
		return fmt.Errorf("saves: writing README: %w", err)
	}
	manifestWriter, err := zw.Create("manifest.json")
	if err != nil {
		out.Close()
		return fmt.Errorf("saves: adding manifest: %w", err)
	}
	if _, err := manifestWriter.Write(manifestRaw); err != nil {
		out.Close()
		return fmt.Errorf("saves: writing manifest: %w", err)
	}
	if err := zw.Close(); err != nil {
		out.Close()
		return fmt.Errorf("saves: closing zip: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("saves: closing archive: %w", err)
	}
	return os.Rename(tmp, filename)
}

func detectVersion(manifest Manifest) int {
	if manifest.Version >= 1 && manifest.Version <= 2 {
		return manifest.Version
	}
	for _, f := range manifest.Files {
		if strings.HasPrefix(f.Path, "account/") || strings.HasPrefix(f.Path, "roles/") {
			return V2
		}
		if strings.HasPrefix(f.Path, "state/") {
			return V1
		}
	}
	return 0
}

func validateArchivePath(p string) error {
	if p == "" || p == "manifest.json" || p == "README.txt" {
		return fmt.Errorf("saves: reserved archive path %q", p)
	}
	if strings.Contains(p, "\\") || strings.ContainsRune(p, 0) {
		return fmt.Errorf("saves: invalid path separator in %q", p)
	}
	clean := path.Clean(p)
	if clean != p || strings.HasPrefix(clean, "../") || clean == ".." || path.IsAbs(clean) {
		return fmt.Errorf("saves: unsafe archive path %q", p)
	}
	return nil
}

func readLimited(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("entry %q exceeds %d bytes", f.Name, limit)
	}
	return bytes.Clone(data), nil
}
