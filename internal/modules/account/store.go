package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"uuid"
)

// ErrRoleNotFound 表示 userid 不属于当前账号/不存在。
var ErrRoleNotFound = errors.New("account: role not found")

// Store 是账号与角色元数据的 SQLite 存储。
type Store struct{ db *sql.DB }

// Account is the account-level identity used by the login contract.
type Account struct {
	AccountID string
	CID       int64
	Channel   string
	Platform  string
	CreatedAt time.Time
	LastLogin time.Time
}

// Role is the role-level identity kept outside the client save document.
type Role struct {
	UserID    int64
	AccountID string
	RoleID    string
	Name      string
	CreatedAt time.Time
}

// NewStore 构造存储。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// UsedUITheme 返回账号当前装备的界面皮肤 uiId。
// 皮肤账在 inheritskin_theme（账号级），登录响应必须与 use_ui_theme 同源，
// 否则客户端退出重登时拿不到 usedUiId 会回落默认皮肤。
func (s *Store) UsedUITheme(ctx context.Context, accountID string) (string, error) {
	var uiID string
	err := s.db.QueryRowContext(ctx,
		`SELECT ui_id FROM inheritskin_theme WHERE account_id = ? AND is_used = 1 ORDER BY purchased_at_ms DESC LIMIT 1`,
		accountID).Scan(&uiID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such table") {
			return "", nil
		}
		return "", fmt.Errorf("account: reading used ui theme: %w", err)
	}
	return uiID, nil
}

// EnsureAccount 幂等创建账号。
func (s *Store) EnsureAccount(ctx context.Context, accountID, channel string) error {
	_, err := s.EnsureAccountRecord(ctx, accountID, channel, "")
	return err
}

// EnsureAccountRecord creates or updates an account and returns its stable
// public cid. New accounts receive a random 9-digit cid so local single-player
// identities do not collide with future online IDs; existing cids stay stable.
func (s *Store) EnsureAccountRecord(ctx context.Context, accountID, channel, platform string) (Account, error) {
	if accountID == "" {
		return Account{}, errors.New("account: empty account id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Account{}, fmt.Errorf("account: begin ensure %s: %w", accountID, err)
	}
	defer tx.Rollback()

	now := time.Now().UnixMilli()
	var existingCID int64
	lookupErr := tx.QueryRowContext(ctx,
		`SELECT cid FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&existingCID)
	switch {
	case errors.Is(lookupErr, sql.ErrNoRows):
		var insertErr error
		for attempt := 0; attempt < 16; attempt++ {
			cid, idErr := randomPublicID()
			if idErr != nil {
				return Account{}, idErr
			}
			_, insertErr = tx.ExecContext(ctx,
				`INSERT INTO accounts (account_id, cid, channel, platform, created_at_ms, updated_at_ms)
				 VALUES (?, ?, ?, ?, ?, ?)`,
				accountID, cid, channel, platform, now, now,
			)
			if insertErr == nil {
				existingCID = cid
				break
			}
			if !isUniqueConstraint(insertErr) {
				break
			}
		}
		if insertErr != nil {
			return Account{}, fmt.Errorf("account: creating account %s: %w", accountID, insertErr)
		}
	case lookupErr != nil:
		return Account{}, fmt.Errorf("account: reading account %s: %w", accountID, lookupErr)
	default:
		if _, err := tx.ExecContext(ctx,
			`UPDATE accounts SET
			   channel = CASE WHEN ? <> '' THEN ? ELSE channel END,
			   platform = CASE WHEN ? <> '' THEN ? ELSE platform END,
			   updated_at_ms = ?
			 WHERE account_id = ?`,
			channel, channel, platform, platform, now, accountID,
		); err != nil {
			return Account{}, fmt.Errorf("account: updating account %s: %w", accountID, err)
		}
		if existingCID == 0 {
			for attempt := 0; attempt < 16; attempt++ {
				cid, idErr := randomPublicID()
				if idErr != nil {
					return Account{}, idErr
				}
				_, err := tx.ExecContext(ctx,
					`UPDATE accounts SET cid = ? WHERE account_id = ? AND (cid IS NULL OR cid = 0)`,
					cid, accountID,
				)
				if err == nil {
					break
				}
				if !isUniqueConstraint(err) {
					return Account{}, fmt.Errorf("account: assigning cid %s: %w", accountID, err)
				}
			}
		}
	}
	var (
		acc       Account
		createdMS int64
		lastMS    int64
	)
	if err := tx.QueryRowContext(ctx,
		`SELECT account_id, cid, channel, platform, created_at_ms, last_login_ms
		   FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&acc.AccountID, &acc.CID, &acc.Channel, &acc.Platform, &createdMS, &lastMS); err != nil {
		return Account{}, fmt.Errorf("account: reading account %s: %w", accountID, err)
	}
	acc.CreatedAt = time.UnixMilli(createdMS)
	if lastMS > 0 {
		acc.LastLogin = time.UnixMilli(lastMS)
	}
	if err := tx.Commit(); err != nil {
		return Account{}, fmt.Errorf("account: commit ensure %s: %w", accountID, err)
	}
	return acc, nil
}

// Account returns a previously created account.
func (s *Store) Account(ctx context.Context, accountID string) (Account, error) {
	var (
		acc       Account
		createdMS int64
		lastMS    int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id, cid, channel, platform, created_at_ms, last_login_ms
		   FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&acc.AccountID, &acc.CID, &acc.Channel, &acc.Platform, &createdMS, &lastMS)
	if err != nil {
		return Account{}, fmt.Errorf("account: reading account %s: %w", accountID, err)
	}
	acc.CreatedAt = time.UnixMilli(createdMS)
	if lastMS > 0 {
		acc.LastLogin = time.UnixMilli(lastMS)
	}
	return acc, nil
}

// TouchAccount records the latest successful login.
func (s *Store) TouchAccount(ctx context.Context, accountID string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET last_login_ms = ? WHERE account_id = ?`,
		time.Now().UnixMilli(), accountID,
	); err != nil {
		return fmt.Errorf("account: touching account %s: %w", accountID, err)
	}
	return nil
}

// ActiveRoleInTx returns the account's active userid inside tx.
func (s *Store) ActiveRoleInTx(ctx context.Context, tx *sql.Tx, accountID string) (int64, error) {
	var userID int64
	err := tx.QueryRowContext(ctx,
		`SELECT active_userid FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("account: querying active role in tx: %w", err)
	}
	return userID, nil
}

