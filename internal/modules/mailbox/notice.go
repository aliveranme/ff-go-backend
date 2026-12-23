package mailbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const pendingNoticeLimit = 16

// Notice is a text-only message from a local game producer. The key identifies
// the event for one account and role across retries and restarts.
type Notice struct {
	AccountID string
	UserID    int64
	Key       string
	Title     string
	Text      string
}

// DeliverNotice queues a notice and delivers it to the recipient's mailbox
// before returning. A retry uses the original queued text and can resume delivery.
func (s *Service) DeliverNotice(ctx context.Context, notice Notice) error {
	id, err := s.EnqueueNotice(ctx, notice)
	if err != nil {
		return err
	}
	acknowledged, err := s.AcknowledgeNotice(ctx, id)
	if err != nil {
		return err
	}
	if !acknowledged {
		return fmt.Errorf("mailbox: queued notice %d disappeared", id)
	}
	return nil
}

// EnqueueNotice persists a notice from a trusted local producer and returns its
// queue ID. The first payload for each account, role and key is retained.
func (s *Service) EnqueueNotice(ctx context.Context, notice Notice) (int64, error) {
	notice.AccountID = strings.TrimSpace(notice.AccountID)
	missingRecipient := notice.AccountID == "" || notice.UserID <= 0
	missingText := strings.TrimSpace(notice.Title) == "" && strings.TrimSpace(notice.Text) == ""
	if missingRecipient || strings.TrimSpace(notice.Key) == "" || missingText {
		return 0, fmt.Errorf("mailbox: queuing notice: %w", ErrInvalidRequest)
	}
	return s.store.enqueueNotice(ctx, notice)
}

// PendingNotices counts local notices still awaiting delivery.
func (s *Service) PendingNotices(ctx context.Context) (int64, error) {
	return s.store.pendingNotices(ctx)
}

// AcknowledgeNotice delivers a persisted notice. It reports true only for a
// known ID whose delivery has committed, including a replay of that ID.
func (s *Service) AcknowledgeNotice(ctx context.Context, id int64) (bool, error) {
	return s.store.deliverNotice(ctx, id, s.now().Unix())
}

func (s *Service) retryPendingNotices(ctx context.Context, accountID string, userID, now int64) error {
	ids, err := s.store.pendingNoticeIDs(ctx, accountID, userID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := s.store.deliverNotice(ctx, id, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) enqueueNotice(ctx context.Context, notice Notice) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO mailbox_notices (account_id, user_id, notice_key, title, contents)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (account_id, user_id, notice_key) DO UPDATE SET notice_key = excluded.notice_key
		 RETURNING id`,
		notice.AccountID, notice.UserID, notice.Key, notice.Title, notice.Text,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("mailbox: queuing notice: %w", err)
	}
	return id, nil
}

func (s *Store) pendingNotices(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM mailbox_notices WHERE delivered_at IS NULL`,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("mailbox: counting pending notices: %w", err)
	}
	return count, nil
}

func (s *Store) pendingNoticeIDs(ctx context.Context, accountID string, userID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM mailbox_notices
		 WHERE account_id = ? AND user_id = ? AND delivered_at IS NULL
		 ORDER BY id LIMIT ?`,
		accountID, userID, pendingNoticeLimit,
	)
	if err != nil {
		return nil, fmt.Errorf("mailbox: finding pending notices: %w", err)
	}
	defer func() { _ = rows.Close() }()

	ids := make([]int64, 0, pendingNoticeLimit)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("mailbox: reading pending notice id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("mailbox: iterating pending notice ids: %w", err)
	}
	return ids, nil
}

func (s *Store) deliverNotice(ctx context.Context, id int64, now int64) (delivered bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("mailbox: beginning notice delivery: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("mailbox: rolling back notice %d: %w", id, rollbackErr))
		}
	}()

	var accountID string
	var userID int64
	mail := Mail{
		IsRead:   Unread,
		IsGet:    NotAward,
		ExpireAt: now + seedExpireDays*daySeconds,
	}
	// The write acquires the SQLite writer lock before the mailbox state is read.
	// A failed mailbox insert rolls back the acknowledgement with it.
	err = tx.QueryRowContext(ctx,
		`UPDATE mailbox_notices SET delivered_at = ?
		 WHERE id = ? AND delivered_at IS NULL
		 RETURNING account_id, user_id, title, contents`,
		now, id,
	).Scan(&accountID, &userID, &mail.Title, &mail.Contents)
	if errors.Is(err, sql.ErrNoRows) {
		err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM mailbox_notices WHERE id = ? AND delivered_at IS NOT NULL)`, id,
		).Scan(&delivered)
		if err != nil {
			return false, fmt.Errorf("mailbox: finding delivered notice %d: %w", id, err)
		}
		return delivered, nil
	}
	if err != nil {
		return false, fmt.Errorf("mailbox: acknowledging notice %d: %w", id, err)
	}
	if _, err := ensureState(ctx, tx, accountID, userID, now); err != nil {
		return false, err
	}
	if _, err := insertDeliveredMail(ctx, tx, accountID, userID, mail, now); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("mailbox: committing delivery of notice %d: %w", id, err)
	}
	return true, nil
}
