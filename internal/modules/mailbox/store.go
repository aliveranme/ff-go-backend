package mailbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
)

// errNoMail 是仓储层的“没有这封邮件”信号，服务层会翻成 ErrMailNotFound。
var errNoMail = errors.New("mailbox: mail row not found")

// daySeconds 是一天的秒数（Python 的 DAY）。
const daySeconds int64 = 24 * 60 * 60

// State 是一个角色的邮箱账：下一封邮件 id 与客户端货币版本。
type State struct {
	NextID          int64
	CurrencyVersion int64
}

// Store 读写邮箱的 SQLite 账。
//
// 归属与 Python 的 mailbox_state.json 一致：角色级（account_id + user_id），
// 独立于客户端存档，因此客户端上传存档不会把“已领取”状态覆盖回去。
type Store struct {
	db *sql.DB
}

// NewStore 构造仓储。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// EnsureState 保证该角色有邮箱账，并在第一次访问时撒下种子邮件。
//
// 与 Python `_state` 相同：种子只在账本不存在时写入一次；玩家清空邮箱后
// 账本仍在，所以不会重新撒种子。
func (s *Store) EnsureState(ctx context.Context, accountID string, userID int64, now int64) (State, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return State{}, fmt.Errorf("mailbox: beginning mailbox state for %q/%d: %w", accountID, userID, err)
	}
	defer func() { _ = tx.Rollback() }()

	state, err := ensureState(ctx, tx, accountID, userID, now)
	if err != nil {
		return State{}, err
	}
	if err := tx.Commit(); err != nil {
		return State{}, fmt.Errorf("mailbox: committing mailbox state for %q/%d: %w", accountID, userID, err)
	}
	return state, nil
}

