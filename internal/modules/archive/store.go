package archive

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// MaxSlots 是官方存档面板的位数上限（ArchiveLayer 按 1..5 渲染）。
	MaxSlots = 5
	// SlotPrice 是 ArchiveLayer.lua 自己写的第 2 个存档位价格。
	SlotPrice int64 = 300
)

var (
	// ErrAccountNotFound 表示账号元数据还没有落库。
	ErrAccountNotFound = errors.New("archive: account not found")
	// ErrInvalidSlot 表示存档位序号不是 1..MaxSlots。
	ErrInvalidSlot = errors.New("archive: invalid slot index")
	// ErrSlotNotPurchased 表示目标存档位还没有购买/开启。
	ErrSlotNotPurchased = errors.New("archive: slot not purchased")
	// ErrSlotsFull 表示五个存档位都已开启。
	ErrSlotsFull = errors.New("archive: archive slots full")
	// ErrDuplicateSlotRole 表示同一角色被两个存档位同时引用。
	ErrDuplicateSlotRole = errors.New("archive: duplicate role across slots")
	// ErrSlotRoleMismatch 表示存档位指向了别的账号的角色。
	ErrSlotRoleMismatch = errors.New("archive: slot role does not belong to account")

	// ErrVerifyCodeMissing 表示还没有申请验证码。
	ErrVerifyCodeMissing = errors.New("archive: verification code missing")
	// ErrVerifyCodeExpired 表示验证码已过期。
	ErrVerifyCodeExpired = errors.New("archive: verification code expired")
	// ErrVerifyCodeMismatch 表示验证码不匹配。
	ErrVerifyCodeMismatch = errors.New("archive: verification code mismatch")
)

// Store 是账号/存档域的持久层。存档位与角色档复用 saves 模块的表，
// 这里只新增 archive_* 表。
type Store struct{ db *sql.DB }

// NewStore 构造存储。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// AccountState 是账号级归档状态。
type AccountState struct {
	AccountID   string
	PartitionID int64
	Email       string
	Phone       string
	BoundKey    string
	IsLogout    bool
	Blacklisted bool
	LoginCount  int64
	LastLogin   time.Time
	LogoutURL   string
}

// SlotRow 是一行存档位元数据（来自 saves.account_slots + role_saves）。
type SlotRow struct {
	SlotIndex int
	RoleID    string
	UserID    int64
	Active    bool
	HasSave   bool
	UpdatedAt time.Time
	SaveAt    time.Time
}

// SlotsState 是账号的存档位快照。
type SlotsState struct {
	SlotsBought int
	ActiveSlot  int
	ActiveUser  int64
	Rows        map[int]SlotRow
}

// SwitchResult 描述一次切换的结果。
type SwitchResult struct {
	Slot    int
	UserID  int64
	RoleID  string
	Changed bool
	HasSave bool
}

// PurchaseResult 描述一次存档位购买。
type PurchaseResult struct {
	Index       int
	SlotsBought int
	Price       int64
}

// Partition 是一个服务端分区。
type Partition struct {
	ID                  int64
	Name                string
	Title               string
	Description         string
	Channel             string
	Platform            string
	ChannelNum          int64
	IsOpen              string
	ShouldSelectMigrate bool
}

// GameTime 是某天的游戏时长累计。
type GameTime struct {
	Day          string
	TotalSeconds int64
	LastReport   int64
	Reports      int64
}

// NewRecord 是一条待落库的记录。
type NewRecord struct {
	Bucket  string
	Payload string
}

// EnsureAccount 幂等创建归档状态行。
func (s *Store) EnsureAccount(ctx context.Context, accountID string) error {
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO archive_accounts (account_id, created_at_ms, updated_at_ms)
		 VALUES (?, ?, ?)
		 ON CONFLICT(account_id) DO NOTHING`,
		accountID, now, now,
	)
	if err != nil {
		return fmt.Errorf("archive: ensuring account %s: %w", accountID, err)
	}
	return nil
}

// AccountState 读取账号级归档状态。
func (s *Store) AccountState(ctx context.Context, accountID string) (AccountState, error) {
	var (
		out       AccountState
		lastLogin int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id, partition_id, email, phone, bound_key, is_logout,
		        blacklisted, login_count, last_login_ms, logout_url
		 FROM archive_accounts WHERE account_id = ?`, accountID,
	).Scan(&out.AccountID, &out.PartitionID, &out.Email, &out.Phone, &out.BoundKey,
		&out.IsLogout, &out.Blacklisted, &out.LoginCount, &lastLogin, &out.LogoutURL)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountState{}, ErrAccountNotFound
	}
	if err != nil {
		return AccountState{}, fmt.Errorf("archive: reading account state %s: %w", accountID, err)
	}
	if lastLogin > 0 {
		out.LastLogin = time.UnixMilli(lastLogin).UTC()
	}
	return out, nil
}

