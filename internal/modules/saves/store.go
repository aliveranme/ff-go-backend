package saves

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrNoSave 表示该账号/角色还没有存档。
	ErrNoSave = errors.New("saves: no save")
	// ErrArchiveNotFound 表示备份记录不存在。
	ErrArchiveNotFound = errors.New("saves: archive not found")
)

// RoleSave 是一份落库的角色档。
type RoleSave struct {
	AccountID string
	RoleID    string
	UserID    int64
	SlotIndex int
	Document  []byte
	SHA256    string
	UpdatedAt time.Time
}

// Slot 是一个官方存档位。
type Slot struct {
	SlotIndex int
	RoleID    string
	UserID    int64
	Active    bool
}

// ArchiveRecord 是已导入备份的元数据。
type ArchiveRecord struct {
	ID         int64
	AccountID  string
	Format     string
	Version    int
	Manifest   []byte
	README     []byte
	SHA256     string
	Size       int64
	FilesCount int
	ImportedAt time.Time
}

// Store 是存档模块的 SQLite 持久层。
type Store struct {
	db *sql.DB
}

// NewStore 构造存档仓储。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// RotatePrimeryKey 生成并保存新的 primeryKey；官方每次上传/下载都会轮换。
func (s *Store) RotatePrimeryKey(ctx context.Context, accountID string, userID int64) (string, error) {
	key, err := randomHex(16)
	if err != nil {
		return "", err
	}
	now := time.Now().UnixMilli()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO primery_keys (account_id, userid, primery_key, updated_at_ms)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(account_id, userid)
		 DO UPDATE SET primery_key = excluded.primery_key, updated_at_ms = excluded.updated_at_ms`,
		accountID, userID, key, now,
	); err != nil {
		return "", fmt.Errorf("saves: rotating primery key: %w", err)
	}
	return key, nil
}

// PutRoleSave 写入角色档并把该槽位设为当前槽。
func (s *Store) PutRoleSave(ctx context.Context, save RoleSave) error {
	if strings.TrimSpace(save.AccountID) == "" {
		return fmt.Errorf("saves: empty account id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saves: beginning role save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.putRoleSaveTx(ctx, tx, save, nil); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saves: committing role save: %w", err)
	}
	return nil
}

// PutRoleSaveInTx 在调用方事务中写入角色档并切换当前槽位。
func (s *Store) PutRoleSaveInTx(ctx context.Context, tx *sql.Tx, save RoleSave) error {
	if strings.TrimSpace(save.AccountID) == "" {
		return fmt.Errorf("saves: empty account id")
	}
	return s.putRoleSaveTx(ctx, tx, save, nil)
}

func (s *Store) putRoleSave(ctx context.Context, save RoleSave, upload *roleDocument) error {
	if strings.TrimSpace(save.AccountID) == "" {
		return fmt.Errorf("saves: empty account id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saves: beginning role save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.putRoleSaveTx(ctx, tx, save, upload); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saves: committing role save: %w", err)
	}
	return nil
}

func (s *Store) putRoleSaveTx(ctx context.Context, tx *sql.Tx, save RoleSave, upload *roleDocument) error {
	if upload != nil {
		previous, err := GetRoleInTx(ctx, tx, save.AccountID, save.UserID)
		if err != nil && !errors.Is(err, ErrNoSave) {
			return err
		}
		if err == nil {
			save.RoleID = previous.RoleID
			save.SlotIndex = previous.SlotIndex
		}
		if err := upload.mergeServerFields(previous.Document); err != nil {
			return err
		}
		save.Document, err = upload.encode()
		if err != nil {
			return fmt.Errorf("saves: encoding client upload: %w", err)
		}
	}
	roleID := save.RoleID
	if roleID == "" {
		roleID = roleIDFor(save.UserID)
	}
	if save.SlotIndex == 0 {
		var slot int
		err := tx.QueryRowContext(ctx,
			`SELECT slot_index FROM account_slots
			 WHERE account_id = ? AND (role_id = ? OR userid = ?)
			 ORDER BY active DESC LIMIT 1`,
			save.AccountID, roleID, save.UserID,
		).Scan(&slot)
		switch {
		case err == nil:
			save.SlotIndex = slot
		case errors.Is(err, sql.ErrNoRows):
			free, freeErr := firstFreeSlot(ctx, tx, save.AccountID)
			if freeErr != nil {
				return freeErr
			}
			if free == 0 {
				return fmt.Errorf("saves: no free slot for account %s", save.AccountID)
			}
			save.SlotIndex = free
		default:
			return fmt.Errorf("saves: resolving slot: %w", err)
		}
	}
	if save.SlotIndex <= 0 {
		save.SlotIndex = 1
	}
	if save.SlotIndex > 5 {
		return fmt.Errorf("saves: slot index %d out of range", save.SlotIndex)
	}
	sum := sha256.Sum256(save.Document)
	now := time.Now().UnixMilli()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO role_saves (account_id, role_id, userid, slot_index, document, sha256, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(account_id, role_id)
		 DO UPDATE SET userid = excluded.userid, slot_index = excluded.slot_index,
		               document = excluded.document, sha256 = excluded.sha256,
		               updated_at_ms = excluded.updated_at_ms`,
		save.AccountID, roleID, save.UserID, save.SlotIndex, save.Document,
		hex.EncodeToString(sum[:]), now,
	); err != nil {
		return fmt.Errorf("saves: writing role save: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE account_slots SET active = 0, updated_at_ms = ? WHERE account_id = ?`,
		now, save.AccountID,
	); err != nil {
		return fmt.Errorf("saves: clearing active slot: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms)
		 VALUES (?, ?, ?, ?, 1, ?)
		 ON CONFLICT(account_id, slot_index)
		 DO UPDATE SET role_id = excluded.role_id, userid = excluded.userid,
		               active = 1, updated_at_ms = excluded.updated_at_ms`,
		save.AccountID, save.SlotIndex, roleID, save.UserID, now,
	); err != nil {
		return fmt.Errorf("saves: writing active slot: %w", err)
	}
	return nil
}

// GetRoleSave 按 userid 读取当前角色档。
func (s *Store) GetRoleSave(ctx context.Context, accountID string, userID int64) (RoleSave, error) {
	var out RoleSave
	var updatedAtMS int64
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id, role_id, userid, slot_index, document, sha256, updated_at_ms
		 FROM role_saves WHERE account_id = ? AND userid = ?`,
		accountID, userID,
	).Scan(&out.AccountID, &out.RoleID, &out.UserID, &out.SlotIndex, &out.Document, &out.SHA256, &updatedAtMS)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleSave{}, ErrNoSave
	}
	if err != nil {
		return RoleSave{}, fmt.Errorf("saves: reading role save: %w", err)
	}
	if out.SHA256 != "" {
		sum := sha256.Sum256(out.Document)
		if hex.EncodeToString(sum[:]) != out.SHA256 {
			return RoleSave{}, fmt.Errorf("saves: role save checksum mismatch for %s/%d", accountID, userID)
		}
	}
	out.UpdatedAt = time.UnixMilli(updatedAtMS).UTC()
	return out, nil
}