// RoleInTx returns a role's metadata inside tx.
func (s *Store) RoleInTx(ctx context.Context, tx *sql.Tx, userID int64) (Role, error) {
	var (
		role      Role
		createdMS int64
	)
	err := tx.QueryRowContext(ctx,
		`SELECT userid, account_id, role_id, name, created_at_ms FROM account_roles WHERE userid = ?`,
		userID,
	).Scan(&role.UserID, &role.AccountID, &role.RoleID, &role.Name, &createdMS)
	switch {
	case err == nil:
		role.CreatedAt = time.UnixMilli(createdMS)
		return role, nil
	case errors.Is(err, sql.ErrNoRows):
		return Role{}, ErrRoleNotFound
	default:
		return Role{}, fmt.Errorf("account: reading role %d in tx: %w", userID, err)
	}
}

// Role returns a role's account ownership and creation metadata.
func (s *Store) Role(ctx context.Context, userID int64) (Role, error) {
	var (
		role      Role
		createdMS int64
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT userid, account_id, role_id, name, created_at_ms
		   FROM account_roles WHERE userid = ?`, userID,
	).Scan(&role.UserID, &role.AccountID, &role.RoleID, &role.Name, &createdMS)
	switch {
	case err == nil:
		role.CreatedAt = time.UnixMilli(createdMS)
		return role, nil
	case errors.Is(err, sql.ErrNoRows):
		return Role{}, ErrRoleNotFound
	default:
		return Role{}, fmt.Errorf("account: reading role %d: %w", userID, err)
	}
}

// CreateRole 分配新的 userid 并写入角色元数据。
func (s *Store) CreateRole(ctx context.Context, accountID, name string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("account: beginning role creation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	userID, err := s.CreateRoleInTx(ctx, tx, accountID, name)
	if err != nil {
		return 0, err
	}
	if err := s.SetActiveRoleInTx(ctx, tx, accountID, userID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("account: committing role creation: %w", err)
	}
	return userID, nil
}

// CreateRoleInTx 在调用方事务中分配随机 userid 并写入角色元数据。
func (s *Store) CreateRoleInTx(ctx context.Context, tx *sql.Tx, accountID, name string) (int64, error) {
	userID, _, err := s.CreateRoleRecordInTx(ctx, tx, accountID, name)
	return userID, err
}

// CreateRoleRecordInTx allocates a role and returns both its public userid and
// the internal role_id used by archive slots.
func (s *Store) CreateRoleRecordInTx(ctx context.Context, tx *sql.Tx, accountID, name string) (int64, string, error) {
	now := time.Now().UnixMilli()
	for attempt := 0; attempt < 16; attempt++ {
		userID, err := randomPublicID()
		if err != nil {
			return 0, "", err
		}
		roleID := uuid.New().String()
		res, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO account_roles (userid, account_id, role_id, name, created_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			userID, accountID, roleID, name, now, now,
		)
		if err != nil {
			return 0, "", fmt.Errorf("account: creating role for %s: %w", accountID, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return 0, "", fmt.Errorf("account: reading role insert attestation: %w", err)
		}
		if affected == 1 {
			return userID, roleID, nil
		}
	}
	return 0, "", fmt.Errorf("account: allocating unique userid for %s: exhausted attempts", accountID)
}

// Exists reports whether an account row has been created.
func (s *Store) Exists(ctx context.Context, accountID string) (bool, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM accounts WHERE account_id = ?)`, accountID,
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("account: checking account %s: %w", accountID, err)
	}
	return exists, nil
}