func ensureState(ctx context.Context, tx *sql.Tx, accountID string, userID int64, now int64) (State, error) {
	result, err := tx.ExecContext(ctx,
		`INSERT INTO mailbox_state (account_id, user_id, next_id, currency_version, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (account_id, user_id) DO NOTHING`,
		accountID, userID, int64(1), int64(1), now*1000,
	)
	if err != nil {
		return State{}, fmt.Errorf("mailbox: initialising mailbox state for %q/%d: %w", accountID, userID, err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return State{}, fmt.Errorf("mailbox: reading mailbox state result for %q/%d: %w", accountID, userID, err)
	}
	if inserted > 0 {
		mails := seedMails(now)
		nextID := int64(1)
		for _, mail := range mails {
			if err := insertMail(ctx, tx, accountID, userID, mail); err != nil {
				return State{}, err
			}
			if mail.ID >= nextID {
				nextID = mail.ID + 1
			}
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE mailbox_state SET next_id = ?, updated_at_ms = ?
			 WHERE account_id = ? AND user_id = ?`,
			nextID, now*1000, accountID, userID,
		); err != nil {
			return State{}, fmt.Errorf("mailbox: setting next mail id for %q/%d: %w", accountID, userID, err)
		}
	}

	var state State
	err = tx.QueryRowContext(ctx,
		`SELECT next_id, currency_version FROM mailbox_state
		 WHERE account_id = ? AND user_id = ?`,
		accountID, userID,
	).Scan(&state.NextID, &state.CurrencyVersion)
	if err != nil {
		return State{}, fmt.Errorf("mailbox: reading mailbox state for %q/%d: %w", accountID, userID, err)
	}
	return state, nil
}

// Mails 返回某角色的全部邮件，按插入顺序。
func (s *Store) Mails(ctx context.Context, accountID string, userID int64) ([]Mail, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT mail_id, title, contents, is_read, is_get, expire_at, attachments
		 FROM mailbox_messages WHERE account_id = ? AND user_id = ? ORDER BY seq`,
		accountID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("mailbox: listing mails for %q/%d: %w", accountID, userID, err)
	}
	defer rows.Close()

	var out []Mail
	for rows.Next() {
		mail, err := scanMail(rows)
		if err != nil {
			return nil, fmt.Errorf("mailbox: scanning mail for %q/%d: %w", accountID, userID, err)
		}
		out = append(out, mail)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("mailbox: iterating mails for %q/%d: %w", accountID, userID, err)
	}
	return out, nil
}

// Mail 返回一封邮件；不存在时返回包装了 errNoMail 的错误。
func (s *Store) Mail(ctx context.Context, accountID string, userID int64, mailID int64) (Mail, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT mail_id, title, contents, is_read, is_get, expire_at, attachments
		 FROM mailbox_messages WHERE account_id = ? AND user_id = ? AND mail_id = ?`,
		accountID, userID, mailID,
	)
	mail, err := scanMail(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Mail{}, fmt.Errorf("mailbox: reading mail %d for %q/%d: %w", mailID, accountID, userID, errNoMail)
	}
	if err != nil {
		return Mail{}, fmt.Errorf("mailbox: reading mail %d for %q/%d: %w", mailID, accountID, userID, err)
	}
	return mail, nil
}

// InsertMail 原样插入一封邮件（测试与后续系统投递共用）。
func (s *Store) InsertMail(ctx context.Context, accountID string, userID int64, mail Mail) error {
	return insertMail(ctx, s.db, accountID, userID, mail)
}

// Deliver 分配下一个邮件 id、写入邮件并递增货币版本，返回新 id。
func (s *Store) Deliver(ctx context.Context, accountID string, userID int64, mail Mail, now int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("mailbox: beginning delivery for %q/%d: %w", accountID, userID, err)
	}
	defer func() { _ = tx.Rollback() }()

	id, err := insertDeliveredMail(ctx, tx, accountID, userID, mail, now)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("mailbox: committing delivery for %q/%d: %w", accountID, userID, err)
	}
	return id, nil
}

func insertDeliveredMail(ctx context.Context, tx *sql.Tx, accountID string, userID int64, mail Mail, now int64) (int64, error) {
	err := tx.QueryRowContext(ctx,
		`UPDATE mailbox_state
		 SET next_id = next_id + 1, currency_version = currency_version + 1, updated_at_ms = ?
		 WHERE account_id = ? AND user_id = ?
		 RETURNING next_id - 1`,
		now*1000, accountID, userID,
	).Scan(&mail.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("mailbox: delivering mail for %q/%d: %w", accountID, userID, ErrStateMissing)
	}
	if err != nil {
		return 0, fmt.Errorf("mailbox: allocating mail id for %q/%d: %w", accountID, userID, err)
	}
	if err := evictMailboxForCapacity(ctx, tx, accountID, userID, EmailMaxNum-1); err != nil {
		return 0, err
	}
	if err := insertMail(ctx, tx, accountID, userID, mail); err != nil {
		return 0, err
	}
	return mail.ID, nil
}

// evictMailboxForCapacity 在插入新邮件前把邮箱裁到 limit 封以内，执行客户端
// 「满 50 按优先级自动删除」的文案：优先删已处理/已领（无未领附件）的旧邮件，
// 其次已读，最后才删未读未领的旧邮件，同组按插入顺序最旧优先（G7-460）。
func evictMailboxForCapacity(ctx context.Context, tx *sql.Tx, accountID string, userID int64, limit int) error {
	if limit < 0 {
		limit = 0
	}
	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM mailbox_messages WHERE account_id = ? AND user_id = ?`,
		accountID, userID,
	).Scan(&count); err != nil {
		return fmt.Errorf("mailbox: counting mails for %q/%d: %w", accountID, userID, err)
	}
	if count <= limit {
		return nil
	}
	excess := count - limit
	rows, err := tx.QueryContext(ctx,
		`SELECT mail_id FROM mailbox_messages WHERE account_id = ? AND user_id = ?
		 ORDER BY CASE WHEN is_get <> ? THEN 0 WHEN is_read = ? THEN 1 ELSE 2 END, seq ASC
		 LIMIT ?`,
		accountID, userID, UngetAward, IsRead, excess,
	)
	if err != nil {
		return fmt.Errorf("mailbox: selecting eviction candidates for %q/%d: %w", accountID, userID, err)
	}
	evict := make([]int64, 0, excess)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return fmt.Errorf("mailbox: scanning eviction candidate for %q/%d: %w", accountID, userID, err)
		}
		evict = append(evict, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("mailbox: iterating eviction candidates for %q/%d: %w", accountID, userID, err)
	}
	_ = rows.Close()
	if len(evict) == 0 {
		return nil
	}
	placeholders := make([]string, len(evict))
	args := make([]any, 0, 2+len(evict))
	args = append(args, accountID, userID)
	for i, id := range evict {
		placeholders[i] = "?"
		args = append(args, id)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM mailbox_messages WHERE account_id = ? AND user_id = ? AND mail_id IN (`+
			strings.Join(placeholders, ",")+`)`, args...,
	); err != nil {
		return fmt.Errorf("mailbox: evicting %d mails for %q/%d: %w", len(evict), accountID, userID, err)
	}
	slog.Default().Warn("mailbox capacity exceeded, evicted oldest prioritized mails",
		"account", accountID, "userid", userID, "evicted", len(evict), "limit", limit+1)
	return nil
}

// DeliverOnce 在同一个事务里记录一次性系统邮件并投递；seed_key 已存在时返回 false。
func (s *Store) DeliverOnce(ctx context.Context, accountID string, userID int64, seedKey string, mail Mail, now int64) (int64, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, fmt.Errorf("mailbox: beginning one-shot delivery for %q/%d: %w", accountID, userID, err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO mailbox_seeded (account_id, user_id, seed_key, created_at_ms)
		 VALUES (?, ?, ?, ?)`, accountID, userID, seedKey, now*1000)
	if err != nil {
		return 0, false, fmt.Errorf("mailbox: recording one-shot mail %q for %q/%d: %w", seedKey, accountID, userID, err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return 0, false, fmt.Errorf("mailbox: reading one-shot mail result for %q/%d: %w", accountID, userID, err)
	}
	if inserted == 0 {
		if err := tx.Commit(); err != nil {
			return 0, false, fmt.Errorf("mailbox: committing one-shot delivery for %q/%d: %w", accountID, userID, err)
		}
		return 0, false, nil
	}
	id, err := insertDeliveredMail(ctx, tx, accountID, userID, mail, now)
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, fmt.Errorf("mailbox: committing one-shot delivery for %q/%d: %w", accountID, userID, err)
	}
	return id, true, nil
}