// ListSlots 返回 1..5 号存档位（不存在的位不返回）。
func (s *Store) ListSlots(ctx context.Context, accountID string) ([]Slot, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT slot_index, role_id, userid, active FROM account_slots
		 WHERE account_id = ? ORDER BY slot_index`, accountID,
	)
	if err != nil {
		return nil, fmt.Errorf("saves: listing slots: %w", err)
	}
	defer rows.Close()

	out := make([]Slot, 0, 5)
	for rows.Next() {
		var slot Slot
		if err := rows.Scan(&slot.SlotIndex, &slot.RoleID, &slot.UserID, &slot.Active); err != nil {
			return nil, fmt.Errorf("saves: scanning slot: %w", err)
		}
		out = append(out, slot)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("saves: iterating slots: %w", err)
	}
	return out, nil
}

// Quarantine 保存被拒绝的存档原文，便于排查。
func (s *Store) Quarantine(ctx context.Context, accountID string, userID int64, reason string, body []byte) error {
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO save_quarantine (account_id, userid, reason, body, created_at_ms)
		 VALUES (?, ?, ?, ?, ?)`,
		accountID, userID, reason, body, time.Now().UnixMilli(),
	); err != nil {
		return fmt.Errorf("saves: quarantining save: %w", err)
	}
	return nil
}