// Blacklisted reads archive_accounts.blacklisted when that table exists.
func (s *Store) Blacklisted(ctx context.Context, accountID string) (bool, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'archive_accounts')`,
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("account: checking blacklist table: %w", err)
	}
	if !exists {
		return false, nil
	}
	var black int
	err := s.db.QueryRowContext(ctx,
		`SELECT blacklisted FROM archive_accounts WHERE account_id = ?`, accountID,
	).Scan(&black)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("account: reading blacklist: %w", err)
	}
	return black != 0, nil
}

// BackupRoleInTx archives a role before it is replaced by create_role.
func (s *Store) BackupRoleInTx(ctx context.Context, tx *sql.Tx, accountID string, userID int64, roleID, name, reason string, document []byte) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO account_role_backups (account_id, userid, role_id, name, document, reason, created_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		accountID, userID, roleID, name, document, reason, time.Now().UnixMilli(),
	); err != nil {
		return fmt.Errorf("account: backing up role %d: %w", userID, err)
	}
	return nil
}

// DeleteRoleInTx removes a role from the live account_roles table (after backup).
func (s *Store) DeleteRoleInTx(ctx context.Context, tx *sql.Tx, accountID string, userID int64) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM account_roles WHERE account_id = ? AND userid = ?`, accountID, userID,
	); err != nil {
		return fmt.Errorf("account: deleting role %d: %w", userID, err)
	}
	return nil
}

// RaiseSlotsBoughtInTx ensures slots_bought covers slotIndex.
func (s *Store) RaiseSlotsBoughtInTx(ctx context.Context, tx *sql.Tx, accountID string, slotIndex int) error {
	if slotIndex < 1 || slotIndex > 5 {
		return fmt.Errorf("account: slot index %d out of range", slotIndex)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE accounts SET slots_bought = MAX(slots_bought, ?), updated_at_ms = ? WHERE account_id = ?`,
		slotIndex, time.Now().UnixMilli(), accountID,
	); err != nil {
		return fmt.Errorf("account: raising slots bought: %w", err)
	}
	return nil
}

// RoleAccount 返回 userid 所属账号。
func (s *Store) RoleAccount(ctx context.Context, userID int64) (string, error) {
	var accountID string
	err := s.db.QueryRowContext(ctx,
		`SELECT account_id FROM account_roles WHERE userid = ?`, userID,
	).Scan(&accountID)
	switch {
	case err == nil:
		return accountID, nil
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrRoleNotFound
	default:
		return "", fmt.Errorf("account: querying role %d: %w", userID, err)
	}
}

// SetActiveRole 记录账号当前角色。
func (s *Store) SetActiveRole(ctx context.Context, accountID string, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET active_userid = ?, updated_at_ms = ? WHERE account_id = ?`,
		userID, time.Now().UnixMilli(), accountID,
	)
	if err != nil {
		return fmt.Errorf("account: setting active role: %w", err)
	}
	return nil
}

