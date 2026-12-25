package inheritskin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrPendingExists 表示账号已有一条未完成的传承。
	ErrPendingExists = errors.New("inheritskin: pending next-role task already exists")
	// ErrNoPending 表示账号没有未完成的传承。
	ErrNoPending = errors.New("inheritskin: no pending next-role task")
	// ErrThemeOwned 表示皮肤已经拥有。
	ErrThemeOwned = errors.New("inheritskin: ui theme already owned")
	// ErrThemeNotOwned 表示皮肤尚未拥有。
	ErrThemeNotOwned = errors.New("inheritskin: ui theme not owned")
	// ErrThemeInUse 表示皮肤已在使用中。
	ErrThemeInUse = errors.New("inheritskin: ui theme already in use")
	// errNameTaken 表示这个继承人名字已经在传承链上用过。
	errNameTaken = errors.New("inheritskin: heir name already used")
)

// 传承链状态。
const (
	chainPending  int64 = 0
	chainFinished int64 = 1
)

// heirUserIDBase 是继承人 userid 的起点 (9 位数字, 不撞普通角色 id)。
const heirUserIDBase int64 = 900_000_000

// ParentSkill 是一位前辈遗产里可请教的一门武学。
type ParentSkill struct {
	ID  string `json:"id"`
	Exp int64  `json:"exp"`
}

// ChainStep 是官方 tbl_next_role 的一行。
type ChainStep struct {
	AccountID    string
	Seq          int64
	Flag         int64
	OldUserID    int64
	OldName      string
	NewUserID    int64
	NewName      string
	Status       int64
	RoleAttr     []byte
	ParentSkills []ParentSkill
	RoleDigest   string
	CreatedAtMS  int64
	FinishedAtMS int64
}

// PurchasedTheme 是已拥有的 UI 皮肤。
type PurchasedTheme struct {
	UIID          string
	Name          string
	Price         int64
	Used          bool
	PurchasedAtMS int64
}

// Store 持久化账号级的传承链、皮肤与洗点记录。
type Store struct{ db *sql.DB }

// newStore 构造存储; db 为空时返回 nil (路由不挂, 但服务可构造用于纯逻辑测试)。
func newStore(db *sql.DB) *Store {
	if db == nil {
		return nil
	}
	return &Store{db: db}
}

// ready 报告存储是否可用。
func (s *Store) ready() bool { return s != nil && s.db != nil }

// chain 返回账号的全部传承记录 (按 seq 升序, 越早的世代越靠前)。
func (s *Store) chain(ctx context.Context, accountID string) ([]ChainStep, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT account_id, seq, flag, old_user_id, old_name, new_user_id, new_name,
		        status, role_attr, parent_skills, role_digest, created_at_ms, finished_at_ms
		 FROM inheritskin_chain WHERE account_id = ? ORDER BY seq`, accountID)
	if err != nil {
		return nil, fmt.Errorf("inheritskin: listing chain: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []ChainStep
	for rows.Next() {
		step, err := scanChainStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("inheritskin: iterating chain: %w", err)
	}
	return out, nil
}

// finishedChain 返回已完成(已传承)的世代, 按 seq 升序 (1 = 最老的前辈)。
func (s *Store) finishedChain(ctx context.Context, accountID string) ([]ChainStep, error) {
	all, err := s.chain(ctx, accountID)
	if err != nil {
		return nil, err
	}
	out := make([]ChainStep, 0, len(all))
	for _, step := range all {
		if step.Status == chainFinished {
			out = append(out, step)
		}
	}
	return out, nil
}

// pendingChain 返回未完成的传承记录。
func (s *Store) pendingChain(ctx context.Context, accountID string) (ChainStep, bool, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT account_id, seq, flag, old_user_id, old_name, new_user_id, new_name,
		        status, role_attr, parent_skills, role_digest, created_at_ms, finished_at_ms
		 FROM inheritskin_chain WHERE account_id = ? AND status = 0 ORDER BY seq LIMIT 1`,
		accountID)
	step, err := scanChainStep(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ChainStep{}, false, nil
	}
	if err != nil {
		return ChainStep{}, false, err
	}
	return step, true, nil
}

// scanChainStep 读一行传承记录。
func scanChainStep(row interface{ Scan(...any) error }) (ChainStep, error) {
	var step ChainStep
	var parentSkills string
	if err := row.Scan(&step.AccountID, &step.Seq, &step.Flag, &step.OldUserID, &step.OldName,
		&step.NewUserID, &step.NewName, &step.Status, &step.RoleAttr, &parentSkills,
		&step.RoleDigest, &step.CreatedAtMS, &step.FinishedAtMS); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ChainStep{}, err
		}
		return ChainStep{}, fmt.Errorf("inheritskin: scanning chain row: %w", err)
	}
	if parentSkills != "" {
		if err := json.Unmarshal([]byte(parentSkills), &step.ParentSkills); err != nil {
			return ChainStep{}, fmt.Errorf("inheritskin: decoding parent skills: %w", err)
		}
	}
	if len(step.RoleAttr) == 0 {
		step.RoleAttr = []byte("{}")
	}
	return step, nil
}