// ImportArchive 校验并持久化一个 v1/v2 备份包，同时落角色档与槽位。
func (s *Store) ImportArchive(ctx context.Context, accountID, filename string) (ArchiveRecord, error) {
	archive, err := ReadArchive(filename)
	if err != nil {
		return ArchiveRecord{}, err
	}
	size, digest, err := hashFile(filename)
	if err != nil {
		return ArchiveRecord{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArchiveRecord{}, fmt.Errorf("saves: beginning archive import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO save_archives
		 (account_id, format, version, manifest_json, readme, sha256, size, files_count, imported_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		accountID, archive.Manifest.Format, archive.Manifest.Version,
		archive.ManifestRaw, archive.README, digest, size, len(archive.Files), now,
	)
	if err != nil {
		return ArchiveRecord{}, fmt.Errorf("saves: inserting archive: %w", err)
	}
	archiveID, err := res.LastInsertId()
	if err != nil {
		return ArchiveRecord{}, fmt.Errorf("saves: reading archive id: %w", err)
	}
	for i, f := range archive.Files {
		sum := sha256.Sum256(f.Data)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO save_archive_files (archive_id, position, path, size, sha256, data)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			archiveID, i, f.Path, len(f.Data), hex.EncodeToString(sum[:]), f.Data,
		); err != nil {
			return ArchiveRecord{}, fmt.Errorf("saves: inserting archive file %q: %w", f.Path, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return ArchiveRecord{}, fmt.Errorf("saves: committing archive: %w", err)
	}

	if err := s.materializeArchive(ctx, accountID, archive, now); err != nil {
		return ArchiveRecord{}, err
	}

	return ArchiveRecord{
		ID: archiveID, AccountID: accountID, Format: archive.Manifest.Format,
		Version: archive.Manifest.Version, Manifest: archive.ManifestRaw, README: archive.README,
		SHA256: digest, Size: size, FilesCount: len(archive.Files),
		ImportedAt: time.UnixMilli(now).UTC(),
	}, nil
}

// ExportArchive 把已导入的备份重新写成一个 ZIP。
func (s *Store) ExportArchive(ctx context.Context, archiveID int64, filename string) error {
	var manifestRaw, readme []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT manifest_json, readme FROM save_archives WHERE id = ?`, archiveID,
	).Scan(&manifestRaw, &readme)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrArchiveNotFound
	}
	if err != nil {
		return fmt.Errorf("saves: reading archive: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT path, data FROM save_archive_files WHERE archive_id = ? ORDER BY position`, archiveID,
	)
	if err != nil {
		return fmt.Errorf("saves: reading archive files: %w", err)
	}
	defer rows.Close()

	files := make([]ArchiveFile, 0)
	for rows.Next() {
		var f ArchiveFile
		if err := rows.Scan(&f.Path, &f.Data); err != nil {
			return fmt.Errorf("saves: scanning archive file: %w", err)
		}
		files = append(files, f)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("saves: iterating archive files: %w", err)
	}

	var manifest Manifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		return fmt.Errorf("saves: decoding stored manifest: %w", err)
	}
	return WriteArchive(filename, manifest, readme, files)
}

// ListArchives 返回该账号的备份记录（新→旧）。
func (s *Store) ListArchives(ctx context.Context, accountID string) ([]ArchiveRecord, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, account_id, format, version, sha256, size, files_count, imported_at_ms
		 FROM save_archives WHERE account_id = ? ORDER BY id DESC`, accountID,
	)
	if err != nil {
		return nil, fmt.Errorf("saves: listing archives: %w", err)
	}
	defer rows.Close()

	out := make([]ArchiveRecord, 0)
	for rows.Next() {
		var rec ArchiveRecord
		var importedAtMS int64
		if err := rows.Scan(&rec.ID, &rec.AccountID, &rec.Format, &rec.Version,
			&rec.SHA256, &rec.Size, &rec.FilesCount, &importedAtMS); err != nil {
			return nil, fmt.Errorf("saves: scanning archive: %w", err)
		}
		rec.ImportedAt = time.UnixMilli(importedAtMS).UTC()
		out = append(out, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("saves: iterating archives: %w", err)
	}
	return out, nil
}

func (s *Store) materializeArchive(ctx context.Context, accountID string, archive *Archive, now int64) error {
	meta := map[string]struct {
		RoleID string
		UserID int64
		Slot   int
	}{}
	for _, f := range archive.Files {
		if f.Path != "account/account.json" {
			continue
		}
		var doc struct {
			Active int `json:"active"`
			Slots  []struct {
				Index  int    `json:"index"`
				RoleID string `json:"roleId"`
				Userid int64  `json:"userid"`
			} `json:"slots"`
		}
		if err := json.Unmarshal(f.Data, &doc); err != nil {
			return fmt.Errorf("saves: decoding account slot metadata: %w", err)
		}
		for _, slot := range doc.Slots {
			meta[slot.RoleID] = struct {
				RoleID string
				UserID int64
				Slot   int
			}{RoleID: slot.RoleID, UserID: slot.Userid, Slot: slot.Index}
		}
	}

	for _, f := range archive.Files {
		if !strings.HasPrefix(f.Path, "roles/") || !strings.HasSuffix(f.Path, "/save.json") {
			continue
		}
		rest := strings.TrimPrefix(f.Path, "roles/")
		roleID := path.Dir(rest)
		if roleID == "." || roleID == "" {
			continue
		}
		var doc any
		if err := json.Unmarshal(f.Data, &doc); err != nil {
			return fmt.Errorf("saves: decoding role %s: %w", roleID, err)
		}
		info := meta[roleID]
		if info.UserID == 0 {
			info.UserID = documentUserID(doc)
		}
		if info.Slot == 0 {
			info.Slot = 1
		}
		if err := s.PutRoleSave(ctx, RoleSave{
			AccountID: accountID, RoleID: roleID, UserID: info.UserID,
			SlotIndex: info.Slot, Document: f.Data,
		}); err != nil {
			return err
		}
	}
	return nil
}

func documentUserID(doc any) int64 {
	role := doc
	if list, ok := doc.([]any); ok && len(list) > 0 {
		role = list[0]
	}
	obj, ok := role.(map[string]any)
	if !ok {
		return 0
	}
	switch v := obj["userid"].(type) {
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	default:
		return 0
	}
}

func firstFreeSlot(ctx context.Context, tx *sql.Tx, accountID string) (int, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT slot_index FROM account_slots WHERE account_id = ?`, accountID,
	)
	if err != nil {
		return 0, fmt.Errorf("saves: listing account slots: %w", err)
	}
	defer rows.Close()
	used := make(map[int]bool, 5)
	for rows.Next() {
		var slot int
		if err := rows.Scan(&slot); err != nil {
			return 0, fmt.Errorf("saves: scanning slot: %w", err)
		}
		used[slot] = true
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("saves: iterating slots: %w", err)
	}
	for slot := 1; slot <= 5; slot++ {
		if !used[slot] {
			return slot, nil
		}
	}
	return 0, nil
}

func roleIDFor(userID int64) string {
	if userID <= 0 {
		return "default"
	}
	return strconv.FormatInt(userID, 10)
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("saves: reading random bytes: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

func hashFile(filename string) (int64, string, error) {
	f, err := os.Open(filename)
	if err != nil {
		return 0, "", fmt.Errorf("saves: hashing archive: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return 0, "", fmt.Errorf("saves: hashing archive: %w", err)
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}
