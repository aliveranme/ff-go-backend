package account

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

// EnsureAccount 幂等创建账号。
func (s *Store) EnsureAccount(ctx context.Context, accountID, channel string) error {
	_, err := s.EnsureAccountRecord(ctx, accountID, channel, "")
	return err
}

// EnsureAccountRecord creates or updates an account and returns its stable
// public cid. cid mirrors rowid so it is monotonic even when account_id is an
// opaque UUID; the transaction keeps concurrent first logins from racing on
// the unique index.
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
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO accounts (account_id, channel, platform, created_at_ms, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(account_id) DO UPDATE SET
		   channel = CASE WHEN excluded.channel <> '' THEN excluded.channel ELSE accounts.channel END,
		   platform = CASE WHEN excluded.platform <> '' THEN excluded.platform ELSE accounts.platform END,
		   updated_at_ms = excluded.updated_at_ms`,
		accountID, channel, platform, now, now,
	); err != nil {
		return Account{}, fmt.Errorf("account: ensuring account %s: %w", accountID, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE accounts SET cid = rowid WHERE account_id = ? AND (cid IS NULL OR cid = 0)`,
		accountID,
	); err != nil {
		return Account{}, fmt.Errorf("account: assigning cid %s: %w", accountID, err)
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
	now := time.Now().UnixMilli()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO account_roles (account_id, role_id, name, created_at_ms, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?)`,
		accountID, uuid.New().String(), name, now, now,
	)
	if err != nil {
		return 0, fmt.Errorf("account: creating role for %s: %w", accountID, err)
	}
	userID, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("account: reading new userid: %w", err)
	}
	if err := s.SetActiveRole(ctx, accountID, userID); err != nil {
		return 0, err
	}
	return userID, nil
}

// DeleteRole 用于保存失败时回收半成品角色。
func (s *Store) DeleteRole(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM account_roles WHERE userid = ?`, userID)
	if err != nil {
		return fmt.Errorf("account: deleting role %d: %w", userID, err)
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