// SetBlacklisted 维护登录黑名单；GM 工具接入后使用。
func (s *Store) SetBlacklisted(ctx context.Context, accountID string, blacklisted bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE archive_accounts SET blacklisted = ?, updated_at_ms = ? WHERE account_id = ?`,
		blacklisted, time.Now().UnixMilli(), accountID,
	)
	if err != nil {
		return fmt.Errorf("archive: setting blacklist for %s: %w", accountID, err)
	}
	return nil
}

// SeedSlot 在账号已有角色档但还没有存档位行时补出第 1 位。
// 与 account_archive.py 的 _seed 对齐：优先当前角色，其次第一个角色。
func (s *Store) SeedSlot(ctx context.Context, accountID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("archive: beginning slot seed: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM account_slots WHERE account_id = ?`, accountID,
	).Scan(&count); err != nil {
		return fmt.Errorf("archive: counting slots: %w", err)
	}
	if count > 0 {
		return nil
	}

	var activeUser int64
	err = tx.QueryRowContext(ctx,
		`SELECT active_userid FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&activeUser)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAccountNotFound
	}
	if err != nil {
		return fmt.Errorf("archive: reading active role: %w", err)
	}
	if activeUser <= 0 {
		return nil
	}

	roleID, err := roleIDForUser(ctx, tx, accountID, activeUser)
	if err != nil {
		return err
	}
	if roleID == "" {
		// active_userid 不属于本账号（或还没有角色）时不要播种，
		// 避免把别的账号的角色挂进本地存档位。
		return nil
	}
	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms)
		 VALUES (?, 1, ?, ?, 1, ?)
		 ON CONFLICT(account_id, slot_index) DO NOTHING`,
		accountID, roleID, activeUser, now,
	); err != nil {
		return fmt.Errorf("archive: seeding slot 1: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("archive: committing slot seed: %w", err)
	}
	return nil
}

// Slots 返回账号的存档位快照。
func (s *Store) Slots(ctx context.Context, accountID string) (SlotsState, error) {
	var out SlotsState
	err := s.db.QueryRowContext(ctx,
		`SELECT slots_bought, active_userid FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&out.SlotsBought, &out.ActiveUser)
	if errors.Is(err, sql.ErrNoRows) {
		return SlotsState{}, ErrAccountNotFound
	}
	if err != nil {
		return SlotsState{}, fmt.Errorf("archive: reading account slots: %w", err)
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT s.slot_index, s.role_id, s.userid, s.active,
		        CASE WHEN r.role_id IS NULL THEN 0 ELSE 1 END,
		        COALESCE(r.userid, 0), s.updated_at_ms, COALESCE(r.updated_at_ms, 0)
		 FROM account_slots s
		 LEFT JOIN role_saves r
		        ON r.account_id = s.account_id AND r.role_id = s.role_id AND s.role_id <> ''
		 WHERE s.account_id = ?
		 ORDER BY s.slot_index`, accountID,
	)
	if err != nil {
		return SlotsState{}, fmt.Errorf("archive: listing slots: %w", err)
	}
	defer rows.Close()

	out.Rows = make(map[int]SlotRow)
	for rows.Next() {
		var (
			row       SlotRow
			saveUID   int64
			updatedMS int64
			saveMS    int64
			hasSave   int
		)
		if err := rows.Scan(&row.SlotIndex, &row.RoleID, &row.UserID, &row.Active,
			&hasSave, &saveUID, &updatedMS, &saveMS); err != nil {
			return SlotsState{}, fmt.Errorf("archive: scanning slot: %w", err)
		}
		row.HasSave = hasSave == 1
		if row.UserID == 0 {
			row.UserID = saveUID
		}
		if updatedMS > 0 {
			row.UpdatedAt = time.UnixMilli(updatedMS).UTC()
		}
		if saveMS > 0 {
			row.SaveAt = time.UnixMilli(saveMS).UTC()
		}
		out.Rows[row.SlotIndex] = row
		if row.Active {
			out.ActiveSlot = row.SlotIndex
		}
		if row.SlotIndex > out.SlotsBought {
			out.SlotsBought = row.SlotIndex
		}
	}
	if err := rows.Err(); err != nil {
		return SlotsState{}, fmt.Errorf("archive: iterating slots: %w", err)
	}
	if out.SlotsBought < 1 {
		out.SlotsBought = 1
	}
	return out, nil
}