// SetActiveRoleInTx 在调用方事务中记录账号当前角色。
func (s *Store) SetActiveRoleInTx(ctx context.Context, tx *sql.Tx, accountID string, userID int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE accounts SET active_userid = ?, updated_at_ms = ? WHERE account_id = ?`,
		userID, time.Now().UnixMilli(), accountID,
	)
	if err != nil {
		return fmt.Errorf("account: setting active role: %w", err)
	}
	return nil
}

// BeginTx 开启账号库事务，供跨模块原子操作使用。
func (s *Store) BeginTx(ctx context.Context) (*sql.Tx, error) {
	return s.db.BeginTx(ctx, nil)
}

// RoleName 返回角色元数据里的名字。
func (s *Store) RoleName(ctx context.Context, userID int64) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx,
		`SELECT name FROM account_roles WHERE userid = ?`, userID,
	).Scan(&name)
	switch {
	case err == nil:
		return name, nil
	case errors.Is(err, sql.ErrNoRows):
		return "", ErrRoleNotFound
	default:
		return "", fmt.Errorf("account: querying role name %d: %w", userID, err)
	}
}

// SetRoleName 覆盖角色元数据里的名字 (用于改名失败回滚)。
func (s *Store) SetRoleName(ctx context.Context, userID int64, name string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE account_roles SET name = ?, updated_at_ms = ? WHERE userid = ?`,
		name, time.Now().UnixMilli(), userID,
	)
	if err != nil {
		return fmt.Errorf("account: setting role name %d: %w", userID, err)
	}
	return nil
}

// StoredRoleNameTaken 检查存档正文里的 name 是否已被其它角色使用。
//
// 官方查的是 tbl_user.name (覆盖所有角色); 本服角色正文在 saves,
// account_roles.name 只覆盖建号/改过名的那部分, 所以改名时补扫一次
// role_saves.document。文档可能是裸对象或 [角色, ...尾巴] 数组。
func (s *Store) StoredRoleNameTaken(ctx context.Context, userID int64, name string) (bool, error) {
	var taken int
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM role_saves
			WHERE userid <> ? AND json_valid(document)
			  AND (
			      json_extract(document, '$.name') = ?
			      OR (json_type(document) = 'array'
			          AND json_extract(document, '$[0].name') = ?)
			  )
		)`, userID, name, name).Scan(&taken)
	if err != nil {
		return false, fmt.Errorf("account: scanning stored role names: %w", err)
	}
	return taken != 0, nil
}

// ClaimRoleName 仅当名字未被其它角色占用时写入, 返回是否抢到。
// 单条 UPDATE + NOT EXISTS 让"查重"和"改名"在同一次写入里完成,
// 避免两个请求同时通过查重。
func (s *Store) ClaimRoleName(ctx context.Context, userID int64, name string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE account_roles SET name = ?, updated_at_ms = ?
		 WHERE userid = ?
		   AND NOT EXISTS (
		       SELECT 1 FROM account_roles other
		       WHERE other.name = ? AND other.userid <> ?
		   )`,
		name, time.Now().UnixMilli(), userID, name, userID,
	)
	if err != nil {
		return false, fmt.Errorf("account: claiming role name %d: %w", userID, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("account: reading name claim result: %w", err)
	}
	return affected > 0, nil
}

// ActiveRole 返回账号当前角色；没有则 0。
func (s *Store) ActiveRole(ctx context.Context, accountID string) (int64, error) {
	var userID int64
	err := s.db.QueryRowContext(ctx,
		`SELECT active_userid FROM accounts WHERE account_id = ?`, accountID,
	).Scan(&userID)
	switch {
	case err == nil:
		return userID, nil
	case errors.Is(err, sql.ErrNoRows):
		return 0, nil
	default:
		return 0, fmt.Errorf("account: querying active role: %w", err)
	}
}
