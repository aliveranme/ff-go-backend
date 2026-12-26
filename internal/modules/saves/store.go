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
	// ErrCorruptSave 表示存档存在，但活档与 lastgood 都无法解析。
	ErrCorruptSave = errors.New("saves: role save is corrupt")
	// ErrArchiveNotFound 表示备份记录不存在。
	ErrArchiveNotFound = errors.New("saves: archive not found")
)

// ImportPending 是导入后等待客户端带 receipt 回传的标记。
type ImportPending struct {
	AccountID  string
	Receipt    string
	ImportedAt time.Time
}

// SlotInfo 是一行存档位元数据。
type SlotInfo struct {
	SlotIndex int
	RoleID    string
	UserID    int64
	Active    bool
	HasSave   bool
}

// AccessInfo 是上传/读取前的账号归属与状态快照。
type AccessInfo struct {
	HasAccountsTable bool
	AccountExists    bool
	ActiveUserID     int64
	HasRolesTable    bool
	RoleOwner        string
	RoleFound        bool
	HasArchiveTable  bool
	Blacklisted      bool
	ExistingRole     bool
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func tableExists(ctx context.Context, q queryRower, name string) (bool, error) {
	var exists bool
	if err := q.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = ?)`, name,
	).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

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

// PutRoleSave 写入角色档并把当前槽位指针同步到角色档所在位置。
func (s *Store) PutRoleSave(ctx context.Context, save RoleSave) error {
	if strings.TrimSpace(save.AccountID) == "" {
		return fmt.Errorf("saves: empty account id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saves: beginning role save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.putRoleSaveTx(ctx, tx, save, nil, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saves: committing role save: %w", err)
	}
	return nil
}

// PutRoleSaveInTx 在调用方事务中写入角色档并同步当前槽位。
func (s *Store) PutRoleSaveInTx(ctx context.Context, tx *sql.Tx, save RoleSave) error {
	if strings.TrimSpace(save.AccountID) == "" {
		return fmt.Errorf("saves: empty account id")
	}
	return s.putRoleSaveTx(ctx, tx, save, nil, "")
}

func (s *Store) putRoleSave(ctx context.Context, save RoleSave, upload *roleDocument, clearReceipt string) error {
	if strings.TrimSpace(save.AccountID) == "" {
		return fmt.Errorf("saves: empty account id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saves: beginning role save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.putRoleSaveTx(ctx, tx, save, upload, clearReceipt); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saves: committing role save: %w", err)
	}
	return nil
}

func (s *Store) putRoleSaveTx(ctx context.Context, tx *sql.Tx, save RoleSave, upload *roleDocument, clearReceipt string) error {
	previous, prevErr := GetRoleInTx(ctx, tx, save.AccountID, save.UserID)
	hasPrevious := prevErr == nil
	if prevErr != nil && !errors.Is(prevErr, ErrNoSave) {
		return prevErr
	}
	if upload != nil && hasPrevious {
		save.RoleID = previous.RoleID
		save.SlotIndex = previous.SlotIndex
	}
	if hasPrevious && len(previous.Document) > 0 {
		if err := s.rememberLastGoodTx(ctx, tx, previous); err != nil {
			return err
		}
	}
	if upload != nil {
		if err := upload.mergeServerFields(previous.Document); err != nil {
			return err
		}
		encoded, err := upload.encode()
		if err != nil {
			return fmt.Errorf("saves: encoding client upload: %w", err)
		}
		normalized, _, err := normalizeRoleDocument(encoded, time.Now())
		if err != nil {
			return fmt.Errorf("saves: normalizing client upload: %w", err)
		}
		save.Document = normalized
	}
	roleID := save.RoleID
	if roleID == "" {
		roleID = roleIDFor(save.UserID)
	}
	if save.SlotIndex == 0 {
		slot, err := resolveFreeSlotTx(ctx, tx, save.AccountID, roleID, save.UserID)
		if err != nil {
			return err
		}
		save.SlotIndex = slot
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

	var (
		active        bool
		hasAccounts   bool
		activePointer int64
		err           error
	)
	if upload == nil {
		// Explicit server-side writes (imports, seeds, admin tools) keep the
		// historical "write makes this slot active" behaviour.
		active = true
		hasAccounts, activePointer, err = s.readActivePointerTx(ctx, tx, save.AccountID)
		if err != nil {
			return err
		}
	} else {
		active, hasAccounts, activePointer, err = s.slotActiveStateTx(ctx, tx, save.AccountID, save.SlotIndex, save.UserID)
		if err != nil {
			return err
		}
	}
	if active {
		if _, err := tx.ExecContext(ctx,
			`UPDATE account_slots SET active = 0, updated_at_ms = ? WHERE account_id = ?`,
			now, save.AccountID,
		); err != nil {
			return fmt.Errorf("saves: clearing active slot: %w", err)
		}
	}
	activeValue := 0
	if active {
		activeValue = 1
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(account_id, slot_index)
		 DO UPDATE SET role_id = excluded.role_id, userid = excluded.userid,
		               active = excluded.active, updated_at_ms = excluded.updated_at_ms`,
		save.AccountID, save.SlotIndex, roleID, save.UserID, activeValue, now,
	); err != nil {
		return fmt.Errorf("saves: writing active slot: %w", err)
	}
	if upload != nil && hasAccounts && active && activePointer != save.UserID {
		if _, err := tx.ExecContext(ctx,
			`UPDATE accounts SET active_userid = ?, updated_at_ms = ? WHERE account_id = ?`,
			save.UserID, now, save.AccountID,
		); err != nil {
			return fmt.Errorf("saves: syncing active role: %w", err)
		}
	}
	if clearReceipt != "" {
		if _, err := deleteImportPendingTx(ctx, tx, save.AccountID, clearReceipt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) readActivePointerTx(ctx context.Context, tx *sql.Tx, accountID string) (bool, int64, error) {
	hasAccounts, err := tableExists(ctx, tx, "accounts")
	if err != nil {
		return false, 0, fmt.Errorf("saves: checking accounts table: %w", err)
	}
	if !hasAccounts {
		return false, 0, nil
	}
	var activePointer int64
	err = tx.QueryRowContext(ctx,
		`SELECT active_userid FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&activePointer)
	if errors.Is(err, sql.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, fmt.Errorf("saves: reading active role: %w", err)
	}
	return true, activePointer, nil
}

// slotActiveStateTx decides whether writing userID to slotIndex should make it
// the account's active slot. It never steals the active pointer from another
// role; delayed uploads of a former role keep its slot inactive.
func (s *Store) slotActiveStateTx(ctx context.Context, tx *sql.Tx, accountID string, slotIndex int, userID int64) (bool, bool, int64, error) {
	hasAccounts, activePointer, err := s.readActivePointerTx(ctx, tx, accountID)
	if err != nil {
		return false, false, 0, err
	}
	var slotActive bool
	err = tx.QueryRowContext(ctx,
		`SELECT active FROM account_slots WHERE account_id = ? AND slot_index = ?`,
		accountID, slotIndex,
	).Scan(&slotActive)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, hasAccounts, activePointer, fmt.Errorf("saves: reading slot active flag: %w", err)
	}
	if !hasAccounts {
		return true, false, 0, nil
	}
	if activePointer > 0 {
		return activePointer == userID, true, activePointer, nil
	}
	if slotActive {
		return true, true, 0, nil
	}
	var otherActive int
	err = tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM account_slots WHERE account_id = ? AND active = 1`,
		accountID,
	).Scan(&otherActive)
	if err != nil {
		return false, true, 0, fmt.Errorf("saves: counting active slots: %w", err)
	}
	if otherActive == 0 {
		return true, true, 0, nil
	}
	return false, true, 0, nil
}

func resolveFreeSlotTx(ctx context.Context, tx *sql.Tx, accountID, roleID string, userID int64) (int, error) {
	var slot int
	err := tx.QueryRowContext(ctx,
		`SELECT slot_index FROM account_slots
		 WHERE account_id = ? AND ((role_id <> '' AND role_id = ?) OR (userid > 0 AND userid = ?))
		 ORDER BY active DESC LIMIT 1`,
		accountID, roleID, userID,
	).Scan(&slot)
	if err == nil {
		return slot, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("saves: resolving slot: %w", err)
	}
	// Prefer an empty active slot (the client switched to an archive slot before
	// creating a new role).
	err = tx.QueryRowContext(ctx,
		`SELECT slot_index FROM account_slots
		 WHERE account_id = ? AND active = 1 AND role_id = '' AND userid = 0 LIMIT 1`,
		accountID,
	).Scan(&slot)
	if err == nil {
		return slot, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("saves: resolving active slot: %w", err)
	}
	limit := 5
	if hasAccounts, tableErr := tableExists(ctx, tx, "accounts"); tableErr != nil {
		return 0, fmt.Errorf("saves: checking accounts table: %w", tableErr)
	} else if hasAccounts {
		var bought int
		queryErr := tx.QueryRowContext(ctx, `SELECT slots_bought FROM accounts WHERE account_id = ?`, accountID).Scan(&bought)
		switch {
		case queryErr == nil:
			if bought >= 1 && bought <= 5 {
				limit = bought
			}
		case errors.Is(queryErr, sql.ErrNoRows):
		default:
			return 0, fmt.Errorf("saves: reading slots_bought: %w", queryErr)
		}
	}
	free, err := firstFreeSlotUpTo(ctx, tx, accountID, limit)
	if err != nil {
		return 0, err
	}
	if free == 0 {
		return 0, fmt.Errorf("saves: no free slot for account %s", accountID)
	}
	return free, nil
}

func (s *Store) rememberLastGoodTx(ctx context.Context, tx *sql.Tx, previous RoleSave) error {
	exists, err := tableExists(ctx, tx, "role_save_lastgood")
	if err != nil {
		return fmt.Errorf("saves: checking lastgood table: %w", err)
	}
	if !exists {
		return nil
	}
	sum := sha256.Sum256(previous.Document)
	roleID := previous.RoleID
	if roleID == "" {
		roleID = roleIDFor(previous.UserID)
	}
	slot := previous.SlotIndex
	if slot <= 0 {
		slot = 1
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO role_save_lastgood
		 (account_id, role_id, userid, slot_index, document, sha256, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(account_id, role_id)
		 DO UPDATE SET userid = excluded.userid, slot_index = excluded.slot_index,
		               document = excluded.document, sha256 = excluded.sha256,
		               updated_at_ms = excluded.updated_at_ms`,
		previous.AccountID, roleID, previous.UserID, slot, previous.Document,
		hex.EncodeToString(sum[:]), time.Now().UnixMilli(),
	); err != nil {
		return fmt.Errorf("saves: remembering lastgood role save: %w", err)
	}
	return nil
}

// GetRoleSave 按 userid 读取当前角色档。有效活档原样返回以保留大整数精度；
// 校验和不符或 JSON 损坏时尝试原档归一/回退 lastgood，仍不可用才报
// ErrCorruptSave（与 ErrNoSave 区分，避免客户端误判为无存档去建号）。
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
	out.UpdatedAt = time.UnixMilli(updatedAtMS).UTC()
	if out.SHA256 != "" {
		sum := sha256.Sum256(out.Document)
		if hex.EncodeToString(sum[:]) != out.SHA256 {
			return s.recoverCorruptSave(ctx, out, "checksum mismatch")
		}
	}
	return out, nil
}

func (s *Store) recoverCorruptSave(ctx context.Context, live RoleSave, reason string) (RoleSave, error) {
	// If the stored bytes still parse as a role document, heal the checksum.
	if normalized, _, err := normalizeRoleDocument(live.Document, time.Now()); err == nil {
		if healErr := s.healRoleSave(ctx, live, normalized); healErr == nil {
			live.Document = normalized
			return live, nil
		}
	}
	// Otherwise fall back to the previous valid copy.
	lastgood, err := s.lastGoodSave(ctx, live)
	if err == nil {
		if normalized, _, normErr := normalizeRoleDocument(lastgood.Document, time.Now()); normErr == nil {
			if healErr := s.healRoleSave(ctx, live, normalized); healErr == nil {
				lastgood.Document = normalized
				lastgood.SHA256 = ""
				_ = s.Quarantine(ctx, live.AccountID, live.UserID, "recovered from lastgood: "+reason, live.Document)
				return lastgood, nil
			}
		}
	}
	_ = s.Quarantine(ctx, live.AccountID, live.UserID, "corrupt role save: "+reason, live.Document)
	return RoleSave{}, fmt.Errorf("%w: %s/%d: %s", ErrCorruptSave, live.AccountID, live.UserID, reason)
}

func (s *Store) healRoleSave(ctx context.Context, live RoleSave, document []byte) error {
	sum := sha256.Sum256(document)
	if _, err := s.db.ExecContext(ctx,
		`UPDATE role_saves SET document = ?, sha256 = ?, updated_at_ms = ? WHERE account_id = ? AND role_id = ?`,
		document, hex.EncodeToString(sum[:]), time.Now().UnixMilli(), live.AccountID, live.RoleID,
	); err != nil {
		return fmt.Errorf("saves: healing role save: %w", err)
	}
	return nil
}

func (s *Store) lastGoodSave(ctx context.Context, live RoleSave) (RoleSave, error) {
	exists, err := tableExists(ctx, s.db, "role_save_lastgood")
	if err != nil || !exists {
		return RoleSave{}, ErrNoSave
	}
	var out RoleSave
	err = s.db.QueryRowContext(ctx,
		`SELECT account_id, role_id, userid, slot_index, document FROM role_save_lastgood
		 WHERE account_id = ? AND (role_id = ? OR userid = ?) ORDER BY updated_at_ms DESC LIMIT 1`,
		live.AccountID, live.RoleID, live.UserID,
	).Scan(&out.AccountID, &out.RoleID, &out.UserID, &out.SlotIndex, &out.Document)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleSave{}, ErrNoSave
	}
	if err != nil {
		return RoleSave{}, fmt.Errorf("saves: reading lastgood role save: %w", err)
	}
	if out.SlotIndex <= 0 {
		out.SlotIndex = live.SlotIndex
	}
	if out.UserID <= 0 {
		out.UserID = live.UserID
	}
	return out, nil
}

// SetImportPendingTx records the pending-import receipt in the restore transaction.
func (s *Store) SetImportPendingTx(ctx context.Context, tx *sql.Tx, accountID, receipt string, atMS int64) error {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(receipt) == "" {
		return fmt.Errorf("saves: empty import pending identity")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO save_import_pending (account_id, receipt, imported_at_ms) VALUES (?, ?, ?)
		 ON CONFLICT(account_id) DO UPDATE SET receipt = excluded.receipt, imported_at_ms = excluded.imported_at_ms`,
		accountID, receipt, atMS,
	); err != nil {
		return fmt.Errorf("saves: recording import pending: %w", err)
	}
	return nil
}

// ImportPending returns the account's pending import marker, if any.
func (s *Store) ImportPending(ctx context.Context, accountID string) (ImportPending, bool, error) {
	var pending ImportPending
	var atMS int64
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id, receipt, imported_at_ms FROM save_import_pending WHERE account_id = ?`,
		accountID,
	).Scan(&pending.AccountID, &pending.Receipt, &atMS)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportPending{}, false, nil
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such table") {
			return ImportPending{}, false, nil
		}
		return ImportPending{}, false, fmt.Errorf("saves: reading import pending: %w", err)
	}
	pending.ImportedAt = time.UnixMilli(atMS).UTC()
	return pending, true, nil
}

// ClearImportPending removes the marker when receipt matches (empty clears all).
func (s *Store) ClearImportPending(ctx context.Context, accountID, receipt string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("saves: beginning clear import pending: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	cleared, err := deleteImportPendingTx(ctx, tx, accountID, receipt)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("saves: committing clear import pending: %w", err)
	}
	return cleared, nil
}

// ClearImportPendingTx removes the marker inside the caller's transaction.
func (s *Store) ClearImportPendingTx(ctx context.Context, tx *sql.Tx, accountID, receipt string) (bool, error) {
	return deleteImportPendingTx(ctx, tx, accountID, receipt)
}

func deleteImportPendingTx(ctx context.Context, tx *sql.Tx, accountID, receipt string) (bool, error) {
	exists, err := tableExists(ctx, tx, "save_import_pending")
	if err != nil {
		return false, fmt.Errorf("saves: checking import pending table: %w", err)
	}
	if !exists {
		return false, nil
	}
	var result sql.Result
	if receipt == "" {
		result, err = tx.ExecContext(ctx, `DELETE FROM save_import_pending WHERE account_id = ?`, accountID)
	} else {
		result, err = tx.ExecContext(ctx,
			`DELETE FROM save_import_pending WHERE account_id = ? AND receipt = ?`, accountID, receipt)
	}
	if err != nil {
		return false, fmt.Errorf("saves: clearing import pending: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("saves: counting cleared import pending: %w", err)
	}
	return affected > 0, nil
}

// CheckAccess inspects account ownership, blacklist and active pointer tables
// (guarded by sqlite_schema so module-only tests without account migrations work).
func (s *Store) CheckAccess(ctx context.Context, accountID string, userID int64) (AccessInfo, error) {
	var info AccessInfo
	var err error
	if info.HasAccountsTable, err = tableExists(ctx, s.db, "accounts"); err != nil {
		return info, fmt.Errorf("saves: checking accounts table: %w", err)
	}
	if info.HasAccountsTable {
		err := s.db.QueryRowContext(ctx,
			`SELECT active_userid FROM accounts WHERE account_id = ?`, accountID,
		).Scan(&info.ActiveUserID)
		switch {
		case err == nil:
			info.AccountExists = true
		case errors.Is(err, sql.ErrNoRows):
		default:
			return info, fmt.Errorf("saves: reading account access: %w", err)
		}
	}
	if info.HasRolesTable, err = tableExists(ctx, s.db, "account_roles"); err != nil {
		return info, fmt.Errorf("saves: checking account_roles table: %w", err)
	}
	if info.HasRolesTable && userID > 0 {
		err := s.db.QueryRowContext(ctx,
			`SELECT account_id FROM account_roles WHERE userid = ?`, userID,
		).Scan(&info.RoleOwner)
		switch {
		case err == nil:
			info.RoleFound = true
		case errors.Is(err, sql.ErrNoRows):
		default:
			return info, fmt.Errorf("saves: reading role owner: %w", err)
		}
	}
	if info.HasArchiveTable, err = tableExists(ctx, s.db, "archive_accounts"); err != nil {
		return info, fmt.Errorf("saves: checking archive_accounts table: %w", err)
	}
	if info.HasArchiveTable {
		var black int
		err := s.db.QueryRowContext(ctx,
			`SELECT blacklisted FROM archive_accounts WHERE account_id = ?`, accountID,
		).Scan(&black)
		switch {
		case err == nil:
			info.Blacklisted = black != 0
		case errors.Is(err, sql.ErrNoRows):
		default:
			return info, fmt.Errorf("saves: reading blacklist: %w", err)
		}
	}
	if userID > 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM role_saves WHERE account_id = ? AND userid = ?)
			     OR EXISTS(SELECT 1 FROM account_slots WHERE account_id = ? AND userid = ?)`,
			accountID, userID, accountID, userID,
		).Scan(&exists); err != nil {
			return info, fmt.Errorf("saves: checking existing role: %w", err)
		}
		info.ExistingRole = exists != 0
	}
	return info, nil
}