// HasRoleSave 报告该 userid 是否已有角色档。
func (s *Store) HasRoleSave(ctx context.Context, accountID string, userID int64) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM role_saves WHERE account_id = ? AND userid = ?`,
		accountID, userID,
	).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("archive: checking role save: %w", err)
	}
	return count > 0, nil
}

// PurchaseSlot 开启下一个存档位；价格由商店模块扣款，这里只改配额。
func (s *Store) PurchaseSlot(ctx context.Context, accountID string) (PurchaseResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PurchaseResult{}, fmt.Errorf("archive: beginning slot purchase: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var bought int
	err = tx.QueryRowContext(ctx,
		`SELECT slots_bought FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&bought)
	if errors.Is(err, sql.ErrNoRows) {
		return PurchaseResult{}, ErrAccountNotFound
	}
	if err != nil {
		return PurchaseResult{}, fmt.Errorf("archive: reading slots bought: %w", err)
	}
	var maxIndex int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(slot_index), 0) FROM account_slots WHERE account_id = ?`, accountID,
	).Scan(&maxIndex); err != nil {
		return PurchaseResult{}, fmt.Errorf("archive: reading highest slot: %w", err)
	}
	next := max(bought, maxIndex) + 1
	if next > MaxSlots {
		return PurchaseResult{}, ErrSlotsFull
	}
	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`UPDATE accounts SET slots_bought = ?, updated_at_ms = ? WHERE account_id = ?`,
		next, now, accountID,
	); err != nil {
		return PurchaseResult{}, fmt.Errorf("archive: updating slots bought: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms)
		 VALUES (?, ?, '', 0, 0, ?)
		 ON CONFLICT(account_id, slot_index) DO NOTHING`,
		accountID, next, now,
	); err != nil {
		return PurchaseResult{}, fmt.Errorf("archive: opening slot %d: %w", next, err)
	}
	if err := tx.Commit(); err != nil {
		return PurchaseResult{}, fmt.Errorf("archive: committing slot purchase: %w", err)
	}
	return PurchaseResult{Index: next, SlotsBought: next, Price: SlotPrice}, nil
}

