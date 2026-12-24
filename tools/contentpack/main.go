// Command contentpack validates the generated JSON content snapshots and
// writes/checks the compiled content manifest.
//
// The JSON files under internal/modules/*/assets are compiled snapshots of
// client content tables. This tool is deliberately not a Lua parser: it locks
// down the snapshot set, validates JSON, and computes a deterministic content
// digest that release/update tooling can verify.
package main

import (
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/contentmeta"
)

const (
	baseAPKRel           = "third_party/official/base.apk"
	hotupdateDirRel      = "third_party/official/hotupdate"
	hotupdatePackageName = "updatePackage"
)

func main() {
	root := flag.String("root", ".", "repository root")
	out := flag.String("out", "internal/platform/contentmeta/manifest.json", "manifest path (relative to root unless absolute)")
	version := flag.String("version", "", "content version; when writing, keeps the existing version if empty")
	hotupdateID := flag.String("hotupdate-id", "", "hotupdate cache id under third_party/official/hotupdate; when writing, keeps the manifest id if empty")
	write := flag.Bool("write", false, "write manifest.json")
	check := flag.Bool("check", false, "verify manifest.json against current assets")
	flag.Parse()
	if *write == *check {
		fmt.Fprintln(os.Stderr, "contentpack: specify exactly one of -write or -check")
		os.Exit(2)
	}
	if err := run(*root, *out, *version, *hotupdateID, *write); err != nil {
		fmt.Fprintln(os.Stderr, "contentpack:", err)
		os.Exit(1)
	}
}

func run(root, out, version, hotupdateID string, write bool) error {
	files, err := collectFiles(root)
	if err != nil {
		return err
	}
	manifestPath := out
	if !filepath.IsAbs(manifestPath) {
		manifestPath = filepath.Join(root, manifestPath)
	}
	schemaPath := filepath.Join(filepath.Dir(manifestPath), "schema.json")
	if write {
		existingVersion, existingID := readManifestHints(manifestPath)
		if version == "" {
			version = existingVersion
		}
		if version == "" {
			version = "dev"
		}
		if hotupdateID == "" {
			hotupdateID = existingID
		}
		if hotupdateID == "" {
			ids, err := listHotUpdateIDs(root)
			if err != nil {
				return err
			}
			switch len(ids) {
			case 0:
				return errors.New("contentpack: official baseline files (base.apk + hotupdate updatePackage) are required to write provenance")
			case 1:
				hotupdateID = ids[0]
			default:
				return fmt.Errorf("contentpack: multiple hotupdate caches found (%s); pass -hotupdate-id", strings.Join(ids, ", "))
			}
		}
		source, err := collectSource(root, hotupdateID)
		if err != nil {
			return err
		}
		manifest := contentmeta.Manifest{
			Schema:  contentmeta.SchemaVersion,
			Version: version,
			Source:  source,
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
		rawFiles, err := readSchemaFiles(root, files)
		if err != nil {
			return err
		}
		schema, err := contentmeta.InferSchema(version, rawFiles)
		if err != nil {
			return err
		}
		schemaRaw, err := json.MarshalIndent(schema, "", "  ")
		if err != nil {
			return fmt.Errorf("encoding schema: %w", err)
		}
		schemaRaw = append(schemaRaw, '\n')
		if err := os.WriteFile(schemaPath, schemaRaw, 0o644); err != nil {
			return err
		}
		typedRaw, err := generateTypedGo(schema)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(manifestPath), "typed_gen.go"), typedRaw, 0o644); err != nil {
			return err
		}
		fmt.Printf("contentpack: wrote %d files, %d schema tables, %d typed tables, digest=%s version=%s hotupdate_id=%s\n", len(files), len(schema.Tables), len(schema.Tables), manifest.Digest, manifest.Version, manifest.Source.HotUpdateID)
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
	schemaRaw, err := os.ReadFile(schemaPath)
	if err != nil {
		return fmt.Errorf("reading content schema: %w (run: go run ./tools/contentpack -write -version %q)", err, existing.Version)
	}
	schema, err := contentmeta.DecodeSchema(schemaRaw)
	if err != nil {
		return err
	}
	if schema.Version != existing.Version {
		return fmt.Errorf("content schema version %q does not match manifest %q", schema.Version, existing.Version)
	}
	schemaPaths, err := collectSchemaRelativePaths(root, files)
	if err != nil {
		return err
	}
	if len(schema.Tables) != len(schemaPaths) {
		return fmt.Errorf("content schema has %d tables, assets+full extensions have %d files", len(schema.Tables), len(schemaPaths))
	}
	for _, path := range schemaPaths {
		raw, err := os.ReadFile(filepath.Join(root, "internal", "modules", filepath.FromSlash(path)))
		if err != nil {
			return err
		}
		if err := schema.ValidateFile(path, raw); err != nil {
			return fmt.Errorf("%w (run: go run ./tools/contentpack -write -version %q)", err, existing.Version)
		}
	}
	ids, err := listHotUpdateIDs(root)
	if err != nil {
		return err
	}
	if !fileExists(filepath.Join(root, baseAPKRel)) && len(ids) == 0 {
		fmt.Fprintln(os.Stderr, "contentpack: official baseline files not present; skipping source verification")
	} else {
		source, err := collectSource(root, existing.Source.HotUpdateID)
		if err != nil {
			return err
		}
		if existing.Source != source {
			return fmt.Errorf("content source does not match cached baseline inputs: manifest=%+v actual=%+v; run: go run ./tools/contentpack -write -version %q", existing.Source, source, existing.Version)
		}
	}
	fmt.Printf("contentpack: OK %d files, digest=%s version=%s hotupdate_id=%s\n", len(files), existing.Digest, existing.Version, existing.Source.HotUpdateID)
	return nil
}