// HasUnclaimedMail reports whether the role has mailbox attachments that have
// not been claimed yet (official upload_user_file_3/chongzhi/3 gate).
func (s *Store) HasUnclaimedMail(ctx context.Context, accountID string, userID int64) (bool, error) {
	exists, err := tableExists(ctx, s.db, "mailbox_messages")
	if err != nil {
		return false, fmt.Errorf("saves: checking mailbox table: %w", err)
	}
	if !exists {
		return false, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT is_get, attachments FROM mailbox_messages WHERE account_id = ? AND user_id = ?`,
		accountID, userID,
	)
	if err != nil {
		return false, fmt.Errorf("saves: reading mailbox: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var isGet int
		var raw string
		if err := rows.Scan(&isGet, &raw); err != nil {
			return false, fmt.Errorf("saves: scanning mailbox: %w", err)
		}
		var attachments struct {
			LocItems      []struct{ State int } `json:"loc_items"`
			NetItems      []struct{ State int } `json:"net_items"`
			LocAttrs      []struct{ State int } `json:"loc_attrs"`
			NetAttrs      []struct{ State int } `json:"net_attrs"`
			NewCurrencies []struct{ State int } `json:"new_currencys"`
			TitleItems    []struct{ State int } `json:"title_items"`
		}
		if err := json.Unmarshal([]byte(raw), &attachments); err != nil {
			return false, fmt.Errorf("saves: decoding mailbox attachments: %w", err)
		}
		lists := [][]struct{ State int }{
			attachments.LocItems, attachments.NetItems, attachments.LocAttrs,
			attachments.NetAttrs, attachments.NewCurrencies, attachments.TitleItems,
		}
		for _, list := range lists {
			for _, item := range list {
				if item.State != 1 {
					return true, nil
				}
			}
		}
		if isGet == 1 && raw == "" {
			// A pending-award mail without any parsed attachment is not claimable.
			continue
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("saves: iterating mailbox: %w", err)
	}
	return false, nil
}

// LookupRoleSlotTx finds the archive slot currently holding userID/roleID.
func (s *Store) LookupRoleSlotTx(ctx context.Context, tx *sql.Tx, accountID string, userID int64, roleID string) (SlotInfo, bool, error) {
	var slot SlotInfo
	err := tx.QueryRowContext(ctx,
		`SELECT s.slot_index, s.role_id, s.userid, s.active,
		        CASE WHEN r.role_id IS NULL THEN 0 ELSE 1 END
		 FROM account_slots s
		 LEFT JOIN role_saves r ON r.account_id = s.account_id AND r.role_id = s.role_id AND s.role_id <> ''
		 WHERE s.account_id = ? AND ((? > 0 AND s.userid = ?) OR (? <> '' AND s.role_id = ?))
		 ORDER BY s.active DESC, s.slot_index LIMIT 1`,
		accountID, userID, userID, roleID, roleID,
	).Scan(&slot.SlotIndex, &slot.RoleID, &slot.UserID, &slot.Active, &slot.HasSave)
	if err == nil {
		return slot, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return SlotInfo{}, false, fmt.Errorf("saves: looking up role slot: %w", err)
	}
	if userID > 0 {
		err = tx.QueryRowContext(ctx,
			`SELECT slot_index, role_id, userid FROM role_saves WHERE account_id = ? AND userid = ? LIMIT 1`,
			accountID, userID,
		).Scan(&slot.SlotIndex, &slot.RoleID, &slot.UserID)
		if err == nil {
			slot.HasSave = true
			return slot, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return SlotInfo{}, false, fmt.Errorf("saves: looking up role save slot: %w", err)
		}
	}
	return SlotInfo{}, false, nil
}

// ActiveSlotTx returns the account's active slot row.
func (s *Store) ActiveSlotTx(ctx context.Context, tx *sql.Tx, accountID string) (SlotInfo, bool, error) {
	var slot SlotInfo
	err := tx.QueryRowContext(ctx,
		`SELECT s.slot_index, s.role_id, s.userid, s.active,
		        CASE WHEN r.role_id IS NULL THEN 0 ELSE 1 END
		 FROM account_slots s
		 LEFT JOIN role_saves r ON r.account_id = s.account_id AND r.role_id = s.role_id AND s.role_id <> ''
		 WHERE s.account_id = ? AND s.active = 1 ORDER BY s.slot_index LIMIT 1`,
		accountID,
	).Scan(&slot.SlotIndex, &slot.RoleID, &slot.UserID, &slot.Active, &slot.HasSave)
	if errors.Is(err, sql.ErrNoRows) {
		return SlotInfo{}, false, nil
	}
	if err != nil {
		return SlotInfo{}, false, fmt.Errorf("saves: reading active slot: %w", err)
	}
	return slot, true, nil
}

// FirstFreeSlotTx returns the first unused slot among 1..5.
func (s *Store) FirstFreeSlotTx(ctx context.Context, tx *sql.Tx, accountID string) (int, error) {
	return firstFreeSlot(ctx, tx, accountID)
}

// WriteSlotTx writes one account_slots row; active=true also clears other active flags.
func (s *Store) WriteSlotTx(ctx context.Context, tx *sql.Tx, accountID string, slot int, roleID string, userID int64, active bool) error {
	if slot < 1 || slot > 5 {
		return fmt.Errorf("saves: slot index %d out of range", slot)
	}
	now := time.Now().UnixMilli()
	if active {
		if _, err := tx.ExecContext(ctx,
			`UPDATE account_slots SET active = 0, updated_at_ms = ? WHERE account_id = ?`,
			now, accountID,
		); err != nil {
			return fmt.Errorf("saves: clearing active slots: %w", err)
		}
	}
	activeValue := 0
	if active {
		activeValue = 1
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(account_id, slot_index)
		 DO UPDATE SET role_id = excluded.role_id, userid = excluded.userid,
		               active = excluded.active, updated_at_ms = excluded.updated_at_ms`,
		accountID, slot, roleID, userID, activeValue, now,
	); err != nil {
		return fmt.Errorf("saves: writing slot: %w", err)
	}
	return nil
}