// SwitchSlot 原子切换 active 存档位指针：account_slots.active 与 accounts.active_userid
// 在同一个事务里更新，钱包账本按 role_id 分桶，无需搬迁。
func (s *Store) SwitchSlot(ctx context.Context, accountID string, slot int) (SwitchResult, error) {
	if slot < 1 || slot > MaxSlots {
		return SwitchResult{}, ErrInvalidSlot
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SwitchResult{}, fmt.Errorf("archive: beginning slot switch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	result, err := switchSlotTx(ctx, tx, accountID, slot)
	if err != nil {
		return SwitchResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return SwitchResult{}, fmt.Errorf("archive: committing slot switch: %w", err)
	}
	return result, nil
}

// SwitchToUser 把 active 指针切到拥有 userID 的存档位；没有匹配位时返回 found=false。
func (s *Store) SwitchToUser(ctx context.Context, accountID string, userID int64) (SwitchResult, bool, error) {
	var slot int
	err := s.db.QueryRowContext(ctx,
		`SELECT slot_index FROM account_slots
		 WHERE account_id = ? AND userid = ? AND role_id <> ''
		 ORDER BY slot_index LIMIT 1`, accountID, userID,
	).Scan(&slot)
	if errors.Is(err, sql.ErrNoRows) {
		return SwitchResult{}, false, nil
	}
	if err != nil {
		return SwitchResult{}, false, fmt.Errorf("archive: finding slot for user %d: %w", userID, err)
	}
	result, err := s.SwitchSlot(ctx, accountID, slot)
	if err != nil {
		return SwitchResult{}, true, err
	}
	return result, true, nil
}

func switchSlotTx(ctx context.Context, tx *sql.Tx, accountID string, slot int) (SwitchResult, error) {
	var bought int
	err := tx.QueryRowContext(ctx,
		`SELECT slots_bought FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&bought)
	if errors.Is(err, sql.ErrNoRows) {
		return SwitchResult{}, ErrAccountNotFound
	}
	if err != nil {
		return SwitchResult{}, fmt.Errorf("archive: reading slots bought: %w", err)
	}
	var highest int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(slot_index), 0) FROM account_slots WHERE account_id = ?`, accountID,
	).Scan(&highest); err != nil {
		return SwitchResult{}, fmt.Errorf("archive: reading highest slot: %w", err)
	}
	if highest > bought {
		bought = highest
	}
	if slot > bought {
		return SwitchResult{}, ErrSlotNotPurchased
	}

	var active int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(slot_index), 0) FROM account_slots
		 WHERE account_id = ? AND active = 1`, accountID,
	).Scan(&active); err != nil {
		return SwitchResult{}, fmt.Errorf("archive: reading active slot: %w", err)
	}

	var (
		row     SlotRow
		found   bool
		saveUID int64
	)
	err = tx.QueryRowContext(ctx,
		`SELECT s.role_id, s.userid,
		        CASE WHEN r.role_id IS NULL THEN 0 ELSE 1 END,
		        COALESCE(r.userid, 0)
		 FROM account_slots s
		 LEFT JOIN role_saves r
		        ON r.account_id = s.account_id AND r.role_id = s.role_id AND s.role_id <> ''
		 WHERE s.account_id = ? AND s.slot_index = ?`,
		accountID, slot,
	).Scan(&row.RoleID, &row.UserID, &row.HasSave, &saveUID)
	switch {
	case err == nil:
		found = true
	case errors.Is(err, sql.ErrNoRows):
		found = false
	default:
		return SwitchResult{}, fmt.Errorf("archive: reading target slot: %w", err)
	}
	row.SlotIndex = slot
	if !found {
		row.HasSave = false
	}
	if row.UserID == 0 {
		row.UserID = saveUID
	}

	if row.RoleID != "" {
		var duplicate int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM account_slots
			 WHERE account_id = ? AND slot_index <> ? AND role_id = ?`,
			accountID, slot, row.RoleID,
		).Scan(&duplicate); err != nil {
			return SwitchResult{}, fmt.Errorf("archive: checking duplicate role: %w", err)
		}
		if duplicate > 0 {
			return SwitchResult{}, ErrDuplicateSlotRole
		}
		owner, err := roleOwner(ctx, tx, accountID, row.RoleID)
		if err != nil {
			return SwitchResult{}, err
		}
		if !owner {
			return SwitchResult{}, ErrSlotRoleMismatch
		}
	}

	result := SwitchResult{
		Slot:    slot,
		UserID:  row.UserID,
		RoleID:  row.RoleID,
		HasSave: row.HasSave,
	}
	if active == slot {
		return result, nil
	}

	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`UPDATE account_slots SET active = 0, updated_at_ms = ? WHERE account_id = ?`,
		now, accountID,
	); err != nil {
		return SwitchResult{}, fmt.Errorf("archive: clearing active slots: %w", err)
	}
	if found {
		if _, err := tx.ExecContext(ctx,
			`UPDATE account_slots SET role_id = ?, userid = ?, active = 1, updated_at_ms = ?
			 WHERE account_id = ? AND slot_index = ?`,
			row.RoleID, row.UserID, now, accountID, slot,
		); err != nil {
			return SwitchResult{}, fmt.Errorf("archive: activating slot: %w", err)
		}
	} else {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO account_slots (account_id, slot_index, role_id, userid, active, updated_at_ms)
			 VALUES (?, ?, ?, ?, 1, ?)`,
			accountID, slot, row.RoleID, row.UserID, now,
		); err != nil {
			return SwitchResult{}, fmt.Errorf("archive: creating active slot: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE accounts SET active_userid = ?, updated_at_ms = ? WHERE account_id = ?`,
		row.UserID, now, accountID,
	); err != nil {
		return SwitchResult{}, fmt.Errorf("archive: updating active role: %w", err)
	}
	result.Changed = true
	return result, nil
}

func roleOwner(ctx context.Context, tx *sql.Tx, accountID, roleID string) (bool, error) {
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT account_id FROM account_roles WHERE role_id = ?`, roleID).Scan(&owner)
	switch {
	case err == nil:
		return owner == accountID, nil
	case errors.Is(err, sql.ErrNoRows):
		var count int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM role_saves WHERE account_id = ? AND role_id = ?`,
			accountID, roleID,
		).Scan(&count); err != nil {
			return false, fmt.Errorf("archive: checking role save ownership: %w", err)
		}
		return count > 0, nil
	default:
		return false, fmt.Errorf("archive: reading role owner: %w", err)
	}
}

func roleIDForUser(ctx context.Context, tx *sql.Tx, accountID string, userID int64) (string, error) {
	var roleID string
	err := tx.QueryRowContext(ctx,
		`SELECT role_id FROM role_saves WHERE account_id = ? AND userid = ? LIMIT 1`,
		accountID, userID,
	).Scan(&roleID)
	if err == nil {
		return roleID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("archive: reading role save: %w", err)
	}
	err = tx.QueryRowContext(ctx,
		`SELECT role_id FROM account_roles WHERE account_id = ? AND userid = ?`,
		accountID, userID,
	).Scan(&roleID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("archive: reading role id: %w", err)
	}
	return roleID, nil
}

