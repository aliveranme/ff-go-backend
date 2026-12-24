package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// protocolKeys holds the JHHU02 container parameters used by client script files.
type protocolKeys struct {
	Magic string `json:"magic"`
	Key   string `json:"key"`
	IV    string `json:"iv"`
}

func loadProtocolKeys(path string) (protocolKeys, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return protocolKeys{}, fmt.Errorf("reading protocol config: %w", err)
	}
	var keys protocolKeys
	if err := json.Unmarshal(raw, &keys); err != nil {
		return protocolKeys{}, fmt.Errorf("decoding protocol config: %w", err)
	}
	if len(keys.Key) != 32 || len(keys.IV) != 16 || keys.Magic == "" {
		return protocolKeys{}, errors.New("protocol config must contain 6-byte magic, 32-byte key and 16-byte iv")
	}
	return keys, nil
}

// sourceFiles maps a relative res/... path to decrypted content.
type sourceFiles map[string][]byte

// collectOfficialSources overlays official base.apk assets/res files with the
// official hot-update package and decrypts text script/config files.
func collectOfficialSources(baseAPK, hotupdatePackage string, keys protocolKeys) (sourceFiles, error) {
	files := make(sourceFiles)
	if baseAPK != "" {
		if err := readAPKRes(baseAPK, files); err != nil {
			return nil, err
		}
	}
	if hotupdatePackage != "" {
		if err := readUpdatePackage(hotupdatePackage, files); err != nil {
			return nil, err
		}
	}
	if err := collectBackendRes(files); err != nil {
		return nil, err
	}
	if raw, err := os.ReadFile("template/src/game-server-109/fzjh.android.app.production/sql/tbl_fuben_data.sql"); err == nil {
		files["sql/tbl_fuben_data.sql"] = raw
	}
	if raw, err := os.ReadFile("template/src/game-server-109/fzjh.android.app.production/src/modules/Wishs/WishConfig.php"); err == nil {
		files["php/WishConfig.php"] = raw
	}
	if raw, err := os.ReadFile("template/src/game-server-109/fzjh.android.app.production/src/modules/Teacher/TeacherShop.php"); err == nil {
		files["php/TeacherShop.php"] = raw
	}
	if raw, err := os.ReadFile("template/src/game-server-109/fzjh.android.app.production/src/lib/SpringFestival.class.php"); err == nil {
		files["php/SpringFestival.php"] = raw
	}
	if raw, err := os.ReadFile("template/src/game-server-109/fzjh.android.app.production/src/controller/FightController2.class.php"); err == nil {
		files["php/FightController2.php"] = raw
	}
	for _, letter := range []string{"A", "B", "C", "D", "E", "F"} {
		rel := fmt.Sprintf("template/src/game-server-109/fzjh.android.app.production/src/modules/Currency/OldCurrency/Bmaterials%s.php", letter)
		if raw, err := os.ReadFile(rel); err == nil {
			files["php/Bmaterials"+letter+".php"] = raw
		}
	}
	for name, raw := range files {
		plain, err := decryptIfNeeded(raw, keys)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		files[name] = plain
	}
	return files, nil
}

const backendResRoot = "template/src/game-server-109/fzjh.android.app.production/res"

// collectBackendRes adds the official PHP backend's static config JSON files
// under the "backend/" prefix so recipes can project them directly.
func collectBackendRes(files sourceFiles) error {
	if _, err := os.Stat(backendResRoot); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return filepath.WalkDir(backendResRoot, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		raw, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(backendResRoot, current)
		if err != nil {
			return err
		}
		files["backend/"+filepath.ToSlash(rel)] = raw
		return nil
	})
}

func readAPKRes(apkPath string, files sourceFiles) error {
	reader, err := zip.OpenReader(apkPath)
	if err != nil {
		return fmt.Errorf("opening base APK: %w", err)
	}
	defer func() { _ = reader.Close() }()
	for _, entry := range reader.File {
		name, ok := sourceName(strings.TrimPrefix(entry.Name, "assets/"))
		if !ok {
			continue
		}
		rc, err := entry.Open()
		if err != nil {
			return fmt.Errorf("reading %s: %w", entry.Name, err)
		}
		raw, readErr := io.ReadAll(rc)
		_ = rc.Close()
		if readErr != nil {
			return fmt.Errorf("reading %s: %w", entry.Name, readErr)
		}
		files[name] = raw
	}
	return nil
}