// collectSource hashes the official base APK and the selected hot-update
// package. The recorded id must still exist in the cache.
func collectSource(root, hotupdateID string) (contentmeta.Source, error) {
	if err := validateHotUpdateID(hotupdateID); err != nil {
		return contentmeta.Source{}, err
	}
	apkPath := filepath.Join(root, baseAPKRel)
	if !fileExists(apkPath) {
		return contentmeta.Source{}, fmt.Errorf("contentpack: missing official base APK at %s", apkPath)
	}
	updatePath := filepath.Join(root, hotupdateDirRel, hotupdateID, hotupdatePackageName)
	if !fileExists(updatePath) {
		return contentmeta.Source{}, fmt.Errorf("contentpack: missing hotupdate package %q at %s", hotupdateID, updatePath)
	}
	apkSum, err := fileSHA256(apkPath)
	if err != nil {
		return contentmeta.Source{}, fmt.Errorf("contentpack: hashing base APK: %w", err)
	}
	updateMD5, updateSize, err := fileMD5(updatePath)
	if err != nil {
		return contentmeta.Source{}, fmt.Errorf("contentpack: hashing hotupdate package: %w", err)
	}
	return contentmeta.Source{
		BaseAPKSHA256: apkSum,
		HotUpdateID:   hotupdateID,
		HotUpdateMD5:  updateMD5,
		HotUpdateSize: updateSize,
	}, nil
}

func validateHotUpdateID(id string) error {
	if id == "" || id == "." || strings.ContainsAny(id, `/\`) || strings.Contains(id, "..") {
		return fmt.Errorf("contentpack: invalid hotupdate id %q", id)
	}
	return nil
}

func listHotUpdateIDs(root string) ([]string, error) {
	matches, err := filepath.Glob(filepath.Join(root, hotupdateDirRel, "*", hotupdatePackageName))
	if err != nil {
		return nil, fmt.Errorf("contentpack: listing hotupdate packages: %w", err)
	}
	ids := make([]string, 0, len(matches))
	for _, match := range matches {
		ids = append(ids, filepath.Base(filepath.Dir(match)))
	}
	sort.Strings(ids)
	return ids, nil
}

func readManifestHints(path string) (version, hotupdateID string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var hints struct {
		Version string             `json:"version"`
		Source  contentmeta.Source `json:"source"`
	}
	if json.Unmarshal(raw, &hints) != nil {
		return "", ""
	}
	return hints.Version, hints.Source.HotUpdateID
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func fileMD5(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }()
	hash := md5.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func collectSchemaRelativePaths(root string, files []contentmeta.File) ([]string, error) {
	base := filepath.Join(root, "internal", "modules")
	paths := make([]string, 0, len(files))
	assetNames := make(map[string]bool, len(files))
	for _, file := range files {
		paths = append(paths, file.Path)
		parts := strings.Split(file.Path, "/")
		if len(parts) == 3 && parts[1] == "assets" {
			assetNames[parts[0]+"/"+parts[2]] = true
		}
	}
	extensionFiles, err := filepath.Glob(filepath.Join(base, "*", "extensions", "*.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range extensionFiles {
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil, err
		}
		slash := filepath.ToSlash(rel)
		parts := strings.Split(slash, "/")
		// Overlay-only extension fragments share a basename with an official
		// asset and are merged at runtime; full-snapshot extensions have no
		// counterpart under assets/ and participate in schema/typed validation.
		if len(parts) == 3 && assetNames[parts[0]+"/"+parts[2]] {
			continue
		}
		paths = append(paths, slash)
	}
	sort.Strings(paths)
	return paths, nil
}

func readSchemaFiles(root string, files []contentmeta.File) (map[string][]byte, error) {
	paths, err := collectSchemaRelativePaths(root, files)
	if err != nil {
		return nil, err
	}
	rawFiles := make(map[string][]byte, len(paths))
	for _, path := range paths {
		raw, err := os.ReadFile(filepath.Join(root, "internal", "modules", filepath.FromSlash(path)))
		if err != nil {
			return nil, err
		}
		if err := validateContentJSON(raw); err != nil {
			return nil, fmt.Errorf("invalid JSON content snapshot %s: %w", path, err)
		}
		rawFiles[path] = raw
	}
	return rawFiles, nil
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
		if err := validateContentJSON(raw); err != nil {
			return nil, fmt.Errorf("invalid JSON content snapshot %s: %w", path, err)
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

// validateContentJSON requires a JSON object or array at the top level and
// rejects integer literals outside the IEEE-754 safe range, which Go's
// map[string]any decoding would silently round.
func validateContentJSON(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after JSON value")
	}
	switch value.(type) {
	case map[string]any, []any:
	default:
		return errors.New("top-level value must be an object or array")
	}
	return checkSafeNumbers(value)
}

func checkSafeNumbers(value any) error {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if err := checkSafeNumbers(item); err != nil {
				return fmt.Errorf("field %q: %w", key, err)
			}
		}
	case []any:
		for i, item := range v {
			if err := checkSafeNumbers(item); err != nil {
				return fmt.Errorf("index %d: %w", i, err)
			}
		}
	case json.Number:
		text := v.String()
		if !strings.ContainsAny(text, ".eE") {
			n, ok := new(big.Int).SetString(text, 10)
			if !ok {
				return fmt.Errorf("invalid integer %q", text)
			}
			if new(big.Int).Abs(n).Cmp(big.NewInt(1<<53)) > 0 {
				return fmt.Errorf("integer %s exceeds 2^53 safe range", text)
			}
			return nil
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return fmt.Errorf("invalid number %q", text)
		}
	}
	return nil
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
