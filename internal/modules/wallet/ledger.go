package wallet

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
	// MaxValue 与 fz_api/wallet.py 的 WALLET_VALUE_MAX 一致。
	MaxValue int64 = 1_000_000_000_000

	defaultHistoryLimit = 50
)

var (
	// ErrUnknownCurrency 表示币种未登记。
	ErrUnknownCurrency = errors.New("wallet: unknown currency")
	// ErrInvalidAmount 表示金额非正数或条目字段缺失。
	ErrInvalidAmount = errors.New("wallet: invalid amount")
	// ErrInsufficientFunds 表示余额不足，绝不写负数。
	ErrInsufficientFunds = errors.New("wallet: insufficient funds")
	// ErrIdempotencyConflict 表示同一幂等键被用于不同业务参数。
	ErrIdempotencyConflict = errors.New("wallet: idempotency key reused with different parameters")
	// ErrMissingRole 表示角色级币种缺少 role id。
	ErrMissingRole = errors.New("wallet: role id required")
)

// Entry 是一次账本变更。Amount 始终为正数，方向由 Credit/Debit 决定。
type Entry struct {
	IdempotencyKey string
	AccountID      string
	RoleID         string
	Currency       string
	Amount         int64
	Reference      string
}

// Result 是账本变更后的结果。
type Result struct {
	AccountID string
	RoleID    string
	Currency  string
	Delta     int64
	Balance   int64
	Replayed  bool
}

// Transaction 是一行持久流水。
type Transaction struct {
	ID           int64
	Key          string
	AccountID    string
	RoleID       string
	Currency     string
	Delta        int64
	BalanceAfter int64
	Reference    string
	CreatedAt    time.Time
}

// Ledger 是钱包的唯一读写入口。
type Ledger struct {
	db *sql.DB
}

// NewLedger 构造账本。
func NewLedger(db *sql.DB) *Ledger { return &Ledger{db: db} }

// Balance 返回某账号/角色在某币种下的余额。
func (l *Ledger) Balance(ctx context.Context, accountID, roleID, currency string) (int64, error) {
	bucket, err := bucketFor(accountID, roleID, currency)
	if err != nil {
		return 0, err
	}
	var balance int64
	err = l.db.QueryRowContext(ctx,
		`SELECT balance FROM wallets WHERE account_id = ? AND role_id = ? AND currency = ?`,
		bucket.accountID, bucket.roleID, currency,
	).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("wallet: reading balance: %w", err)
	}
	return balance, nil
}

// Credit 增加余额。
func (l *Ledger) Credit(ctx context.Context, entry Entry) (Result, error) {
	return l.apply(ctx, entry, entry.Amount)
}

// Debit 扣减余额；余额不足时返回 ErrInsufficientFunds。
func (l *Ledger) Debit(ctx context.Context, entry Entry) (Result, error) {
	return l.apply(ctx, entry, -entry.Amount)
}