func readUpdatePackage(pkgPath string, files sourceFiles) error {
	file, err := os.Open(pkgPath)
	if err != nil {
		return fmt.Errorf("opening hot-update package: %w", err)
	}
	defer func() { _ = file.Close() }()
	var head [8]byte
	if _, err := io.ReadFull(file, head[:]); err != nil {
		return fmt.Errorf("reading MZIP header: %w", err)
	}
	if string(head[:4]) != "MZIP" {
		return fmt.Errorf("not an MZIP container: %q", head[:4])
	}
	count := binary.LittleEndian.Uint32(head[4:])
	for i := range count {
		var hdr [10]byte
		if _, err := io.ReadFull(file, hdr[:]); err != nil {
			return fmt.Errorf("entry %d header: %w", i, err)
		}
		csize := binary.LittleEndian.Uint32(hdr[0:4])
		nameLen := binary.LittleEndian.Uint16(hdr[8:10])
		nameBuf := make([]byte, nameLen)
		if _, err := io.ReadFull(file, nameBuf); err != nil {
			return fmt.Errorf("entry %d name: %w", i, err)
		}
		name := strings.TrimRight(string(nameBuf), "\x00")
		blob := make([]byte, csize)
		if _, err := io.ReadFull(file, blob); err != nil {
			return fmt.Errorf("entry %d data: %w", i, err)
		}
		rel, ok := sourceName(name)
		if !ok {
			continue
		}
		zr, err := zlib.NewReader(bytes.NewReader(blob))
		if err != nil {
			return fmt.Errorf("entry %d zlib: %w", i, err)
		}
		raw, readErr := io.ReadAll(zr)
		_ = zr.Close()
		if readErr != nil {
			return fmt.Errorf("entry %d inflate: %w", i, readErr)
		}
		files[rel] = raw
	}
	return nil
}

// sourceName keeps official res/** Lua/JSON files (scripts, Layer UI tables,
// sentence/config JSON) that can hold content tables, plus the exact client
// model file that defines the furniture type labels.
func sourceName(name string) (string, bool) {
	clean := path.Clean(strings.ReplaceAll(name, "\\", "/"))
	switch clean {
	case "src/app/models/HomelandModel/FurnitureModel/FurnitureModel.lua",
		"src/app/Helper.lua",
		"src/app/models/HomelandModel/HomelandRoleModel/PuRenModel.lua",
		"src/app/models/HomelandModel/HomelandRoleUtil.lua",
		"src/app/views/layer/ActionLayer/NewShouChongLayer.lua",
		"src/app/views/layer/ActionLayer/LeiJiChongZhiLayer.lua",
		"src/app/models/inherit/Inherit.lua",
		"src/app/models/role/Role_Inherit.lua",
		"src/app/views/layer/InheritLayer/InheritAttrLayer.lua",
		"src/app/views/layer/InheritLayer/InheritConfirmLayer.lua",
		"src/app/models/Action/ActivityCalendarUtils.lua",
		"src/app/models/role/titleSystem/RoleTitleConst.lua":
		return clean, true
	}
	if !strings.HasPrefix(clean, "res/") || strings.HasPrefix(clean, "res/Image/") || strings.HasPrefix(clean, "res/Anim/") || strings.HasPrefix(clean, "res/OtherImage/") {
		return "", false
	}
	switch strings.ToLower(path.Ext(clean)) {
	case ".lua", ".json":
		return clean, true
	default:
		return "", false
	}
}

// decryptIfNeeded decrypts JHHU02 containers with the bootstrap key; plain
// JSON/Lua files are returned unchanged.
func decryptIfNeeded(raw []byte, keys protocolKeys) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw, nil
	}
	magicHex := hex.EncodeToString([]byte(keys.Magic))
	if len(trimmed) >= len(magicHex) && strings.EqualFold(string(trimmed[:len(magicHex)]), magicHex) {
		plain, err := protocol.DecryptContainer(trimmed, keys.Magic, []byte(keys.Key), []byte(keys.IV))
		if err != nil {
			return nil, fmt.Errorf("decrypting script container: %w", err)
		}
		return plain, nil
	}
	if strings.HasPrefix(string(trimmed), keys.Magic) {
		plain, err := protocol.DecryptContainer(trimmed, keys.Magic, []byte(keys.Key), []byte(keys.IV))
		if err != nil {
			return nil, fmt.Errorf("decrypting script container: %w", err)
		}
		return plain, nil
	}
	return raw, nil
}

func writeSources(outDir string, files sourceFiles) error {
	for name, raw := range files {
		dst := filepath.Join(outDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(dst, raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}