// Partitions 返回服务端分区列表。
func (s *Store) Partitions(ctx context.Context) ([]Partition, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, partition_name, partition_title, partition_desc, channel, platform,
		        channel_num, is_open, should_select_migrate
		 FROM archive_partitions ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("archive: listing partitions: %w", err)
	}
	defer rows.Close()

	var out []Partition
	for rows.Next() {
		var p Partition
		if err := rows.Scan(&p.ID, &p.Name, &p.Title, &p.Description, &p.Channel,
			&p.Platform, &p.ChannelNum, &p.IsOpen, &p.ShouldSelectMigrate); err != nil {
			return nil, fmt.Errorf("archive: scanning partition: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("archive: iterating partitions: %w", err)
	}
	return out, nil
}

// Partition 读取一个分区；不存在返回 found=false。
func (s *Store) Partition(ctx context.Context, id int64) (Partition, bool, error) {
	var p Partition
	err := s.db.QueryRowContext(ctx,
		`SELECT id, partition_name, partition_title, partition_desc, channel, platform,
		        channel_num, is_open, should_select_migrate
		 FROM archive_partitions WHERE id = ?`, id,
	).Scan(&p.ID, &p.Name, &p.Title, &p.Description, &p.Channel,
		&p.Platform, &p.ChannelNum, &p.IsOpen, &p.ShouldSelectMigrate)
	if errors.Is(err, sql.ErrNoRows) {
		return Partition{}, false, nil
	}
	if err != nil {
		return Partition{}, false, fmt.Errorf("archive: reading partition %d: %w", id, err)
	}
	return p, true, nil
}

// SetPartition 记录账号的分区并追加切换历史（保留最近 50 条）。
func (s *Store) SetPartition(ctx context.Context, accountID string, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("archive: beginning partition switch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`UPDATE archive_accounts SET partition_id = ?, updated_at_ms = ? WHERE account_id = ?`,
		id, now, accountID,
	); err != nil {
		return fmt.Errorf("archive: updating partition: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO archive_partition_history (account_id, partition_id, created_at_ms)
		 VALUES (?, ?, ?)`, accountID, id, now,
	); err != nil {
		return fmt.Errorf("archive: recording partition history: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM archive_partition_history
		 WHERE account_id = ? AND id NOT IN (
		     SELECT id FROM archive_partition_history
		     WHERE account_id = ? ORDER BY id DESC LIMIT 50)`,
		accountID, accountID,
	); err != nil {
		return fmt.Errorf("archive: trimming partition history: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("archive: committing partition switch: %w", err)
	}
	return nil
}

// ClearPartition 清除账号的分区记录并返回原分区 id。
func (s *Store) ClearPartition(ctx context.Context, accountID string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("archive: beginning partition clear: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var old int64
	if err := tx.QueryRowContext(ctx,
		`SELECT partition_id FROM archive_accounts WHERE account_id = ?`, accountID,
	).Scan(&old); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("archive: reading partition: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE archive_accounts SET partition_id = 0, updated_at_ms = ? WHERE account_id = ?`,
		time.Now().UnixMilli(), accountID,
	); err != nil {
		return 0, fmt.Errorf("archive: clearing partition: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM archive_partition_history WHERE account_id = ?`, accountID,
	); err != nil {
		return 0, fmt.Errorf("archive: clearing partition history: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("archive: committing partition clear: %w", err)
	}
	return old, nil
}

// RecordLogin 记录一次成功登录。
func (s *Store) RecordLogin(ctx context.Context, accountID string, userID int64, day string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("archive: beginning login record: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`UPDATE archive_accounts
		 SET login_count = login_count + 1, last_login_ms = ?, updated_at_ms = ?
		 WHERE account_id = ?`, now, now, accountID,
	); err != nil {
		return fmt.Errorf("archive: recording login: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO archive_login_days (account_id, day, count)
		 VALUES (?, ?, 1)
		 ON CONFLICT(account_id, day) DO UPDATE SET count = count + 1`,
		accountID, day,
	); err != nil {
		return fmt.Errorf("archive: recording login day: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("archive: committing login record: %w", err)
	}
	return nil
}

// IssueVerifyCode 写入或覆盖一个验证码；send_verify_code 模块接入后调用。
func (s *Store) IssueVerifyCode(ctx context.Context, key, code string, ttl time.Duration) error {
	key = strings.ToLower(strings.TrimSpace(key))
	if key == "" || code == "" {
		return errors.New("archive: empty verification code key or value")
	}
	now := time.Now()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO archive_verify_codes (bind_key, code, expires_at_ms, created_at_ms)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(bind_key) DO UPDATE SET
		     code = excluded.code, expires_at_ms = excluded.expires_at_ms,
		     created_at_ms = excluded.created_at_ms`,
		key, code, now.Add(ttl).UnixMilli(), now.UnixMilli(),
	)
	if err != nil {
		return fmt.Errorf("archive: issuing verification code: %w", err)
	}
	return nil
}

// ConsumeVerifyCode 校验并一次性消费验证码。
func (s *Store) ConsumeVerifyCode(ctx context.Context, key, code string) error {
	key = strings.ToLower(strings.TrimSpace(key))
	var (
		realCode string
		expires  int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT code, expires_at_ms FROM archive_verify_codes WHERE bind_key = ?`, key,
	).Scan(&realCode, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrVerifyCodeMissing
	}
	if err != nil {
		return fmt.Errorf("archive: reading verification code: %w", err)
	}
	if expires > 0 && time.Now().UnixMilli() > expires {
		return ErrVerifyCodeExpired
	}
	if realCode != code {
		return ErrVerifyCodeMismatch
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM archive_verify_codes WHERE bind_key = ?`, key,
	); err != nil {
		return fmt.Errorf("archive: consuming verification code: %w", err)
	}
	return nil
}

// LoginDevice 绑定邮箱/手机到当前设备，并清除登出标记。
func (s *Store) LoginDevice(ctx context.Context, accountID, sendType, key string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("archive: beginning device login: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	normalized := strings.ToLower(strings.TrimSpace(key))
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO archive_bindings (bind_key, account_id, created_at_ms, updated_at_ms)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(bind_key) DO UPDATE SET
		     account_id = excluded.account_id, updated_at_ms = excluded.updated_at_ms`,
		normalized, accountID, now, now,
	); err != nil {
		return fmt.Errorf("archive: binding device key: %w", err)
	}
	var query string
	if sendType == "phone" {
		query = `UPDATE archive_accounts
		         SET phone = ?, bound_key = ?, is_logout = 0, updated_at_ms = ?
		         WHERE account_id = ?`
	} else {
		query = `UPDATE archive_accounts
		         SET email = ?, bound_key = ?, is_logout = 0, updated_at_ms = ?
		         WHERE account_id = ?`
	}
	if _, err := tx.ExecContext(ctx, query, key, normalized, now, accountID); err != nil {
		return fmt.Errorf("archive: recording device login: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("archive: committing device login: %w", err)
	}
	return nil
}

// LogoutDevice 清除登出标记；key 非空时同时解绑该设备。
func (s *Store) LogoutDevice(ctx context.Context, accountID, key string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("archive: beginning device logout: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if key != "" {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM archive_bindings WHERE bind_key = ? AND account_id = ?`,
			strings.ToLower(strings.TrimSpace(key)), accountID,
		); err != nil {
			return fmt.Errorf("archive: unbinding device: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE archive_accounts
		 SET is_logout = 1, bound_key = '', updated_at_ms = ?
		 WHERE account_id = ?`, time.Now().UnixMilli(), accountID,
	); err != nil {
		return fmt.Errorf("archive: recording device logout: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("archive: committing device logout: %w", err)
	}
	return nil
}

// AddRecords 追加记录并累加计数器，返回每个桶的最新总数。
func (s *Store) AddRecords(ctx context.Context, accountID string, records []NewRecord) (map[string]int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("archive: beginning record insert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UnixMilli()
	buckets := make(map[string]struct{}, len(records))
	for _, record := range records {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO archive_records (account_id, bucket, payload, created_at_ms)
			 VALUES (?, ?, ?, ?)`, accountID, record.Bucket, record.Payload, now,
		); err != nil {
			return nil, fmt.Errorf("archive: inserting record: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO archive_counters (account_id, bucket, value)
			 VALUES (?, ?, 1)
			 ON CONFLICT(account_id, bucket) DO UPDATE SET value = value + 1`,
			accountID, record.Bucket,
		); err != nil {
			return nil, fmt.Errorf("archive: incrementing counter: %w", err)
		}
		buckets[record.Bucket] = struct{}{}
	}
	out := make(map[string]int, len(buckets))
	for bucket := range buckets {
		var count int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM archive_records WHERE account_id = ? AND bucket = ?`,
			accountID, bucket,
		).Scan(&count); err != nil {
			return nil, fmt.Errorf("archive: counting records: %w", err)
		}
		out[bucket] = count
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("archive: committing record insert: %w", err)
	}
	return out, nil
}

// ClearBucket 清空一个桶的记录与计数；act 为空时清空全部。
func (s *Store) ClearBucket(ctx context.Context, accountID, act string) (int, int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("archive: beginning record clear: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		records int
		counter int64
	)
	if act == "" {
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM archive_records WHERE account_id = ?`, accountID,
		).Scan(&records); err != nil {
			return 0, 0, fmt.Errorf("archive: counting records: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM archive_records WHERE account_id = ?`, accountID,
		); err != nil {
			return 0, 0, fmt.Errorf("archive: clearing records: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM archive_counters WHERE account_id = ?`, accountID,
		); err != nil {
			return 0, 0, fmt.Errorf("archive: clearing counters: %w", err)
		}
	} else {
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM archive_records WHERE account_id = ? AND bucket = ?`,
			accountID, act,
		).Scan(&records); err != nil {
			return 0, 0, fmt.Errorf("archive: counting bucket: %w", err)
		}
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(value, 0) FROM archive_counters WHERE account_id = ? AND bucket = ?`,
			accountID, act,
		).Scan(&counter); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, 0, fmt.Errorf("archive: reading counter: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM archive_records WHERE account_id = ? AND bucket = ?`,
			accountID, act,
		); err != nil {
			return 0, 0, fmt.Errorf("archive: clearing bucket: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO archive_counters (account_id, bucket, value) VALUES (?, ?, 0)
			 ON CONFLICT(account_id, bucket) DO UPDATE SET value = 0`,
			accountID, act,
		); err != nil {
			return 0, 0, fmt.Errorf("archive: zeroing counter: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("archive: committing record clear: %w", err)
	}
	return records, counter, nil
}

// DeleteBucket 删除一个桶的整桶记录与计数（Python del_all_data 语义）。
func (s *Store) DeleteBucket(ctx context.Context, accountID, bucket string) (int, int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("archive: beginning bucket delete: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		records int
		counter int64
	)
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM archive_records WHERE account_id = ? AND bucket = ?`,
		accountID, bucket,
	).Scan(&records); err != nil {
		return 0, 0, fmt.Errorf("archive: counting bucket: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(value, 0) FROM archive_counters WHERE account_id = ? AND bucket = ?`,
		accountID, bucket,
	).Scan(&counter); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, fmt.Errorf("archive: reading counter: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM archive_records WHERE account_id = ? AND bucket = ?`, accountID, bucket,
	); err != nil {
		return 0, 0, fmt.Errorf("archive: deleting bucket records: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM archive_counters WHERE account_id = ? AND bucket = ?`, accountID, bucket,
	); err != nil {
		return 0, 0, fmt.Errorf("archive: deleting bucket counter: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("archive: committing bucket delete: %w", err)
	}
	return records, counter, nil
}

// DeleteByType 摘掉所有桶中命中 act/type/id 的记录（桶本身保留）。
func (s *Store) DeleteByType(ctx context.Context, accountID, typ string) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("archive: beginning typed delete: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	ids, err := matchingRecords(ctx, tx, accountID, func(bucket, payload string) bool {
		if bucket == typ {
			return true
		}
		var obj map[string]any
		if json.Unmarshal([]byte(payload), &obj) != nil {
			return false
		}
		return stringField(obj, "act") == typ ||
			stringField(obj, "type") == typ ||
			stringField(obj, "id") == typ
	})
	if err != nil {
		return 0, err
	}
	if err := deleteRecords(ctx, tx, ids); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO archive_counters (account_id, bucket, value) VALUES (?, ?, 0)
		 ON CONFLICT(account_id, bucket) DO UPDATE SET value = 0`,
		accountID, typ,
	); err != nil {
		return 0, fmt.Errorf("archive: zeroing type counter: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("archive: committing typed delete: %w", err)
	}
	return len(ids), nil
}

// ClearShopRecords 清除某商店/活动的兑换记录。
func (s *Store) ClearShopRecords(ctx context.Context, accountID, shop string) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("archive: beginning shop clear: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	keys := map[string]struct{}{shop: {}, "shop:" + shop: {}, "shop_" + shop: {}}
	ids, err := matchingRecords(ctx, tx, accountID, func(bucket, payload string) bool {
		if _, ok := keys[bucket]; ok {
			return true
		}
		var obj map[string]any
		if json.Unmarshal([]byte(payload), &obj) != nil {
			return false
		}
		return stringField(obj, "shop_id") == shop
	})
	if err != nil {
		return 0, err
	}
	if err := deleteRecords(ctx, tx, ids); err != nil {
		return 0, err
	}
	for key := range keys {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO archive_counters (account_id, bucket, value) VALUES (?, ?, 0)
			 ON CONFLICT(account_id, bucket) DO UPDATE SET value = 0`,
			accountID, key,
		); err != nil {
			return 0, fmt.Errorf("archive: zeroing shop counter: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("archive: committing shop clear: %w", err)
	}
	return len(ids), nil
}

type recordRow struct {
	id     int64
	bucket string
	body   string
}

func matchingRecords(ctx context.Context, tx *sql.Tx, accountID string, match func(bucket, payload string) bool) ([]int64, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT id, bucket, payload FROM archive_records WHERE account_id = ?`, accountID,
	)
	if err != nil {
		return nil, fmt.Errorf("archive: reading records: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var row recordRow
		if err := rows.Scan(&row.id, &row.bucket, &row.body); err != nil {
			return nil, fmt.Errorf("archive: scanning record: %w", err)
		}
		if match(row.bucket, row.body) {
			ids = append(ids, row.id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("archive: iterating records: %w", err)
	}
	return ids, nil
}

func deleteRecords(ctx context.Context, tx *sql.Tx, ids []int64) error {
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM archive_records WHERE id = ?`, id); err != nil {
			return fmt.Errorf("archive: deleting record %d: %w", id, err)
		}
	}
	return nil
}

func stringField(obj map[string]any, key string) string {
	value, ok := obj[key]
	if !ok {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return fmt.Sprint(value)
}

// AddGameTime 记录当日累计游戏时长（取最大值），返回最新累计。
func (s *Store) AddGameTime(ctx context.Context, accountID, day string, report int64) (GameTime, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GameTime{}, fmt.Errorf("archive: beginning gametime record: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		out     GameTime
		existed bool
	)
	err = tx.QueryRowContext(ctx,
		`SELECT day, total_seconds, last_report, reports
		 FROM archive_game_time WHERE account_id = ? AND day = ?`, accountID, day,
	).Scan(&out.Day, &out.TotalSeconds, &out.LastReport, &out.Reports)
	switch {
	case err == nil:
		existed = true
	case errors.Is(err, sql.ErrNoRows):
	default:
		return GameTime{}, fmt.Errorf("archive: reading gametime: %w", err)
	}
	if existed {
		out.TotalSeconds = max(out.TotalSeconds, report)
		out.LastReport = report
		out.Reports++
		if _, err := tx.ExecContext(ctx,
			`UPDATE archive_game_time SET total_seconds = ?, last_report = ?, reports = ?
			 WHERE account_id = ? AND day = ?`,
			out.TotalSeconds, out.LastReport, out.Reports, accountID, day,
		); err != nil {
			return GameTime{}, fmt.Errorf("archive: updating gametime: %w", err)
		}
	} else {
		out = GameTime{Day: day, TotalSeconds: report, LastReport: report, Reports: 1}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO archive_game_time (account_id, day, total_seconds, last_report, reports)
			 VALUES (?, ?, ?, ?, 1)`,
			accountID, day, out.TotalSeconds, out.LastReport,
		); err != nil {
			return GameTime{}, fmt.Errorf("archive: inserting gametime: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return GameTime{}, fmt.Errorf("archive: committing gametime: %w", err)
	}
	return out, nil
}

// SetProductMark 幂等记录一个活动标记。
func (s *Store) SetProductMark(ctx context.Context, accountID, activityID, key string) error {
	markKey := activityID
	if markKey == "" {
		markKey = key
	}
	now := time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO archive_product_marks (account_id, mark_key, activity_id, key_value, created_at_ms)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(account_id, mark_key) DO UPDATE SET
		     activity_id = excluded.activity_id, key_value = excluded.key_value,
		     created_at_ms = excluded.created_at_ms`,
		accountID, markKey, activityID, key, now,
	)
	if err != nil {
		return fmt.Errorf("archive: recording product mark: %w", err)
	}
	return nil
}

// FindAccountByEmail 按邮箱查账号；用于后续 migrate_to_new_package。
func (s *Store) FindAccountByEmail(ctx context.Context, email string) (string, bool, error) {
	var accountID string
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id FROM archive_accounts WHERE lower(email) = lower(?) LIMIT 1`,
		strings.TrimSpace(email),
	).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("archive: finding account by email: %w", err)
	}
	return accountID, true, nil
}