// RemoveRoleSaveTx deletes the live save for a role (used by role reset).
func (s *Store) RemoveRoleSaveTx(ctx context.Context, tx *sql.Tx, accountID string, roleID string, userID int64) error {
	if roleID != "" {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM role_saves WHERE account_id = ? AND role_id = ?`, accountID, roleID,
		); err != nil {
			return fmt.Errorf("saves: removing role save: %w", err)
		}
	}
	if userID > 0 {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM role_saves WHERE account_id = ? AND userid = ?`, accountID, userID,
		); err != nil {
			return fmt.Errorf("saves: removing role save by user: %w", err)
		}
	}
	return nil
}

// DownloadRoleSave resolves the role document to serve for download. A
// positive header userid is honoured when it exists; if the pointer/slot is
// stale it falls back to the account's active slot only. An empty active slot
// returns ErrNoSave so the client can create a role there.
func (s *Store) DownloadRoleSave(ctx context.Context, accountID string, headerUserID int64) (RoleSave, error) {
	access, err := s.CheckAccess(ctx, accountID, headerUserID)
	if err != nil {
		return RoleSave{}, err
	}
	if access.HasAccountsTable && !access.AccountExists {
		return RoleSave{}, ErrNoSave
	}
	if headerUserID > 0 {
		if access.RoleFound && access.RoleOwner != accountID {
			return RoleSave{}, ErrNoSave
		}
		save, err := s.GetRoleSave(ctx, accountID, headerUserID)
		if err == nil {
			return save, nil
		}
		if !errors.Is(err, ErrNoSave) {
			return RoleSave{}, err
		}
		// Missing save for this userid: fall back to the active slot/pointer
		// (stale active_userid or legacy local userid after import).
		save, slot, err := s.activeSavedRole(ctx, accountID, access.ActiveUserID)
		if err != nil {
			return RoleSave{}, err
		}
		s.healActivePointer(ctx, accountID, save, slot)
		return save, nil
	}
	save, _, err := s.activeSavedRole(ctx, accountID, access.ActiveUserID)
	if err != nil {
		return RoleSave{}, err
	}
	return save, nil
}