// SetRead 把一封邮件标成已读。
func (s *Store) SetRead(ctx context.Context, accountID string, userID int64, mailID int64) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE mailbox_messages SET is_read = ?
		 WHERE account_id = ? AND user_id = ? AND mail_id = ?`,
		IsRead, accountID, userID, mailID,
	); err != nil {
		return fmt.Errorf("mailbox: marking mail %d read for %q/%d: %w", mailID, accountID, userID, err)
	}
	return nil
}

// DeleteMail 删除一封邮件。
func (s *Store) DeleteMail(ctx context.Context, accountID string, userID int64, mailID int64) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM mailbox_messages WHERE account_id = ? AND user_id = ? AND mail_id = ?`,
		accountID, userID, mailID,
	); err != nil {
		return fmt.Errorf("mailbox: deleting mail %d for %q/%d: %w", mailID, accountID, userID, err)
	}
	return nil
}

// DeleteMails 批量删除邮件，返回删除行数。
func (s *Store) DeleteMails(ctx context.Context, accountID string, userID int64, mailIDs []int64) (int64, error) {
	if len(mailIDs) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(mailIDs))
	args := make([]any, 0, 2+len(mailIDs))
	args = append(args, accountID, userID)
	for index, mailID := range mailIDs {
		placeholders[index] = "?"
		args = append(args, mailID)
	}
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM mailbox_messages WHERE account_id = ? AND user_id = ? AND mail_id IN (`+
			strings.Join(placeholders, ", ")+`)`,
		args...,
	)
	if err != nil {
		return 0, fmt.Errorf("mailbox: deleting %d mails for %q/%d: %w", len(mailIDs), accountID, userID, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("mailbox: reading delete result for %q/%d: %w", accountID, userID, err)
	}
	return deleted, nil
}

// PruneExpired 删掉已过期邮件（只由列表接口调用，与 Python 一致）。
func (s *Store) PruneExpired(ctx context.Context, accountID string, userID int64, now int64) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM mailbox_messages WHERE account_id = ? AND user_id = ? AND expire_at <= ?`,
		accountID, userID, now,
	)
	if err != nil {
		return 0, fmt.Errorf("mailbox: pruning expired mails for %q/%d: %w", accountID, userID, err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("mailbox: reading prune result for %q/%d: %w", accountID, userID, err)
	}
	return deleted, nil
}

