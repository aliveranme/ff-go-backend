package miscsystems

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Store 持久化账号级绑定信息与验证码。
//
// 官方把这两类数据放在 tbl_game_user（email/phone/isBind/is_logout/auth）和
// Redis（fzjh:verify:<type>:<key>）。本包不跨模块写 archive/account 的表，
// 因此用独立的 misc_* 表保存，绑定语义按官方 LoginController/UserController
// 逐条复刻。
type Store struct{ db *sql.DB }

// NewStore 构造存储。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Binding 是一个账号的设备绑定状态。
type Binding struct {
	AccountID string
	Email     string
	Phone     string
	IsBind    int64
	IsLogout  int64
	Auth      int64
	DeviceKey string
}

// Ready 报告存储是否可用。
func (s *Store) Ready() bool { return s != nil && s.db != nil }

func (s *Store) nowMS() int64 { return time.Now().UnixMilli() }

// Get 读取账号绑定状态，不存在时按官方新号默认值建行：
// email 必须是字符串 "0"（Account.lua:245），phone 是数字 0。
func (s *Store) Get(ctx context.Context, accountID string) (Binding, error) {
	if !s.Ready() {
		return Binding{}, errors.New("miscsystems: binding store not configured")
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return Binding{}, errors.New("miscsystems: empty account id")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO misc_bindings (account_id, email, phone, is_bind, is_logout, auth, device_key, updated_at_ms)
		 VALUES (?, '0', '', 0, 0, 0, '', ?)
		 ON CONFLICT(account_id) DO NOTHING`,
		accountID, s.nowMS(),
	); err != nil {
		return Binding{}, fmt.Errorf("miscsystems: ensuring binding row %s: %w", accountID, err)
	}
	return s.read(ctx, s.db, accountID)
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) read(ctx context.Context, q queryer, accountID string) (Binding, error) {
	var b Binding
	err := q.QueryRowContext(ctx,
		`SELECT account_id, email, phone, is_bind, is_logout, auth, device_key
		 FROM misc_bindings WHERE account_id = ?`, accountID,
	).Scan(&b.AccountID, &b.Email, &b.Phone, &b.IsBind, &b.IsLogout, &b.Auth, &b.DeviceKey)
	if err != nil {
		return Binding{}, fmt.Errorf("miscsystems: reading binding %s: %w", accountID, err)
	}
	return b, nil
}

// Mutate 在单个事务里读取并更新绑定状态；回调返回错误时不做任何写入。
func (s *Store) Mutate(ctx context.Context, accountID string, fn func(tx *sql.Tx, b *Binding) error) (Binding, error) {
	if !s.Ready() {
		return Binding{}, errors.New("miscsystems: binding store not configured")
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return Binding{}, errors.New("miscsystems: empty account id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Binding{}, fmt.Errorf("miscsystems: beginning binding update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO misc_bindings (account_id, email, phone, is_bind, is_logout, auth, device_key, updated_at_ms)
		 VALUES (?, '0', '', 0, 0, 0, '', ?)
		 ON CONFLICT(account_id) DO NOTHING`,
		accountID, s.nowMS(),
	); err != nil {
		return Binding{}, fmt.Errorf("miscsystems: ensuring binding row %s: %w", accountID, err)
	}
	b, err := s.read(ctx, tx, accountID)
	if err != nil {
		return Binding{}, err
	}
	if err := fn(tx, &b); err != nil {
		return Binding{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE misc_bindings SET email = ?, phone = ?, is_bind = ?, is_logout = ?, auth = ?, device_key = ?, updated_at_ms = ?
		 WHERE account_id = ?`,
		b.Email, b.Phone, b.IsBind, b.IsLogout, b.Auth, b.DeviceKey, s.nowMS(), accountID,
	); err != nil {
		return Binding{}, fmt.Errorf("miscsystems: updating binding %s: %w", accountID, err)
	}
	if err := tx.Commit(); err != nil {
		return Binding{}, fmt.Errorf("miscsystems: committing binding %s: %w", accountID, err)
	}
	return b, nil
}

// EmailBound 报告 email 是否已被其它账号绑定（官方 checkIsBind：isBind='Y'）。
func (s *Store) EmailBound(ctx context.Context, email, excludeAccount string) (bool, error) {
	if !s.Ready() {
		return false, errors.New("miscsystems: binding store not configured")
	}
	var one int64
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM misc_bindings
		 WHERE email = ? AND is_bind = 1 AND account_id <> ? LIMIT 1`,
		strings.TrimSpace(email), strings.TrimSpace(excludeAccount),
	).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("miscsystems: checking email binding: %w", err)
	}
}

