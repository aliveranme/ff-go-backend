package shenbing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// store 是神兵域的账号级 SQLite 账本。
type store struct {
	db *sql.DB
}

func newStore(db *sql.DB) *store { return &store{db: db} }

// cuilianRow 是一行淬炼次数。
type cuilianRow struct {
	ItemID  string
	Success int64
	Failure int64
}

// cuilianCounts 读取某把武器各材料的成功次数（官方 getCuilianItemIdByWid）。
func (s *store) cuilianCounts(ctx context.Context, accountID string, userID int64, weaponID string) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT item_id, success FROM shenbing_cuilian
		 WHERE account_id = ? AND user_id = ? AND weapon_id = ?`,
		accountID, userID, weaponID,
	)
	if err != nil {
		return nil, fmt.Errorf("shenbing: reading cuilian counts: %w", err)
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var itemID string
		var success int64
		if err := rows.Scan(&itemID, &success); err != nil {
			return nil, fmt.Errorf("shenbing: scanning cuilian count: %w", err)
		}
		if success > 0 {
			out[itemID] = success
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("shenbing: iterating cuilian counts: %w", err)
	}
	return out, nil
}

// cuilianTotal 返回某把武器已记账的成功次数总和。
func (s *store) cuilianTotal(ctx context.Context, accountID string, userID int64, weaponID string) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(success), 0) FROM shenbing_cuilian
		 WHERE account_id = ? AND user_id = ? AND weapon_id = ?`,
		accountID, userID, weaponID,
	).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("shenbing: summing cuilian: %w", err)
	}
	return total, nil
}

// applyCuilian 累加一批淬炼结果；调用方已在模块锁内做过幂等与上限判断。
func (s *store) applyCuilian(ctx context.Context, accountID string, userID int64, weaponID string, rows []cuilianRow, now int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("shenbing: starting cuilian transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, row := range rows {
		if row.Success == 0 && row.Failure == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO shenbing_cuilian (account_id, user_id, weapon_id, item_id, success, failure, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (account_id, user_id, weapon_id, item_id) DO UPDATE SET
			   success = success + excluded.success,
			   failure = failure + excluded.failure,
			   updated_at = excluded.updated_at`,
			accountID, userID, weaponID, row.ItemID, row.Success, row.Failure, now,
		); err != nil {
			return fmt.Errorf("shenbing: applying cuilian row %q: %w", row.ItemID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("shenbing: committing cuilian: %w", err)
	}
	return nil
}

// dataState 返回已保存的数据状态。
func (s *store) dataState(ctx context.Context, accountID string, userID int64, dataID string) (int64, error) {
	var state int64
	err := s.db.QueryRowContext(ctx,
		`SELECT state FROM shenbing_data_state
		 WHERE account_id = ? AND user_id = ? AND data_id = ?`,
		accountID, userID, dataID,
	).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("shenbing: reading data state: %w", err)
	}
	return state, nil
}

// putDataState 写入/覆盖数据状态（官方 ClientData::updateDataState）。
func (s *store) putDataState(ctx context.Context, accountID string, userID int64, dataID string, state int64, now int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO shenbing_data_state (account_id, user_id, data_id, state, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (account_id, user_id, data_id) DO UPDATE SET
		   state = excluded.state, updated_at = excluded.updated_at`,
		accountID, userID, dataID, state, now,
	)
	if err != nil {
		return fmt.Errorf("shenbing: writing data state: %w", err)
	}
	return nil
}

// yuanbaoTransaction 返回已处理的元宝流水。
func (s *store) yuanbaoTransaction(ctx context.Context, accountID string, userID int64, transID string) (int64, int64, bool, error) {
	var num, balance int64
	err := s.db.QueryRowContext(ctx,
		`SELECT num, balance_after FROM shenbing_yuanbao_tx
		 WHERE account_id = ? AND user_id = ? AND trans_id = ?`,
		accountID, userID, transID,
	).Scan(&num, &balance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, fmt.Errorf("shenbing: reading yuanbao transaction: %w", err)
	}
	return num, balance, true, nil
}

// putYuanbaoTransaction 记录一次成功的元宝扣费。
func (s *store) putYuanbaoTransaction(ctx context.Context, accountID string, userID int64, transID string, num, balance, now int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO shenbing_yuanbao_tx (account_id, user_id, trans_id, num, balance_after, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (account_id, user_id, trans_id) DO NOTHING`,
		accountID, userID, transID, num, balance, now,
	)
	if err != nil {
		return fmt.Errorf("shenbing: writing yuanbao transaction: %w", err)
	}
	return nil
}

// replay 返回限时窗口内的幂等回执。
func (s *store) replay(ctx context.Context, accountID string, userID int64, kind, key string, ttl time.Duration, now time.Time) (map[string]any, bool, error) {
	var raw string
	var createdAt int64
	err := s.db.QueryRowContext(ctx,
		`SELECT response, created_at_ms FROM shenbing_idempotency
		 WHERE account_id = ? AND user_id = ? AND kind = ? AND request_key = ?`,
		accountID, userID, kind, key,
	).Scan(&raw, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("shenbing: reading idempotency receipt: %w", err)
	}
	if now.Sub(time.UnixMilli(createdAt)) < 0 || now.Sub(time.UnixMilli(createdAt)) > ttl {
		return nil, false, nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, false, fmt.Errorf("shenbing: decoding idempotency receipt: %w", err)
	}
	return payload, true, nil
}

// remember 保存幂等回执；过期记录直接覆盖。
func (s *store) remember(ctx context.Context, accountID string, userID int64, kind, key string, payload map[string]any, now time.Time) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("shenbing: encoding idempotency receipt: %w", err)
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO shenbing_idempotency (account_id, user_id, kind, request_key, response, created_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (account_id, user_id, kind, request_key) DO UPDATE SET
		   response = excluded.response, created_at_ms = excluded.created_at_ms`,
		accountID, userID, kind, key, string(raw), now.UnixMilli(),
	)
	if err != nil {
		return fmt.Errorf("shenbing: writing idempotency receipt: %w", err)
	}
	return nil
}
