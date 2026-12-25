package shop

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// PurchaseRecord 是服务端真实结算过的一次购买 (只读审计)。
type PurchaseRecord struct {
	Seq        int64
	AccountID  string
	UserID     int64
	RequestKey string
	Endpoint   string
	ItemID     string
	Currency   string
	Amount     int64
	Quantity   int64
	CreatedAt  time.Time
}

// Store 是商店审计账的持久层。
//
// 业务状态不在这里: 限购/库存/收据都在角色档 `_shop` 内, 与货币、物品同一次
// roledata.Update 落盘。本表只用于对账、排障与重复结算取证。
type Store struct {
	db *sql.DB
}

// NewStore 构造审计仓储; db 为 nil 时所有写入都是 no-op, 便于纯领域测试。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Record 追加一条审计记录; 同一 request_key 只保留第一条。
func (s *Store) Record(ctx context.Context, record PurchaseRecord) error {
	if s == nil || s.db == nil {
		return nil
	}
	createdAt := record.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO shop_purchases
		 (account_id, user_id, request_key, endpoint, item_id, currency, amount, quantity, created_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		record.AccountID, record.UserID, record.RequestKey, record.Endpoint,
		record.ItemID, record.Currency, record.Amount, record.Quantity, createdAt.UnixMilli(),
	)
	if err != nil {
		return fmt.Errorf("shop: recording purchase: %w", err)
	}
	return nil
}

// Purchases 返回某角色最近的购买流水 (新→旧)。
func (s *Store) Purchases(ctx context.Context, accountID string, userID int64, limit int) ([]PurchaseRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT seq, account_id, user_id, request_key, endpoint, item_id, currency, amount, quantity, created_at_ms
		 FROM shop_purchases WHERE account_id = ? AND user_id = ?
		 ORDER BY seq DESC LIMIT ?`,
		accountID, userID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("shop: listing purchases: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []PurchaseRecord
	for rows.Next() {
		var (
			record    PurchaseRecord
			createdAt int64
		)
		if err := rows.Scan(&record.Seq, &record.AccountID, &record.UserID, &record.RequestKey,
			&record.Endpoint, &record.ItemID, &record.Currency, &record.Amount,
			&record.Quantity, &createdAt); err != nil {
			return nil, fmt.Errorf("shop: scanning purchase: %w", err)
		}
		record.CreatedAt = time.UnixMilli(createdAt)
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("shop: iterating purchases: %w", err)
	}
	return out, nil
}

// CountRequest 返回某个请求键的审计条数 (幂等回归测试用)。
func (s *Store) CountRequest(ctx context.Context, accountID string, userID int64, requestKey string) (int, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM shop_purchases WHERE account_id = ? AND user_id = ? AND request_key = ?`,
		accountID, userID, requestKey,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("shop: counting purchases: %w", err)
	}
	return count, nil
}

// Buyer 是 shop_purchases 里的一个 (account, user) 键。
type Buyer struct {
	AccountID string
	UserID    int64
}

// Buyers 返回有购买审计记录的所有角色 (启动时回放旧结算用)。
func (s *Store) Buyers(ctx context.Context) ([]Buyer, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT account_id, user_id FROM shop_purchases WHERE user_id > 0 ORDER BY account_id, user_id`)
	if err != nil {
		return nil, fmt.Errorf("shop: listing buyers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Buyer
	for rows.Next() {
		var buyer Buyer
		if err := rows.Scan(&buyer.AccountID, &buyer.UserID); err != nil {
			return nil, fmt.Errorf("shop: scanning buyer: %w", err)
		}
		out = append(out, buyer)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("shop: iterating buyers: %w", err)
	}
	return out, nil
}

// PurchasesAfter 返回某角色 seq 大于 afterSeq 的购买流水 (旧→新)。
func (s *Store) PurchasesAfter(ctx context.Context, accountID string, userID, afterSeq int64) ([]PurchaseRecord, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT seq, account_id, user_id, request_key, endpoint, item_id, currency, amount, quantity, created_at_ms
		 FROM shop_purchases WHERE account_id = ? AND user_id = ? AND seq > ?
		 ORDER BY seq ASC`, accountID, userID, afterSeq)
	if err != nil {
		return nil, fmt.Errorf("shop: listing legacy purchases: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PurchaseRecord
	for rows.Next() {
		var record PurchaseRecord
		var createdAt int64
		if err := rows.Scan(&record.Seq, &record.AccountID, &record.UserID, &record.RequestKey,
			&record.Endpoint, &record.ItemID, &record.Currency, &record.Amount,
			&record.Quantity, &createdAt); err != nil {
			return nil, fmt.Errorf("shop: scanning legacy purchase: %w", err)
		}
		record.CreatedAt = time.UnixMilli(createdAt)
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("shop: iterating legacy purchases: %w", err)
	}
	return out, nil
}
