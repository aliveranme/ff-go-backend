package contentfill

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var (
	// ErrDailyLimit 表示门派当日振兴次数已用完 (官方 "本日资源已分配完成，无资源可再分配")。
	ErrDailyLimit = errors.New("contentfill: family daily revitalization limit reached")
	// ErrAlreadyClaimed 表示该角色今日已在本门派领取过 (官方 "本日已领取奖励，无法再次领取")。
	ErrAlreadyClaimed = errors.New("contentfill: role already claimed today")
)

// Store 持久化跨角色共享的门派振兴次数。
//
// 官方把次数记在 Redis/DB 的门派维度 (getSectRevitalizationTimes(channel, familyId)),
// 角色维度记在领取记录里。这里的行是 (family_id, day) 与 (family_id, day, role_key),
// 所以同一门派的所有角色共享每日 3 次, 每个角色每门派每天 1 次。
type Store struct{ db *sql.DB }

// NewStore 构造存储; db 必须非空。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Counts 返回门派当日已分配次数与该角色的已领次数。
func (s *Store) Counts(ctx context.Context, familyID, day, roleKey string) (total, roleTimes int64, err error) {
	if s == nil || s.db == nil {
		return 0, 0, errors.New("contentfill: store is not configured")
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT total FROM contentfill_revitalization WHERE family_id = ? AND day = ?`,
		familyID, day).Scan(&total)
	if errors.Is(err, sql.ErrNoRows) {
		total = 0
	} else if err != nil {
		return 0, 0, fmt.Errorf("contentfill: reading family counts: %w", err)
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT times FROM contentfill_revitalization_roles
		 WHERE family_id = ? AND day = ? AND role_key = ?`,
		familyID, day, roleKey).Scan(&roleTimes)
	if errors.Is(err, sql.ErrNoRows) {
		roleTimes = 0
	} else if err != nil {
		return 0, 0, fmt.Errorf("contentfill: reading role counts: %w", err)
	}
	return total, roleTimes, nil
}

// Reserve 原子地占用一次门派名额与该角色的当日名额。
//
// 顺序是先角色后门派: 门派次数达到 limit 时整个事务回滚, 角色名额不会残留。
func (s *Store) Reserve(ctx context.Context, familyID, day, roleKey string, limit int64) (total, roleTimes int64, err error) {
	if s == nil || s.db == nil {
		return 0, 0, errors.New("contentfill: store is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("contentfill: beginning reserve: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if _, err = tx.ExecContext(ctx,
		`INSERT INTO contentfill_revitalization_roles (family_id, day, role_key, times)
		 VALUES (?, ?, ?, 0) ON CONFLICT(family_id, day, role_key) DO NOTHING`,
		familyID, day, roleKey); err != nil {
		return 0, 0, fmt.Errorf("contentfill: seeding role counter: %w", err)
	}
	result, execErr := tx.ExecContext(ctx,
		`UPDATE contentfill_revitalization_roles SET times = times + 1
		 WHERE family_id = ? AND day = ? AND role_key = ? AND times = 0`,
		familyID, day, roleKey)
	if execErr != nil {
		err = execErr
		return 0, 0, fmt.Errorf("contentfill: reserving role slot: %w", execErr)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		err = ErrAlreadyClaimed
		return 0, 0, ErrAlreadyClaimed
	}

	if _, err = tx.ExecContext(ctx,
		`INSERT INTO contentfill_revitalization (family_id, day, total)
		 VALUES (?, ?, 0) ON CONFLICT(family_id, day) DO NOTHING`,
		familyID, day); err != nil {
		return 0, 0, fmt.Errorf("contentfill: seeding family counter: %w", err)
	}
	result, execErr = tx.ExecContext(ctx,
		`UPDATE contentfill_revitalization SET total = total + 1
		 WHERE family_id = ? AND day = ? AND total < ?`,
		familyID, day, limit)
	if execErr != nil {
		err = execErr
		return 0, 0, fmt.Errorf("contentfill: reserving family slot: %w", execErr)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		err = ErrDailyLimit
		return 0, 0, ErrDailyLimit
	}

	if err = tx.QueryRowContext(ctx,
		`SELECT total FROM contentfill_revitalization WHERE family_id = ? AND day = ?`,
		familyID, day).Scan(&total); err != nil {
		return 0, 0, fmt.Errorf("contentfill: reading reserved total: %w", err)
	}
	if err = tx.QueryRowContext(ctx,
		`SELECT times FROM contentfill_revitalization_roles
		 WHERE family_id = ? AND day = ? AND role_key = ?`,
		familyID, day, roleKey).Scan(&roleTimes); err != nil {
		return 0, 0, fmt.Errorf("contentfill: reading reserved role times: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("contentfill: committing reserve: %w", err)
	}
	return total, roleTimes, nil
}

// Release 补偿一次 Reserve: 两个计数各减 1, 绝不减到负数。
func (s *Store) Release(ctx context.Context, familyID, day, roleKey string) error {
	if s == nil || s.db == nil {
		return errors.New("contentfill: store is not configured")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("contentfill: beginning release: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE contentfill_revitalization_roles SET times = times - 1
		 WHERE family_id = ? AND day = ? AND role_key = ? AND times > 0`,
		familyID, day, roleKey); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("contentfill: releasing role slot: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE contentfill_revitalization SET total = total - 1
		 WHERE family_id = ? AND day = ? AND total > 0`,
		familyID, day); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("contentfill: releasing family slot: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("contentfill: committing release: %w", err)
	}
	return nil
}