// PhoneBound 报告 phone 是否已被其它账号绑定。
func (s *Store) PhoneBound(ctx context.Context, phone, excludeAccount string) (bool, error) {
	if !s.Ready() {
		return false, errors.New("miscsystems: binding store not configured")
	}
	var one int64
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM misc_bindings
		 WHERE phone = ? AND phone <> '' AND account_id <> ? LIMIT 1`,
		strings.TrimSpace(phone), strings.TrimSpace(excludeAccount),
	).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("miscsystems: checking phone binding: %w", err)
	}
}

// AccountExists 报告账号是否有角色档或账号行，供官方 get_bind_info 的
// “找不到帐号” errcode 1 使用。
func (s *Store) AccountExists(ctx context.Context, accountID string) (bool, error) {
	if !s.Ready() {
		return false, errors.New("miscsystems: binding store not configured")
	}
	var one int64
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM role_saves WHERE account_id = ? LIMIT 1`, accountID,
	).Scan(&one)
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("miscsystems: checking account %s: %w", accountID, err)
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT 1 FROM accounts WHERE account_id = ? LIMIT 1`, accountID,
	).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case strings.Contains(err.Error(), "no such table"):
		// account 模块未启用（例如单测只跑 saves）时按“账号不存在”处理。
		return false, nil
	default:
		return false, fmt.Errorf("miscsystems: checking account %s: %w", accountID, err)
	}
}

// IssueCode 写入或覆盖一个验证码（官方 RedisCache::setVerifyCode）。
func (s *Store) IssueCode(ctx context.Context, purpose, key, code string, expiresAt time.Time) error {
	if !s.Ready() {
		return errors.New("miscsystems: binding store not configured")
	}
	purpose = strings.TrimSpace(purpose)
	key = strings.ToLower(strings.TrimSpace(key))
	if purpose == "" || key == "" || code == "" {
		return errors.New("miscsystems: empty verification code field")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO misc_verify_codes (purpose, send_key, code, expires_at_ms)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(purpose, send_key) DO UPDATE SET code = excluded.code, expires_at_ms = excluded.expires_at_ms`,
		purpose, key, code, expiresAt.UnixMilli(),
	); err != nil {
		return fmt.Errorf("miscsystems: storing verification code: %w", err)
	}
	return nil
}

// Code 返回验证码；不存在或已过期时 found=false（并顺手删掉过期行）。
func (s *Store) Code(ctx context.Context, purpose, key string, now time.Time) (string, bool, error) {
	if !s.Ready() {
		return "", false, errors.New("miscsystems: binding store not configured")
	}
	purpose = strings.TrimSpace(purpose)
	key = strings.ToLower(strings.TrimSpace(key))
	var code string
	var expiresMS int64
	err := s.db.QueryRowContext(ctx,
		`SELECT code, expires_at_ms FROM misc_verify_codes WHERE purpose = ? AND send_key = ?`,
		purpose, key,
	).Scan(&code, &expiresMS)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("miscsystems: reading verification code: %w", err)
	}
	if expiresMS > 0 && now.UnixMilli() > expiresMS {
		_ = s.DeleteCode(ctx, purpose, key)
		return "", false, nil
	}
	return code, true, nil
}

// DeleteCode 删除已使用的验证码。
func (s *Store) DeleteCode(ctx context.Context, purpose, key string) error {
	if !s.Ready() {
		return errors.New("miscsystems: binding store not configured")
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM misc_verify_codes WHERE purpose = ? AND send_key = ?`,
		strings.TrimSpace(purpose), strings.ToLower(strings.TrimSpace(key)),
	)
	if err != nil {
		return fmt.Errorf("miscsystems: deleting verification code: %w", err)
	}
	return nil
}
