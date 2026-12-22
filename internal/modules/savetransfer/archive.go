package savetransfer

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	roleIDPattern = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const archiveReadme = "放置江湖 · SQLite 存档备份（fzjh-save-export v2）\n\n" +
	"包含：账号存档位清单 + 每个角色的完整角色档（各模块 state 位于角色档命名空间键内）。\n" +
	"manifest.json 记录每个文件的 sha256；导入前会全量校验并自动留一份 preimport 备份。\n"

// encodeArchive 把账号快照写成 zip：account/account.json + roles/<roleId>/save.json，
// 最后写 manifest.json。返回的字节与 manifest 一一对应（sha256/大小按实际写入的流计算）。
func encodeArchive(snapshot accountSnapshot) ([]byte, Manifest, error) {
	if err := validateSnapshot(snapshot); err != nil {
		return nil, Manifest{}, err
	}

	roles := append([]roleSnapshot(nil), snapshot.Roles...)
	sort.Slice(roles, func(i, j int) bool { return roles[i].SlotIndex < roles[j].SlotIndex })

	account := accountDocument{
		Format:    accountFormat,
		AccountID: snapshot.AccountID,
		Active:    snapshot.Active,
		Slots:     make([]accountSlot, 0, len(roles)),
	}
	for _, role := range roles {
		account.Slots = append(account.Slots, accountSlot{
			Index:         role.SlotIndex,
			RoleID:        role.RoleID,
			UserID:        role.UserID,
			DisplayUserID: role.UserID,
			Active:        role.SlotIndex == snapshot.Active,
		})
		if role.SlotIndex == snapshot.Active {
			account.DisplayUserID = role.UserID
		}
	}
	accountBytes, err := json.MarshalIndent(account, "", "  ")
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("%w: encoding account document: %v", ErrManifest, err)
	}

	type entry struct {
		path string
		data []byte
	}
	entries := make([]entry, 0, len(roles)+1)
	entries = append(entries, entry{path: accountArc, data: accountBytes})
	for _, role := range roles {
		entries = append(entries, entry{
			path: "roles/" + role.RoleID + "/save.json",
			data: role.Document,
		})
	}

	manifest := Manifest{
		Format:    formatName,
		Version:   formatVersion,
		CreatedAt: snapshot.CreatedAt.UTC().Format(time.RFC3339),
		AccountID: snapshot.AccountID,
		Roles:     make([]ManifestRole, 0, len(roles)),
		Files:     make([]ManifestFile, 0, len(entries)),
	}
	total := int64(0)
	for _, role := range roles {
		manifest.Roles = append(manifest.Roles, ManifestRole{
			RoleID:        role.RoleID,
			UserID:        role.UserID,
			DisplayUserID: role.UserID,
			SlotIndex:     role.SlotIndex,
			Active:        role.SlotIndex == snapshot.Active,
		})
	}
	for _, item := range entries {
		total += int64(len(item.data))
		if total > maxTotalBytes {
			return nil, Manifest{}, fmt.Errorf("%w: snapshot is %d bytes", ErrLimit, total)
		}
		sum := sha256.Sum256(item.data)
		manifest.Files = append(manifest.Files, ManifestFile{
			Path:   item.path,
			Size:   int64(len(item.data)),
			SHA256: hex.EncodeToString(sum[:]),
		})
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("%w: encoding manifest: %v", ErrManifest, err)
	}
	if int64(len(manifestBytes)) > maxManifestBytes {
		return nil, Manifest{}, fmt.Errorf("%w: manifest is %d bytes", ErrLimit, len(manifestBytes))
	}

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	write := func(name string, data []byte) error {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o600)
		stream, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		_, err = stream.Write(data)
		return err
	}
	for _, item := range entries {
		if err := write(item.path, item.data); err != nil {
			_ = writer.Close()
			return nil, Manifest{}, fmt.Errorf("%w: writing %s: %v", ErrManifest, item.path, err)
		}
	}
	if err := write(readmePath, []byte(archiveReadme)); err != nil {
		_ = writer.Close()
		return nil, Manifest{}, fmt.Errorf("%w: writing readme: %v", ErrManifest, err)
	}
	// manifest 最后写：它描述的流都已经落进 zip。
	if err := write(manifestPath, manifestBytes); err != nil {
		_ = writer.Close()
		return nil, Manifest{}, fmt.Errorf("%w: writing manifest: %v", ErrManifest, err)
	}
	if err := writer.Close(); err != nil {
		return nil, Manifest{}, fmt.Errorf("%w: closing archive: %v", ErrManifest, err)
	}
	return buffer.Bytes(), manifest, nil
}