// Snapshot 返回账号级 + 当前角色级余额，供角色档投影/对账使用。
func (l *Ledger) Snapshot(ctx context.Context, accountID, roleID string) (map[string]int64, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT currency, balance FROM wallets
		 WHERE account_id = ? AND (role_id = '' OR role_id = ?)`, accountID, roleID,
	)
	if err != nil {
		return nil, fmt.Errorf("wallet: reading snapshot: %w", err)
	}
	defer rows.Close()

	out := make(map[string]int64)
	for rows.Next() {
		var currency string
		var balance int64
		if err := rows.Scan(&currency, &balance); err != nil {
			return nil, fmt.Errorf("wallet: scanning snapshot: %w", err)
		}
		out[currency] = balance
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("wallet: iterating snapshot: %w", err)
	}
	return out, nil
}

// History 返回最近的流水（新→旧）。
func (l *Ledger) History(ctx context.Context, accountID, roleID string, limit int) ([]Transaction, error) {
	if limit <= 0 {
		limit = defaultHistoryLimit
	}
	if limit > 500 {
		limit = 500
	}
	rows, err := l.db.QueryContext(ctx,
		`SELECT seq, idempotency_key, account_id, role_id, currency, delta, balance_after, reference, created_at_ms
		 FROM wallet_transactions
		 WHERE account_id = ? AND role_id = ?
		 ORDER BY seq DESC LIMIT ?`,
		accountID, roleID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("wallet: listing history: %w", err)
	}
	defer rows.Close()

	out := make([]Transaction, 0, limit)
	for rows.Next() {
		var tx Transaction
		var createdAtMS int64
		if err := rows.Scan(&tx.ID, &tx.Key, &tx.AccountID, &tx.RoleID, &tx.Currency,
			&tx.Delta, &tx.BalanceAfter, &tx.Reference, &createdAtMS); err != nil {
			return nil, fmt.Errorf("wallet: scanning history: %w", err)
		}
		tx.CreatedAt = time.UnixMilli(createdAtMS).UTC()
		out = append(out, tx)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("wallet: iterating history: %w", err)
	}
	return out, nil
}

// ImportLegacy 把 fz_api/wallet.py 的 schema v2 JSON 导入账本。
// 结构：{"currencies":{...},"roles":{"<roleId>":{"currencies":{...}}}}。
// 每个币种使用稳定幂等键，重复导入不会重复加钱。
func (l *Ledger) ImportLegacy(ctx context.Context, accountID string, raw []byte) error {
	var doc struct {
		Currencies map[string]int64 `json:"currencies"`
		Roles      map[string]struct {
			Currencies map[string]int64 `json:"currencies"`
		} `json:"roles"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("wallet: decoding legacy wallet: %w", err)
	}
	if strings.TrimSpace(accountID) == "" {
		return fmt.Errorf("wallet: empty account id")
	}

	for currency, amount := range doc.Currencies {
		if err := l.importLegacyAmount(ctx, accountID, "", currency, amount); err != nil {
			return err
		}
	}
	for roleID, role := range doc.Roles {
		for currency, amount := range role.Currencies {
			if err := l.importLegacyAmount(ctx, accountID, roleID, currency, amount); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *Ledger) importLegacyAmount(ctx context.Context, accountID, roleID, currency string, amount int64) error {
	if amount == 0 {
		return nil
	}
	if _, ok := currencies[currency]; !ok {
		return fmt.Errorf("%w: %s", ErrUnknownCurrency, currency)
	}
	if amount < 0 {
		return fmt.Errorf("%w: legacy balance %s=%d", ErrInvalidAmount, currency, amount)
	}
	entry := Entry{
		IdempotencyKey: "legacy:" + accountID + ":" + roleID + ":" + currency,
		AccountID:      accountID,
		RoleID:         roleID,
		Currency:       currency,
		Amount:         amount,
		Reference:      "legacy-import",
	}
	if _, err := l.Credit(ctx, entry); err != nil {
		return err
	}
	return nil
}

type bucket struct {
	accountID string
	roleID    string
}

func bucketFor(accountID, roleID, currency string) (bucket, error) {
	if strings.TrimSpace(accountID) == "" {
		return bucket{}, fmt.Errorf("%w: empty account id", ErrInvalidAmount)
	}
	if _, ok := currencies[currency]; !ok {
		return bucket{}, fmt.Errorf("%w: %s", ErrUnknownCurrency, currency)
	}
	if currency == AccountCurrency {
		return bucket{accountID: accountID}, nil
	}
	if strings.TrimSpace(roleID) == "" {
		return bucket{}, ErrMissingRole
	}
	return bucket{accountID: accountID, roleID: roleID}, nil
}

// CreditInTx adds currency as part of a caller-owned SQLite transaction.
func (l *Ledger) CreditInTx(ctx context.Context, tx *sql.Tx, entry Entry) (Result, error) {
	b, err := entryBucket(entry, entry.Amount)
	if err != nil {
		return Result{}, err
	}
	return l.applyInTx(ctx, tx, b, entry, entry.Amount)
}

// DebitInTx subtracts currency as part of a caller-owned SQLite transaction.
func (l *Ledger) DebitInTx(ctx context.Context, tx *sql.Tx, entry Entry) (Result, error) {
	b, err := entryBucket(entry, -entry.Amount)
	if err != nil {
		return Result{}, err
	}
	return l.applyInTx(ctx, tx, b, entry, -entry.Amount)
}

// BalanceInTx returns a balance using a caller-owned SQLite transaction.
func (l *Ledger) BalanceInTx(ctx context.Context, tx *sql.Tx, accountID, roleID, currency string) (int64, error) {
	b, err := bucketFor(accountID, roleID, currency)
	if err != nil {
		return 0, err
	}
	var balance int64
	err = tx.QueryRowContext(ctx,
		`SELECT balance FROM wallets WHERE account_id = ? AND role_id = ? AND currency = ?`,
		b.accountID, b.roleID, currency,
	).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("wallet: reading balance: %w", err)
	}
	return balance, nil
}