// createPendingInput 是一条待完成传承的输入。
type createPendingInput struct {
	AccountID string
	OldUserID int64
	OldName   string
	NewName   string
	NowMS     int64
}

// createPending 在单个事务里分配继承人 userid 并落一条待完成记录。
//
// 已经存在未完成记录时返回 ErrPendingExists; 同名已在链上时返回 ErrNameTaken。
func (s *Store) createPending(ctx context.Context, in createPendingInput) (ChainStep, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: beginning next-role insert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var pending int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM inheritskin_chain WHERE account_id = ? AND status = 0`,
		in.AccountID).Scan(&pending); err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: checking pending chain: %w", err)
	}
	if pending > 0 {
		return ChainStep{}, ErrPendingExists
	}

	var nameUsed int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM inheritskin_chain WHERE account_id = ? AND new_name = ?`,
		in.AccountID, in.NewName).Scan(&nameUsed); err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: checking heir name: %w", err)
	}
	if nameUsed > 0 {
		return ChainStep{}, errNameTaken
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO inheritskin_heir_ids (account_id, created_at_ms) VALUES (?, ?)`,
		in.AccountID, in.NowMS)
	if err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: allocating heir id: %w", err)
	}
	heirID, err := res.LastInsertId()
	if err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: reading heir id: %w", err)
	}

	var seq int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(seq), 0) + 1 FROM inheritskin_chain WHERE account_id = ?`,
		in.AccountID).Scan(&seq); err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: computing chain seq: %w", err)
	}

	step := ChainStep{
		AccountID:   in.AccountID,
		Seq:         seq,
		Flag:        1,
		OldUserID:   in.OldUserID,
		OldName:     in.OldName,
		NewUserID:   heirUserIDBase + heirID,
		NewName:     in.NewName,
		Status:      chainPending,
		RoleAttr:    []byte("{}"),
		CreatedAtMS: in.NowMS,
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO inheritskin_chain
		   (account_id, seq, flag, old_user_id, old_name, new_user_id, new_name, status,
		    role_attr, parent_skills, role_digest, created_at_ms, finished_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		step.AccountID, step.Seq, step.Flag, step.OldUserID, step.OldName, step.NewUserID,
		step.NewName, step.Status, string(step.RoleAttr), "[]", "", step.CreatedAtMS, 0); err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: inserting next-role record: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ChainStep{}, fmt.Errorf("inheritskin: committing next-role record: %w", err)
	}
	return step, nil
}

// finishInput 是一次传承完成要落账的快照。
type finishInput struct {
	AccountID    string
	Seq          int64
	RoleAttr     []byte
	ParentSkills []ParentSkill
	RoleDigest   string
	NowMS        int64
}