// parseArchive 在触碰任何现有数据之前完成全部校验：
// zip 结构、路径安全、manifest 版本/账号、文件数量/大小/sha256、角色档 JSON 与 userid。
func parseArchive(data []byte, accountID string, requireRoles bool) (*parsedArchive, error) {
	if int64(len(data)) > maxArchiveBytes {
		return nil, fmt.Errorf("%w: archive is %d bytes", ErrLimit, len(data))
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: not a zip archive: %v", ErrManifest, err)
	}
	if len(reader.File) > maxFiles+8 {
		return nil, fmt.Errorf("%w: %d zip entries", ErrLimit, len(reader.File))
	}

	entries := make(map[string]*zip.File, len(reader.File))
	var manifestFile *zip.File
	dataFiles := 0
	var declaredTotal int64
	for _, file := range reader.File {
		name := file.Name
		isDir := file.FileInfo().IsDir() || strings.HasSuffix(name, "/")
		check := name
		if isDir {
			check = strings.TrimSuffix(name, "/")
		}
		if err := validateArchivePath(check); err != nil {
			return nil, err
		}
		if isDir {
			continue
		}
		if _, exists := entries[name]; exists {
			return nil, fmt.Errorf("%w: %s", ErrDuplicate, name)
		}
		entries[name] = file
		switch name {
		case manifestPath:
			manifestFile = file
		case readmePath:
		default:
			dataFiles++
			if dataFiles > maxFiles {
				return nil, fmt.Errorf("%w: more than %d files", ErrLimit, maxFiles)
			}
			size := file.UncompressedSize64
			if size > uint64(maxFileBytes) {
				return nil, fmt.Errorf("%w: %s is %d bytes", ErrLimit, name, size)
			}
			declaredTotal += int64(size)
			if declaredTotal > maxTotalBytes {
				return nil, fmt.Errorf("%w: archive expands past %d bytes", ErrLimit, maxTotalBytes)
			}
		}
	}
	if manifestFile == nil {
		return nil, fmt.Errorf("%w: manifest.json missing", ErrManifest)
	}

	manifestBytes, err := readZipEntry(manifestFile, maxManifestBytes)
	if err != nil {
		return nil, err
	}
	var manifest Manifest
	decoder := json.NewDecoder(bytes.NewReader(manifestBytes))
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("%w: decoding manifest: %v", ErrManifest, err)
	}
	if err := requireEOF(decoder); err != nil {
		return nil, fmt.Errorf("%w: trailing manifest data", ErrManifest)
	}
	if manifest.Format != formatName {
		return nil, fmt.Errorf("%w: format %q", ErrManifest, manifest.Format)
	}
	if manifest.Version != formatVersion {
		return nil, fmt.Errorf("%w: version %d (want %d)", ErrManifest, manifest.Version, formatVersion)
	}
	createdAt, err := time.Parse(time.RFC3339, strings.TrimSpace(manifest.CreatedAt))
	if err != nil {
		return nil, fmt.Errorf("%w: createdAt %q", ErrManifest, manifest.CreatedAt)
	}
	if manifest.AccountID == "" || manifest.AccountID != accountID {
		// 显式拒绝跨账号导入：备份 manifest 的 accountId 必须等于认证账号。
		return nil, fmt.Errorf("%w: manifest account %q", ErrAccountMismatch, manifest.AccountID)
	}
	if len(manifest.Roles) > maxRoles {
		return nil, fmt.Errorf("%w: %d roles", ErrLimit, len(manifest.Roles))
	}
	if requireRoles && len(manifest.Roles) == 0 {
		return nil, fmt.Errorf("%w: archive has no roles", ErrEmptyAccount)
	}

	roles := make(map[string]ManifestRole, len(manifest.Roles))
	slots := make(map[int]string, len(manifest.Roles))
	for index := range manifest.Roles {
		role := manifest.Roles[index]
		if role.DisplayUserID == 0 {
			role.DisplayUserID = role.UserID
			manifest.Roles[index] = role
		}
		if !roleIDPattern.MatchString(role.RoleID) {
			return nil, fmt.Errorf("%w: role id %q", ErrManifest, role.RoleID)
		}
		if role.UserID <= 0 || role.DisplayUserID != role.UserID {
			return nil, fmt.Errorf("%w: role %s userid %d/%d", ErrManifest, role.RoleID, role.UserID, role.DisplayUserID)
		}
		if role.SlotIndex < 1 || role.SlotIndex > maxRoles {
			return nil, fmt.Errorf("%w: role %s slot %d", ErrManifest, role.RoleID, role.SlotIndex)
		}
		if _, exists := roles[role.RoleID]; exists {
			return nil, fmt.Errorf("%w: role %s", ErrDuplicate, role.RoleID)
		}
		if other, exists := slots[role.SlotIndex]; exists {
			return nil, fmt.Errorf("%w: slot %d used by %s and %s", ErrDuplicate, role.SlotIndex, other, role.RoleID)
		}
		roles[role.RoleID] = role
		slots[role.SlotIndex] = role.RoleID
	}

	expected := make(map[string]struct{}, len(roles)+1)
	expected[accountArc] = struct{}{}
	for roleID := range roles {
		expected["roles/"+roleID+"/save.json"] = struct{}{}
	}
	seen := make(map[string]struct{}, len(manifest.Files))
	for _, file := range manifest.Files {
		if err := validateArchivePath(file.Path); err != nil {
			return nil, err
		}
		if _, ok := expected[file.Path]; !ok {
			return nil, fmt.Errorf("%w: unexpected file %q", ErrManifest, file.Path)
		}
		if _, dup := seen[file.Path]; dup {
			return nil, fmt.Errorf("%w: manifest path %s", ErrDuplicate, file.Path)
		}
		seen[file.Path] = struct{}{}
		if file.Size < 0 || file.Size > maxFileBytes {
			return nil, fmt.Errorf("%w: %s size %d", ErrLimit, file.Path, file.Size)
		}
		file.SHA256 = strings.ToLower(file.SHA256)
		if !sha256Pattern.MatchString(file.SHA256) {
			return nil, fmt.Errorf("%w: %s sha256", ErrManifest, file.Path)
		}
		if _, ok := entries[file.Path]; !ok {
			return nil, fmt.Errorf("%w: zip is missing %s", ErrManifest, file.Path)
		}
	}
	if len(seen) != len(expected) {
		return nil, fmt.Errorf("%w: manifest lists %d/%d files", ErrManifest, len(seen), len(expected))
	}
	// zip 里不得夹带 manifest 之外的数据文件。
	for name := range entries {
		if name == manifestPath || name == readmePath {
			continue
		}
		if _, ok := expected[name]; !ok {
			return nil, fmt.Errorf("%w: extra file %q", ErrManifest, name)
		}
	}

	blobs := make(map[string][]byte, len(manifest.Files))
	var total int64
	for _, file := range manifest.Files {
		raw, err := readZipEntry(entries[file.Path], file.Size)
		if err != nil {
			return nil, err
		}
		if int64(len(raw)) != file.Size {
			return nil, fmt.Errorf("%w: %s size %d (manifest %d)", ErrChecksum, file.Path, len(raw), file.Size)
		}
		sum := sha256.Sum256(raw)
		if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(file.SHA256)) != 1 {
			return nil, fmt.Errorf("%w: %s sha256", ErrChecksum, file.Path)
		}
		total += int64(len(raw))
		if total > maxTotalBytes {
			return nil, fmt.Errorf("%w: archive expands past %d bytes", ErrLimit, maxTotalBytes)
		}
		blobs[file.Path] = raw
	}

	account, err := parseAccountDocument(blobs[accountArc], manifest)
	if err != nil {
		return nil, err
	}
	if len(account.Slots) != len(roles) {
		return nil, fmt.Errorf("%w: account slots %d (manifest roles %d)", ErrManifest, len(account.Slots), len(roles))
	}
	for _, slot := range account.Slots {
		role, ok := roles[slot.RoleID]
		if !ok {
			return nil, fmt.Errorf("%w: account slot role %q not in manifest", ErrManifest, slot.RoleID)
		}
		if role.SlotIndex != slot.Index || role.UserID != slot.UserID {
			return nil, fmt.Errorf("%w: role %s slot/userid mismatch", ErrManifest, slot.RoleID)
		}
	}

	snapshot := accountSnapshot{
		AccountID: accountID,
		Active:    account.Active,
		CreatedAt: createdAt,
		Roles:     make([]roleSnapshot, 0, len(roles)),
	}
	for _, slot := range account.Slots {
		arc := "roles/" + slot.RoleID + "/save.json"
		document := blobs[arc]
		if _, err := validateRoleDocument(document, slot.UserID); err != nil {
			return nil, err
		}
		snapshot.Roles = append(snapshot.Roles, roleSnapshot{
			RoleID:    slot.RoleID,
			UserID:    slot.UserID,
			SlotIndex: slot.Index,
			Active:    slot.Index == account.Active,
			Document:  document,
		})
	}
	sort.Slice(snapshot.Roles, func(i, j int) bool {
		return snapshot.Roles[i].SlotIndex < snapshot.Roles[j].SlotIndex
	})
	if len(snapshot.Roles) > 0 && account.Active == 0 {
		snapshot.Active = snapshot.Roles[0].SlotIndex
		snapshot.Roles[0].Active = true
	}
	return &parsedArchive{Manifest: manifest, Account: account, Snapshot: snapshot}, nil
}