func (s *Store) activeSavedRole(ctx context.Context, accountID string, activePointer int64) (RoleSave, SlotInfo, error) {
	var slot SlotInfo
	err := s.db.QueryRowContext(ctx,
		`SELECT s.slot_index, s.role_id, s.userid, s.active,
		        CASE WHEN r.role_id IS NULL THEN 0 ELSE 1 END
		 FROM account_slots s
		 LEFT JOIN role_saves r ON r.account_id = s.account_id AND r.role_id = s.role_id AND s.role_id <> ''
		 WHERE s.account_id = ? AND s.active = 1 ORDER BY s.slot_index LIMIT 1`,
		accountID,
	).Scan(&slot.SlotIndex, &slot.RoleID, &slot.UserID, &slot.Active, &slot.HasSave)
	if err == nil {
		if slot.RoleID == "" && slot.UserID == 0 {
			return RoleSave{}, slot, ErrNoSave
		}
		if slot.UserID > 0 {
			save, saveErr := s.GetRoleSave(ctx, accountID, slot.UserID)
			if saveErr == nil {
				return save, slot, nil
			}
			if !errors.Is(saveErr, ErrNoSave) {
				return RoleSave{}, slot, saveErr
			}
		}
		if slot.RoleID != "" {
			save, saveErr := s.roleSaveByRoleID(ctx, accountID, slot.RoleID)
			if saveErr == nil {
				return save, slot, nil
			}
			if !errors.Is(saveErr, ErrNoSave) {
				return RoleSave{}, slot, saveErr
			}
		}
	}
	if !errors.Is(err, sql.ErrNoRows) && err != nil {
		return RoleSave{}, SlotInfo{}, fmt.Errorf("saves: reading active slot: %w", err)
	}
	if activePointer > 0 {
		save, saveErr := s.GetRoleSave(ctx, accountID, activePointer)
		if saveErr == nil {
			return save, slot, nil
		}
		if !errors.Is(saveErr, ErrNoSave) {
			return RoleSave{}, slot, saveErr
		}
	}
	return RoleSave{}, slot, ErrNoSave
}