func (l *Ledger) apply(ctx context.Context, entry Entry, delta int64) (result Result, err error) {
	b, err := entryBucket(entry, delta)
	if err != nil {
		return Result{}, err
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("wallet: beginning transaction: %w", err)
	}
	defer func() {
		if rerr := tx.Rollback(); rerr != nil && !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("wallet: rolling back: %w", rerr))
		}
	}()

	result, err = l.applyInTx(ctx, tx, b, entry, delta)
	if err != nil || result.Replayed {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("wallet: committing: %w", err)
	}
	return result, nil
}

func entryBucket(entry Entry, delta int64) (bucket, error) {
	if delta == 0 || entry.Amount <= 0 {
		return bucket{}, ErrInvalidAmount
	}
	if strings.TrimSpace(entry.IdempotencyKey) == "" {
		return bucket{}, fmt.Errorf("%w: empty idempotency key", ErrInvalidAmount)
	}
	return bucketFor(entry.AccountID, entry.RoleID, entry.Currency)
}

func (l *Ledger) applyInTx(ctx context.Context, tx *sql.Tx, b bucket, entry Entry, delta int64) (Result, error) {
	existing, found, err := lookupTransaction(ctx, tx, entry.IdempotencyKey)
	if err != nil {
		return Result{}, err
	}
	if found {
		if existing.AccountID != b.accountID || existing.RoleID != b.roleID ||
			existing.Currency != entry.Currency || existing.Delta != delta {
			return Result{}, ErrIdempotencyConflict
		}
		return Result{
			AccountID: existing.AccountID,
			RoleID:    existing.RoleID,
			Currency:  existing.Currency,
			Delta:     existing.Delta,
			Balance:   existing.BalanceAfter,
			Replayed:  true,
		}, nil
	}

	var balance int64
	err = tx.QueryRowContext(ctx,
		`SELECT balance FROM wallets WHERE account_id = ? AND role_id = ? AND currency = ?`,
		b.accountID, b.roleID, entry.Currency,
	).Scan(&balance)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Result{}, fmt.Errorf("wallet: reading balance: %w", err)
	}

	next := balance + delta
	if next < 0 {
		return Result{}, ErrInsufficientFunds
	}
	if next > MaxValue {
		next = MaxValue
	}
	delta = next - balance
	if delta == 0 {
		return Result{}, ErrInvalidAmount
	}

	now := time.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO wallets (account_id, role_id, currency, balance, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(account_id, role_id, currency)
		 DO UPDATE SET balance = excluded.balance, updated_at_ms = excluded.updated_at_ms`,
		b.accountID, b.roleID, entry.Currency, next, now,
	); err != nil {
		return Result{}, fmt.Errorf("wallet: upserting balance: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO wallet_transactions
		 (idempotency_key, account_id, role_id, currency, delta, balance_after, reference, created_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.IdempotencyKey, b.accountID, b.roleID, entry.Currency, delta, next, entry.Reference, now,
	); err != nil {
		return Result{}, fmt.Errorf("wallet: recording transaction: %w", err)
	}
	return Result{
		AccountID: b.accountID,
		RoleID:    b.roleID,
		Currency:  entry.Currency,
		Delta:     delta,
		Balance:   next,
	}, nil
}

type existingTx struct {
	AccountID    string
	RoleID       string
	Currency     string
	Delta        int64
	BalanceAfter int64
}

func lookupTransaction(ctx context.Context, tx *sql.Tx, key string) (existingTx, bool, error) {
	var out existingTx
	err := tx.QueryRowContext(ctx,
		`SELECT account_id, role_id, currency, delta, balance_after
		 FROM wallet_transactions WHERE idempotency_key = ?`, key,
	).Scan(&out.AccountID, &out.RoleID, &out.Currency, &out.Delta, &out.BalanceAfter)
	if errors.Is(err, sql.ErrNoRows) {
		return existingTx{}, false, nil
	}
	if err != nil {
		return existingTx{}, false, fmt.Errorf("wallet: checking idempotency key: %w", err)
	}
	return out, true, nil
}