// parseAccountDocument 解析并校验 account/account.json，同时把它与 manifest 的角色清单对齐。
func parseAccountDocument(raw []byte, manifest Manifest) (accountDocument, error) {
	var account accountDocument
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&account); err != nil {
		return accountDocument{}, fmt.Errorf("%w: decoding account document: %v", ErrManifest, err)
	}
	if err := requireEOF(decoder); err != nil {
		return accountDocument{}, fmt.Errorf("%w: trailing account data", ErrManifest)
	}
	if account.Format != "" && account.Format != accountFormat {
		return accountDocument{}, fmt.Errorf("%w: account format %q", ErrManifest, account.Format)
	}
	if account.AccountID != manifest.AccountID {
		return accountDocument{}, fmt.Errorf("%w: account %q vs manifest %q", ErrAccountMismatch, account.AccountID, manifest.AccountID)
	}
	if len(account.Slots) > maxRoles {
		return accountDocument{}, fmt.Errorf("%w: %d slots", ErrLimit, len(account.Slots))
	}
	indexes := make(map[int]struct{}, len(account.Slots))
	roleIDs := make(map[string]struct{}, len(account.Slots))
	for i := range account.Slots {
		slot := &account.Slots[i]
		if slot.DisplayUserID == 0 {
			slot.DisplayUserID = slot.UserID
		}
		if slot.UserID <= 0 || slot.DisplayUserID != slot.UserID {
			return accountDocument{}, fmt.Errorf("%w: slot %d userid %d/%d", ErrManifest, slot.Index, slot.UserID, slot.DisplayUserID)
		}
		if slot.Index < 1 || slot.Index > maxRoles {
			return accountDocument{}, fmt.Errorf("%w: slot index %d", ErrManifest, slot.Index)
		}
		if !roleIDPattern.MatchString(slot.RoleID) {
			return accountDocument{}, fmt.Errorf("%w: slot %d role id %q", ErrManifest, slot.Index, slot.RoleID)
		}
		if _, dup := indexes[slot.Index]; dup {
			return accountDocument{}, fmt.Errorf("%w: slot index %d", ErrDuplicate, slot.Index)
		}
		if _, dup := roleIDs[slot.RoleID]; dup {
			return accountDocument{}, fmt.Errorf("%w: role %s", ErrDuplicate, slot.RoleID)
		}
		indexes[slot.Index] = struct{}{}
		roleIDs[slot.RoleID] = struct{}{}
	}
	// active 必须指向真实存在的存档位；0 时接受第一个带 active 标记的位（旧备份），
	// 再退化为第一个位，导入时归一化，避免客户端拿不到当前角色。
	if account.Active != 0 {
		if _, ok := indexes[account.Active]; !ok {
			return accountDocument{}, fmt.Errorf("%w: active slot %d not present", ErrManifest, account.Active)
		}
		return account, nil
	}
	for _, slot := range account.Slots {
		if slot.Active {
			account.Active = slot.Index
			break
		}
	}
	if account.Active == 0 && len(account.Slots) > 0 {
		account.Active = account.Slots[0].Index
	}
	return account, nil
}