// finishPending 把待完成记录标成已传承并写入前辈快照。
func (s *Store) finishPending(ctx context.Context, in finishInput) error {
	parents := in.ParentSkills
	if parents == nil {
		parents = []ParentSkill{}
	}
	rawParents, err := json.Marshal(parents)
	if err != nil {
		return fmt.Errorf("inheritskin: encoding parent skills: %w", err)
	}
	attr := in.RoleAttr
	if len(attr) == 0 {
		attr = []byte("{}")
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE inheritskin_chain
		 SET status = 1, role_attr = ?, parent_skills = ?, role_digest = ?, finished_at_ms = ?
		 WHERE account_id = ? AND seq = ? AND status = 0`,
		string(attr), string(rawParents), in.RoleDigest, in.NowMS, in.AccountID, in.Seq)
	if err != nil {
		return fmt.Errorf("inheritskin: finishing next-role record: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("inheritskin: reading finish result: %w", err)
	}
	if affected == 0 {
		return ErrNoPending
	}
	return nil
}

// resetThemes 清空账号皮肤并重新装配默认皮肤 (GM test_delete_all_ui_themes)。
func (s *Store) resetThemes(ctx context.Context, accountID string, theme Theme, nowMS int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("inheritskin: beginning theme reset: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM inheritskin_theme WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("inheritskin: deleting ui themes: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO inheritskin_theme (account_id, ui_id, ui_name, price, is_used, purchased_at_ms)
		 VALUES (?, ?, ?, 0, 1, ?)`, accountID, theme.UIID, theme.Name, nowMS); err != nil {
		return fmt.Errorf("inheritskin: reseeding default ui theme: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("inheritskin: committing theme reset: %w", err)
	}
	return nil
}

// themes 返回账号已拥有的皮肤 (购买顺序)。
func (s *Store) themes(ctx context.Context, accountID string) ([]PurchasedTheme, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ui_id, ui_name, price, is_used, purchased_at_ms
		 FROM inheritskin_theme WHERE account_id = ? ORDER BY purchased_at_ms, ui_id`, accountID)
	if err != nil {
		return nil, fmt.Errorf("inheritskin: listing ui themes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []PurchasedTheme
	for rows.Next() {
		var theme PurchasedTheme
		var used int
		if err := rows.Scan(&theme.UIID, &theme.Name, &theme.Price, &used, &theme.PurchasedAtMS); err != nil {
			return nil, fmt.Errorf("inheritskin: scanning ui theme: %w", err)
		}
		theme.Used = used == 1
		out = append(out, theme)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("inheritskin: iterating ui themes: %w", err)
	}
	return out, nil
}

// seedTheme 插入一条免费皮肤(官方 initUiTheme 的 type==3 初始赠送)。
//
// 若该皮肤已存在则不动; 若账号还没有使用中的皮肤, 新插入的皮肤自动装备。
func (s *Store) seedTheme(ctx context.Context, accountID string, theme Theme, nowMS int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("inheritskin: beginning theme seed: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO inheritskin_theme (account_id, ui_id, ui_name, price, is_used, purchased_at_ms)
		 VALUES (?, ?, ?, 0, 0, ?)
		 ON CONFLICT (account_id, ui_id) DO NOTHING`,
		accountID, theme.UIID, theme.Name, nowMS); err != nil {
		return fmt.Errorf("inheritskin: seeding ui theme: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE inheritskin_theme SET is_used = 1
		 WHERE account_id = ? AND ui_id = ?
		   AND NOT EXISTS (SELECT 1 FROM inheritskin_theme WHERE account_id = ? AND is_used = 1)`,
		accountID, theme.UIID, accountID); err != nil {
		return fmt.Errorf("inheritskin: equipping default ui theme: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("inheritskin: committing theme seed: %w", err)
	}
	return nil
}

// insertTheme 记录一次购买; 已拥有时返回 ErrThemeOwned。
func (s *Store) insertTheme(ctx context.Context, accountID string, theme Theme, price, nowMS int64) error {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO inheritskin_theme (account_id, ui_id, ui_name, price, is_used, purchased_at_ms)
		 VALUES (?, ?, ?, ?, 0, ?)
		 ON CONFLICT (account_id, ui_id) DO NOTHING`,
		accountID, theme.UIID, theme.Name, price, nowMS)
	if err != nil {
		return fmt.Errorf("inheritskin: inserting ui theme: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("inheritskin: reading theme insert result: %w", err)
	}
	if affected == 0 {
		return ErrThemeOwned
	}
	return nil
}

// deleteTheme 撤销一次失败的购买(补偿用)。
func (s *Store) deleteTheme(ctx context.Context, accountID, uiID string) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM inheritskin_theme WHERE account_id = ? AND ui_id = ? AND is_used = 0`,
		accountID, uiID); err != nil {
		return fmt.Errorf("inheritskin: deleting ui theme: %w", err)
	}
	return nil
}

// useTheme 把一套已拥有的皮肤设为使用中 (单事务, 先清旧再设新)。
func (s *Store) useTheme(ctx context.Context, accountID, uiID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("inheritskin: beginning theme switch: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var used int
	err = tx.QueryRowContext(ctx,
		`SELECT is_used FROM inheritskin_theme WHERE account_id = ? AND ui_id = ?`,
		accountID, uiID).Scan(&used)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrThemeNotOwned
	}
	if err != nil {
		return fmt.Errorf("inheritskin: reading ui theme: %w", err)
	}
	if used == 1 {
		return ErrThemeInUse
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE inheritskin_theme SET is_used = 0 WHERE account_id = ? AND is_used = 1`,
		accountID); err != nil {
		return fmt.Errorf("inheritskin: clearing used ui theme: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE inheritskin_theme SET is_used = 1 WHERE account_id = ? AND ui_id = ?`,
		accountID, uiID); err != nil {
		return fmt.Errorf("inheritskin: equipping ui theme: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("inheritskin: committing theme switch: %w", err)
	}
	return nil
}

// addWashRecord 追加一条洗点记录, 返回该角色的累计条数。
func (s *Store) addWashRecord(ctx context.Context, accountID string, userID int64, record []byte, nowMS int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("inheritskin: beginning wash record: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO inheritskin_wash_record (account_id, user_id, record, created_at_ms)
		 VALUES (?, ?, ?, ?)`,
		accountID, userID, string(record), nowMS); err != nil {
		return 0, fmt.Errorf("inheritskin: inserting wash record: %w", err)
	}
	var total int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM inheritskin_wash_record WHERE account_id = ? AND user_id = ?`,
		accountID, userID).Scan(&total); err != nil {
		return 0, fmt.Errorf("inheritskin: counting wash records: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("inheritskin: committing wash record: %w", err)
	}
	return total, nil
}

// washRecords 返回某角色最近的洗点记录 (新→旧), 供排查与测试。
func (s *Store) washRecords(ctx context.Context, accountID string, userID int64, limit int) ([][]byte, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT record FROM inheritskin_wash_record
		 WHERE account_id = ? AND user_id = ? ORDER BY id DESC LIMIT ?`,
		accountID, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("inheritskin: listing wash records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out [][]byte
	for rows.Next() {
		var record string
		if err := rows.Scan(&record); err != nil {
			return nil, fmt.Errorf("inheritskin: scanning wash record: %w", err)
		}
		out = append(out, []byte(record))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("inheritskin: iterating wash records: %w", err)
	}
	return out, nil
}

// nowMillis 返回毫秒时间戳。
func nowMillis(now time.Time) int64 { return now.UnixMilli() }