// MarkClaimed 把给定邮件标成已领取、写回附件状态，并把货币版本加一。
// mails 为空时只递增货币版本（Python 连已领取的邮件也会 bump）。
func (s *Store) MarkClaimed(ctx context.Context, accountID string, userID int64, mails []Mail, now int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("mailbox: beginning claim for %q/%d: %w", accountID, userID, err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, mail := range mails {
		payload, err := json.Marshal(mail.Attachments.Claimed())
		if err != nil {
			return 0, fmt.Errorf("mailbox: encoding claimed attachments for mail %d: %w", mail.ID, err)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE mailbox_messages SET is_get = ?, attachments = ?
			 WHERE account_id = ? AND user_id = ? AND mail_id = ?`,
			GetAward, string(payload), accountID, userID, mail.ID,
		); err != nil {
			return 0, fmt.Errorf("mailbox: marking mail %d claimed for %q/%d: %w", mail.ID, accountID, userID, err)
		}
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE mailbox_state SET currency_version = currency_version + 1, updated_at_ms = ?
		 WHERE account_id = ? AND user_id = ?`,
		now*1000, accountID, userID,
	); err != nil {
		return 0, fmt.Errorf("mailbox: bumping currency version for %q/%d: %w", accountID, userID, err)
	}

	var version int64
	err = tx.QueryRowContext(ctx,
		`SELECT currency_version FROM mailbox_state WHERE account_id = ? AND user_id = ?`,
		accountID, userID,
	).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("mailbox: bumping currency version for %q/%d: %w", accountID, userID, ErrStateMissing)
	}
	if err != nil {
		return 0, fmt.Errorf("mailbox: reading currency version for %q/%d: %w", accountID, userID, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("mailbox: committing claim for %q/%d: %w", accountID, userID, err)
	}
	return version, nil
}

type mailScanner interface {
	Scan(dest ...any) error
}

func scanMail(scanner mailScanner) (Mail, error) {
	var (
		mail    Mail
		payload string
	)
	if err := scanner.Scan(&mail.ID, &mail.Title, &mail.Contents, &mail.IsRead,
		&mail.IsGet, &mail.ExpireAt, &payload); err != nil {
		return Mail{}, err
	}
	attachments, err := decodeAttachments(payload)
	if err != nil {
		return Mail{}, err
	}
	mail.Attachments = attachments
	return mail, nil
}

func decodeAttachments(payload string) (Attachments, error) {
	payload = strings.TrimSpace(payload)
	if payload == "" {
		return Attachments{}, nil
	}
	var attachments Attachments
	if err := json.Unmarshal([]byte(payload), &attachments); err != nil {
		return Attachments{}, fmt.Errorf("decoding attachments %q: %w", payload, err)
	}
	return attachments, nil
}

type mailInserter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertMail(ctx context.Context, db mailInserter, accountID string, userID int64, mail Mail) error {
	payload, err := json.Marshal(mail.Attachments)
	if err != nil {
		return fmt.Errorf("mailbox: encoding attachments for mail %d: %w", mail.ID, err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO mailbox_messages
		 (account_id, user_id, mail_id, title, contents, is_read, is_get, expire_at, attachments)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		accountID, userID, mail.ID, mail.Title, mail.Contents,
		mail.IsRead, mail.IsGet, mail.ExpireAt, string(payload),
	); err != nil {
		return fmt.Errorf("mailbox: inserting mail %d for %q/%d: %w", mail.ID, accountID, userID, err)
	}
	return nil
}

// seedMails 是 Python SEED_MAILS 的逐封移植（id、文本、附件完全相同）。
func seedMails(now int64) []Mail {
	return []Mail{
		{
			ID:       1,
			Title:    "江湖邮驿·开箱礼",
			Contents: "少侠远来，一路风尘。\n\n这是江湖邮驿为你留的一份开箱礼：流云甘露二份、凝神丹五颗。\n点开此信即可领取，愿少侠行侠仗义、快意恩仇。",
			IsRead:   Unread,
			IsGet:    UngetAward,
			ExpireAt: now + 30*daySeconds,
			Attachments: Attachments{
				LocItems:      []Attachment{{ID: "liuyunganlu", Num: 2, State: ItemUnget}},
				NewCurrencies: []Attachment{{ID: "ningshendan", Num: 5, State: ItemUnget}},
				LocAttrs:      []Attachment{{ID: "pot", Num: 200, State: ItemUnget}},
			},
		},
		{
			ID:       2,
			Title:    "门派嘉奖·初入江湖",
			Contents: "掌门有言：\n\n你入门未久便能勤修不辍，特赐「小有侠义」称号一枚，另赏武学要领二十卷。望你日后扬我门楣。",
			IsRead:   Unread,
			IsGet:    UngetAward,
			ExpireAt: now + 30*daySeconds,
			Attachments: Attachments{
				NewCurrencies: []Attachment{{ID: "amartial", Num: 20, State: ItemUnget}},
				TitleItems:    []Attachment{{ID: "50174", Num: 1, State: ItemUnget}},
			},
		},
		{
			ID:       3,
			Title:    "系统告示·江湖规矩",
			Contents: "一、江湖恩怨，生死自负。\n二、副本所得，出本方定。\n三、邮件储存：未读三十日，已处理三日，逾期自毁。\n\n—— 江湖驿丞 谨启",
			IsRead:   IsRead,
			IsGet:    NotAward,
			ExpireAt: now + 30*daySeconds,
		},
	}
}