// validateRoleDocument 确认角色档是 JSON 对象（或 [对象, ...] 数组），
// 且文档内 userid 与存档位声明一致。
func validateRoleDocument(document []byte, declaredUserID int64) (map[string]any, error) {
	if len(document) == 0 {
		return nil, fmt.Errorf("%w: empty role document", ErrManifest)
	}
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("%w: decoding role document: %v", ErrManifest, err)
	}
	if err := requireEOF(decoder); err != nil {
		return nil, fmt.Errorf("%w: trailing role document data", ErrManifest)
	}
	var role map[string]any
	switch typed := value.(type) {
	case map[string]any:
		role = typed
	case []any:
		if len(typed) == 0 {
			return nil, fmt.Errorf("%w: empty role array", ErrManifest)
		}
		first, ok := typed[0].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: role array head is not an object", ErrManifest)
		}
		role = first
	default:
		return nil, fmt.Errorf("%w: role document is not an object", ErrManifest)
	}
	documentUserID, present, err := documentUserID(role)
	if err != nil {
		return nil, fmt.Errorf("%w: role userid: %v", ErrManifest, err)
	}
	if present && documentUserID > 0 && declaredUserID > 0 && documentUserID != declaredUserID {
		return nil, fmt.Errorf("%w: role userid %d (slot %d)", ErrAccountMismatch, documentUserID, declaredUserID)
	}
	return role, nil
}

