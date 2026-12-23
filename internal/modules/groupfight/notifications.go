package groupfight

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// Notification is a local groupfight notice addressed to one saved role.
type Notification struct {
	AccountID string
	UserID    int64
	Key       string
	Title     string
	Text      string
}

// WithNotificationSink sets the local publisher. The sink may receive an already
// published key again if the process stops before recording delivery.
func WithNotificationSink(sink func(context.Context, Notification) error) Option {
	return func(s *Service) {
		s.notify = sink
	}
}

func queueNotice(ctx context.Context, tx *sql.Tx, roomID int64, notice Notification) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO groupfight_notices (room_id, account_id, user_id, notice_key, title, body)
		VALUES (?, ?, ?, ?, ?, ?)`, roomID, notice.AccountID, notice.UserID, notice.Key, notice.Title, notice.Text)
	if err != nil {
		return fmt.Errorf("groupfight: queueing notice: %w", err)
	}
	return nil
}

func queueRoomFull(ctx context.Context, tx *sql.Tx, room *roomState) error {
	for _, member := range room.Members {
		notice := Notification{
			AccountID: member.AccountID,
			UserID:    member.UserID,
			Key:       fmt.Sprintf("groupfight:room-full:%d:%d", room.ID, member.UID),
			Title:     "群英会房间已满",
			Text:      fmt.Sprintf("%s的七位侠客已入场。", room.Name),
		}
		if err := queueNotice(ctx, tx, room.ID, notice); err != nil {
			return err
		}
	}
	return nil
}

func queueBattleResult(ctx context.Context, tx *sql.Tx, roomID int64, homeID roledata.Identity, home *state, opponent roomMember) error {
	result := "落败"
	otherResult := "获胜"
	if home.LastReport.Win {
		result, otherResult = otherResult, result
	}
	key := fmt.Sprintf("groupfight:battle-result:%d:%s:%d:", roomID, home.UID, home.HomeFightTimes)
	notices := []Notification{
		{
			AccountID: homeID.AccountID,
			UserID:    homeID.UserID,
			Key:       key + home.UID,
			Title:     "群英会战报",
			Text:      fmt.Sprintf("你挑战了%s，%s。", home.LastReport.OppName, result),
		},
		{
			AccountID: opponent.AccountID,
			UserID:    opponent.UserID,
			Key:       key + strconv.FormatInt(opponent.UID, 10),
			Title:     "群英会战报",
			Text:      fmt.Sprintf("%s向你发起了挑战，你%s。", home.UserName, otherResult),
		},
	}
	for _, notice := range notices {
		if err := queueNotice(ctx, tx, roomID, notice); err != nil {
			return err
		}
	}
	return nil
}

type pendingNotice struct {
	ID int64
	Notification
}

func pendingNotices(ctx context.Context, tx *sql.Tx, member roledata.Identity) ([]pendingNotice, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, account_id, user_id, notice_key, title, body
		FROM groupfight_notices WHERE delivered = 0 AND (room_id IN (
		    SELECT room_id FROM groupfight_members WHERE account_id = ? AND user_id = ?
		) OR (account_id = ? AND user_id = ?)) ORDER BY id`,
		member.AccountID, member.UserID, member.AccountID, member.UserID)
	if err != nil {
		return nil, fmt.Errorf("groupfight: reading pending notices: %w", err)
	}
	defer rows.Close()
	out := []pendingNotice{}
	for rows.Next() {
		var notice pendingNotice
		if err := rows.Scan(&notice.ID, &notice.AccountID, &notice.UserID, &notice.Key, &notice.Title, &notice.Text); err != nil {
			return nil, fmt.Errorf("groupfight: scanning notice: %w", err)
		}
		out = append(out, notice)
	}
	return out, rows.Err()
}

func (s *Service) flushNotices(ctx context.Context, member roledata.Identity) {
	if err := s.deliverNotices(ctx, member); err != nil {
		s.log.ErrorContext(ctx, "groupfight notices remain pending", "err", err)
	}
}

// deliverNotices runs after the domain transaction commits. It is called under
// the service mutex and never invokes the sink while a DB transaction is open.
func (s *Service) deliverNotices(ctx context.Context, member roledata.Identity) error {
	if s.notify == nil {
		return nil
	}
	var notices []pendingNotice
	if err := s.roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		var err error
		notices, err = pendingNotices(ctx, tx.SQL, member)
		return err
	}); err != nil {
		return err
	}
	var deliveryErr error
	for _, notice := range notices {
		err := s.notify(ctx, notice.Notification)
		lastError := ""
		if err != nil {
			lastError = err.Error()
			deliveryErr = errors.Join(deliveryErr, fmt.Errorf("groupfight: delivering notice %q: %w", notice.Key, err))
		}
		if recordErr := s.roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
			_, recordErr := tx.SQL.ExecContext(ctx, `UPDATE groupfight_notices
				SET delivered = ?, last_error = ? WHERE id = ? AND delivered = 0`, err == nil, lastError, notice.ID)
			return recordErr
		}); recordErr != nil {
			deliveryErr = errors.Join(deliveryErr, fmt.Errorf("groupfight: recording notice %q: %w", notice.Key, recordErr))
		}
	}
	return deliveryErr
}