func (s *Store) roleSaveByRoleID(ctx context.Context, accountID, roleID string) (RoleSave, error) {
	var out RoleSave
	var updatedAtMS int64
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id, role_id, userid, slot_index, document, sha256, updated_at_ms
		 FROM role_saves WHERE account_id = ? AND role_id = ?`,
		accountID, roleID,
	).Scan(&out.AccountID, &out.RoleID, &out.UserID, &out.SlotIndex, &out.Document, &out.SHA256, &updatedAtMS)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleSave{}, ErrNoSave
	}
	if err != nil {
		return RoleSave{}, fmt.Errorf("saves: reading role save by role id: %w", err)
	}
	out.UpdatedAt = time.UnixMilli(updatedAtMS).UTC()
	if out.SHA256 != "" {
		sum := sha256.Sum256(out.Document)
		if hex.EncodeToString(sum[:]) != out.SHA256 {
			return s.recoverCorruptSave(ctx, out, "checksum mismatch")
		}
	}
	return out, nil
}

func (s *Store) healActivePointer(ctx context.Context, accountID string, save RoleSave, slot SlotInfo) {
	if save.UserID <= 0 {
		return
	}
	now := time.Now().UnixMilli()
	if slot.SlotIndex > 0 && (slot.UserID != save.UserID || slot.RoleID != save.RoleID) {
		_, _ = s.db.ExecContext(ctx,
			`UPDATE account_slots SET active = 0, updated_at_ms = ? WHERE account_id = ?`, now, accountID)
		_, _ = s.db.ExecContext(ctx,
			`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms)
			 VALUES (?, ?, ?, ?, 1, ?)
			 ON CONFLICT(account_id, slot_index)
			 DO UPDATE SET role_id = excluded.role_id, userid = excluded.userid,
			               active = 1, updated_at_ms = excluded.updated_at_ms`,
			accountID, slot.SlotIndex, save.RoleID, save.UserID, now)
	}
	_, _ = s.db.ExecContext(ctx,
		`UPDATE accounts SET active_userid = ?, updated_at_ms = ? WHERE account_id = ? AND active_userid <> ?`,
		save.UserID, now, accountID, save.UserID)
}

// ListRoleSavesTx returns every live save for an account.
func (s *Store) ListRoleSavesTx(ctx context.Context, tx *sql.Tx, accountID string) ([]RoleSave, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT account_id, role_id, userid, slot_index, document
		 FROM role_saves WHERE account_id = ? ORDER BY slot_index, userid`, accountID,
	)
	if err != nil {
		return nil, fmt.Errorf("saves: listing role saves: %w", err)
	}
	defer rows.Close()
	var out []RoleSave
	for rows.Next() {
		var save RoleSave
		if err := rows.Scan(&save.AccountID, &save.RoleID, &save.UserID, &save.SlotIndex, &save.Document); err != nil {
			return nil, fmt.Errorf("saves: scanning role save: %w", err)
		}
		out = append(out, save)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("saves: iterating role saves: %w", err)
	}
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
	return firstFreeSlotUpTo(ctx, tx, accountID, 5)
}

func firstFreeSlotUpTo(ctx context.Context, tx *sql.Tx, accountID string, limit int) (int, error) {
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
	if limit <= 0 || limit > 5 {
		limit = 5
	}
	for slot := 1; slot <= limit; slot++ {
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