func documentUserID(role map[string]any) (int64, bool, error) {
	value, ok := role["userid"]
	if !ok || value == nil {
		return 0, false, nil
	}
	switch typed := value.(type) {
	case json.Number:
		id, err := typed.Int64()
		if err != nil {
			return 0, true, fmt.Errorf("not an integer: %v", typed)
		}
		return id, true, nil
	case string:
		id, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, true, fmt.Errorf("not an integer: %q", typed)
		}
		return id, true, nil
	case float64:
		return int64(typed), true, nil
	default:
		return 0, true, fmt.Errorf("unsupported type %T", value)
	}
}

// validateSnapshot 保证即将写出的快照自身自洽（导出与 preimport 备份共用）。
func validateSnapshot(snapshot accountSnapshot) error {
	if strings.TrimSpace(snapshot.AccountID) == "" {
		return fmt.Errorf("%w: empty account id", ErrState)
	}
	if len(snapshot.Roles) > maxRoles {
		return fmt.Errorf("%w: %d roles", ErrLimit, len(snapshot.Roles))
	}
	roleIDs := make(map[string]struct{}, len(snapshot.Roles))
	slots := make(map[int]struct{}, len(snapshot.Roles))
	hasActive := false
	total := int64(0)
	for _, role := range snapshot.Roles {
		if !roleIDPattern.MatchString(role.RoleID) {
			return fmt.Errorf("%w: role id %q", ErrState, role.RoleID)
		}
		if role.UserID <= 0 {
			return fmt.Errorf("%w: role %s userid %d", ErrState, role.RoleID, role.UserID)
		}
		if role.SlotIndex < 1 || role.SlotIndex > maxRoles {
			return fmt.Errorf("%w: role %s slot %d", ErrState, role.RoleID, role.SlotIndex)
		}
		if _, dup := roleIDs[role.RoleID]; dup {
			return fmt.Errorf("%w: role %s", ErrDuplicate, role.RoleID)
		}
		if _, dup := slots[role.SlotIndex]; dup {
			return fmt.Errorf("%w: slot %d", ErrDuplicate, role.SlotIndex)
		}
		roleIDs[role.RoleID] = struct{}{}
		slots[role.SlotIndex] = struct{}{}
		if role.SlotIndex == snapshot.Active {
			hasActive = true
		}
		if _, err := validateRoleDocument(role.Document, role.UserID); err != nil {
			return err
		}
		total += int64(len(role.Document))
		if total > maxTotalBytes {
			return fmt.Errorf("%w: snapshot is %d bytes", ErrLimit, total)
		}
	}
	if len(snapshot.Roles) > 0 && !hasActive {
		return fmt.Errorf("%w: active slot %d not present", ErrState, snapshot.Active)
	}
	return nil
}

// validateArchivePath 拒绝绝对路径、盘符、反斜杠、控制字符、空段、"." 与 ".."。
// 导入不会把 zip 解压到磁盘，但拒绝 zip-slip 形状仍是硬性要求。
func validateArchivePath(name string) error {
	if name == "" || len(name) > 256 {
		return fmt.Errorf("%w: %q", ErrTraversal, name)
	}
	if strings.ContainsAny(name, "\\\x00") || path.IsAbs(name) {
		return fmt.Errorf("%w: %q", ErrTraversal, name)
	}
	for _, char := range name {
		if char < 0x20 || char == 0x7f {
			return fmt.Errorf("%w: control character", ErrTraversal)
		}
		if strings.ContainsRune(`:*?"<>|`, char) {
			return fmt.Errorf("%w: %q", ErrTraversal, name)
		}
	}
	if path.Clean(name) != name {
		return fmt.Errorf("%w: %q", ErrTraversal, name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return fmt.Errorf("%w: %q", ErrTraversal, name)
		}
	}
	return nil
}

// readZipEntry 在 limit 字节处硬截断，防止压缩炸弹在 manifest 或单文件上打爆内存。
func readZipEntry(file *zip.File, limit int64) ([]byte, error) {
	if limit < 0 {
		limit = 0
	}
	reader, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: opening %s: %v", ErrManifest, file.Name, err)
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: reading %s: %v", ErrManifest, file.Name, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrLimit, file.Name, limit)
	}
	return data, nil
}

func requireEOF(decoder *json.Decoder) error {
	var extra any
	err := decoder.Decode(&extra)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("multiple JSON values")
	}
	return err
}
