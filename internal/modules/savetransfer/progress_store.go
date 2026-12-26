package savetransfer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

type progressTables struct {
	accounts bool
	wallet   bool
	mailbox  bool
	notices  bool
}

func findProgressTables(ctx context.Context, tx *sql.Tx) (progressTables, error) {
	var tables progressTables
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'accounts'),
		EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'wallets'),
		EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'mailbox_state'),
		EXISTS (SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'mailbox_notices')`,
	).Scan(&tables.accounts, &tables.wallet, &tables.mailbox, &tables.notices)
	if err != nil {
		return tables, fmt.Errorf("checking portable state tables: %w", err)
	}
	return tables, nil
}

func readProgress(ctx context.Context, tx *sql.Tx, snapshot *accountSnapshot, tables progressTables) error {
	progress := &accountProgress{
		SlotsBought: 1,
		Profiles:    []roleProfile{},
		Wallets:     []walletBalance{},
		Mailboxes:   []mailboxSnapshot{},
		Notices:     []noticeSnapshot{},
	}
	snapshot.Progress = progress
	accountID := snapshot.AccountID
	if tables.accounts {
		err := tx.QueryRowContext(ctx, `SELECT slots_bought FROM accounts WHERE account_id = ?`, accountID).
			Scan(&progress.SlotsBought)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("reading slot entitlement: %w", err)
		}
	}
	if tables.wallet {
		balances, err := readWallet(ctx, tx, accountID, "", 0)
		if err != nil {
			return err
		}
		progress.Wallets = append(progress.Wallets, balances...)
	}
	for _, slot := range snapshot.EmptySlots {
		if slot > progress.SlotsBought {
			progress.SlotsBought = slot
		}
	}
	for _, role := range snapshot.Roles {
		if role.SlotIndex > progress.SlotsBought {
			// 旧库可能出现已占用槽位高于 slots_bought 的情况（archive.Slots 同口径会抬升），
			// 导出时归一化，避免导入后被列表隐藏。
			progress.SlotsBought = role.SlotIndex
		}
		if tables.accounts {
			profile := roleProfile{UserID: role.UserID}
			err := tx.QueryRowContext(ctx,
				`SELECT name, created_at_ms FROM account_roles WHERE account_id = ? AND userid = ?`,
				accountID, role.UserID,
			).Scan(&profile.Name, &profile.CreatedAt)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("reading role profile: %w", err)
			}
			if err == nil {
				progress.Profiles = append(progress.Profiles, profile)
			}
		}
		if tables.wallet {
			balances, err := readWallet(ctx, tx, accountID, strconv.FormatInt(role.UserID, 10), role.UserID)
			if err != nil {
				return err
			}
			progress.Wallets = append(progress.Wallets, balances...)
		}
		if tables.mailbox {
			box, found, err := readMailbox(ctx, tx, accountID, role.UserID, tables.wallet)
			if err != nil {
				return err
			}
			if found {
				progress.Mailboxes = append(progress.Mailboxes, box)
			}
		}
		if tables.notices {
			notices, err := readNotices(ctx, tx, accountID, role.UserID)
			if err != nil {
				return err
			}
			progress.Notices = append(progress.Notices, notices...)
		}
	}
	return nil
}

func readNotices(ctx context.Context, tx *sql.Tx, accountID string, userID int64) ([]noticeSnapshot, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT notice_key, title, contents, delivered_at FROM mailbox_notices WHERE account_id = ? AND user_id = ? ORDER BY id`,
		accountID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("reading mailbox notices: %w", err)
	}
	defer rows.Close()
	notices := []noticeSnapshot{}
	var bytesRead int64
	for rows.Next() {
		notice := noticeSnapshot{UserID: userID}
		if err := rows.Scan(&notice.Key, &notice.Title, &notice.Contents, &notice.DeliveredAt); err != nil {
			return nil, fmt.Errorf("reading mailbox notice: %w", err)
		}
		bytesRead += int64(len(notice.Key) + len(notice.Title) + len(notice.Contents))
		if bytesRead > maxFileBytes {
			return nil, fmt.Errorf("%w: mailbox notices exceed portable size", ErrLimit)
		}
		notices = append(notices, notice)
	}
	return notices, rows.Err()
}

func readWallet(ctx context.Context, tx *sql.Tx, accountID, roleID string, userID int64) ([]walletBalance, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT currency, balance FROM wallets WHERE account_id = ? AND role_id = ? ORDER BY currency`,
		accountID, roleID,
	)
	if err != nil {
		return nil, fmt.Errorf("reading wallet: %w", err)
	}
	defer rows.Close()
	balances := []walletBalance{}
	for rows.Next() {
		balance := walletBalance{UserID: userID}
		if err := rows.Scan(&balance.Currency, &balance.Balance); err != nil {
			return nil, fmt.Errorf("reading wallet balance: %w", err)
		}
		balances = append(balances, balance)
	}
	return balances, rows.Err()
}

func readMailbox(ctx context.Context, tx *sql.Tx, accountID string, userID int64, hasWallet bool) (mailboxSnapshot, bool, error) {
	box := mailboxSnapshot{UserID: userID, Messages: []mailMessage{}}
	err := tx.QueryRowContext(ctx, `SELECT next_id, currency_version FROM mailbox_state WHERE account_id = ? AND user_id = ?`,
		accountID, userID,
	).Scan(&box.NextID, &box.CurrencyVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return box, false, nil
	}
	if err != nil {
		return box, false, fmt.Errorf("reading mailbox: %w", err)
	}
	rows, err := queryMailboxMessages(ctx, tx, accountID, userID, hasWallet)
	if err != nil {
		return box, false, fmt.Errorf("reading mailbox messages: %w", err)
	}
	defer rows.Close()
	var bytesRead int64
	for rows.Next() {
		var message mailMessage
		var attachments string
		var delta, balance, created sql.NullInt64
		if err := rows.Scan(&message.ID, &message.Title, &message.Contents, &message.IsRead, &message.IsGet,
			&message.ExpireAt, &attachments, &delta, &balance, &created,
		); err != nil {
			return box, false, fmt.Errorf("reading mail: %w", err)
		}
		bytesRead += int64(len(message.Title) + len(message.Contents) + len(attachments))
		if bytesRead > maxFileBytes {
			return box, false, fmt.Errorf("%w: mailbox exceeds portable size", ErrLimit)
		}
		message.Attachments = []byte(attachments)
		if delta.Valid {
			message.Claim = &mailClaim{Delta: delta.Int64, BalanceAfter: balance.Int64, CreatedAt: created.Int64}
		}
		box.Messages = append(box.Messages, message)
	}
	return box, true, rows.Err()
}

func queryMailboxMessages(ctx context.Context, tx *sql.Tx, accountID string, userID int64, hasWallet bool) (*sql.Rows, error) {
	const fields = `SELECT m.mail_id, m.title, m.contents, m.is_read, m.is_get, m.expire_at, m.attachments, `
	const scope = ` WHERE m.account_id = ? AND m.user_id = ? ORDER BY m.seq`
	if !hasWallet {
		return tx.QueryContext(ctx, fields+`NULL, NULL, NULL FROM mailbox_messages m`+scope, accountID, userID)
	}
	return tx.QueryContext(ctx, fields+`t.delta, t.balance_after, t.created_at_ms FROM mailbox_messages m
		LEFT JOIN wallet_transactions t ON t.account_id = m.account_id AND t.reference = 'mailbox'
			AND t.idempotency_key = ? || m.mail_id || ':' || ? AND t.role_id = '' AND t.currency = ?`+scope,
		mailClaimPrefix(accountID, userID), wallet.AccountCurrency, wallet.AccountCurrency, accountID, userID,
	)
}

func hasMailClaims(mailboxes []mailboxSnapshot) bool {
	for _, box := range mailboxes {
		for _, message := range box.Messages {
			if message.Claim != nil {
				return true
			}
		}
	}
	return false
}

func restoreProgress(ctx context.Context, tx *sql.Tx, current accountSnapshot, plan restorePlan) error {
	progress := plan.snapshot.Progress
	if progress == nil {
		return nil
	}
	accountID := plan.snapshot.AccountID

	// Only clear buckets belonging to the replaced slots and the account wallet.
	// Payment events and other ledger replay keys stay in the destination database.
	users := make(map[int64]struct{}, len(current.Roles)+len(plan.snapshot.Roles))
	for _, role := range current.Roles {
		users[role.UserID] = struct{}{}
	}
	for _, role := range plan.snapshot.Roles {
		users[role.UserID] = struct{}{}
	}
	if plan.tables.wallet {
		if _, err := tx.ExecContext(ctx, `DELETE FROM wallets WHERE account_id = ? AND role_id = ''`, accountID); err != nil {
			return fmt.Errorf("clearing account wallet: %w", err)
		}
	}
	for userID := range users {
		if err := clearRoleProgress(ctx, tx, plan, userID); err != nil {
			return err
		}
	}
	for _, balance := range progress.Wallets {
		roleID := ""
		if balance.UserID != 0 {
			roleID = strconv.FormatInt(plan.userIDs[balance.UserID], 10)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO wallets (account_id, role_id, currency, balance, updated_at_ms) VALUES (?, ?, ?, ?, ?)`,
			accountID, roleID, balance.Currency, balance.Balance, plan.now,
		); err != nil {
			return fmt.Errorf("restoring wallet: %w", err)
		}
	}
	for _, box := range progress.Mailboxes {
		if err := restoreMailbox(ctx, tx, plan, box); err != nil {
			return err
		}
	}
	for _, notice := range progress.Notices {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mailbox_notices
			(account_id, user_id, notice_key, title, contents, delivered_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(account_id, user_id, notice_key) DO UPDATE SET
			delivered_at = COALESCE(mailbox_notices.delivered_at, excluded.delivered_at)`,
			accountID, plan.userIDs[notice.UserID], notice.Key, notice.Title, notice.Contents, notice.DeliveredAt,
		); err != nil {
			return fmt.Errorf("restoring mailbox notice: %w", err)
		}
	}
	return nil
}

func clearRoleProgress(ctx context.Context, tx *sql.Tx, plan restorePlan, userID int64) error {
	accountID := plan.snapshot.AccountID
	if plan.tables.wallet {
		if _, err := tx.ExecContext(ctx, `DELETE FROM wallets WHERE account_id = ? AND role_id = ?`,
			accountID, strconv.FormatInt(userID, 10),
		); err != nil {
			return fmt.Errorf("clearing role wallet: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM wallet_transactions WHERE account_id = ? AND reference = 'mailbox' AND instr(idempotency_key, ?) = 1`,
			accountID, mailClaimPrefix(accountID, userID),
		); err != nil {
			return fmt.Errorf("clearing role mail receipts: %w", err)
		}
	}
	if plan.tables.mailbox {
		if _, err := tx.ExecContext(ctx, `DELETE FROM mailbox_messages WHERE account_id = ? AND user_id = ?`, accountID, userID); err != nil {
			return fmt.Errorf("clearing mailbox messages: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM mailbox_state WHERE account_id = ? AND user_id = ?`, accountID, userID); err != nil {
			return fmt.Errorf("clearing mailbox: %w", err)
		}
	}
	return nil
}

func restoreMailbox(ctx context.Context, tx *sql.Tx, plan restorePlan, box mailboxSnapshot) error {
	accountID, userID := plan.snapshot.AccountID, plan.userIDs[box.UserID]
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO mailbox_state (account_id, user_id, next_id, currency_version, updated_at_ms) VALUES (?, ?, ?, ?, ?)`,
		accountID, userID, box.NextID, box.CurrencyVersion, plan.now,
	); err != nil {
		return fmt.Errorf("restoring mailbox: %w", err)
	}
	for _, message := range box.Messages {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO mailbox_messages
			(account_id, user_id, mail_id, title, contents, is_read, is_get, expire_at, attachments)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			accountID, userID, message.ID, message.Title, message.Contents,
			message.IsRead, message.IsGet, message.ExpireAt, string(message.Attachments),
		); err != nil {
			return fmt.Errorf("restoring mailbox message: %w", err)
		}
		if claim := message.Claim; claim != nil {
			key := fmt.Sprintf("%s%d:%s", mailClaimPrefix(accountID, userID), message.ID, wallet.AccountCurrency)
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO wallet_transactions
				(idempotency_key, account_id, role_id, currency, delta, balance_after, reference, created_at_ms)
				VALUES (?, ?, '', ?, ?, ?, 'mailbox', ?)`,
				key, accountID, wallet.AccountCurrency, claim.Delta, claim.BalanceAfter, claim.CreatedAt,
			); err != nil {
				return fmt.Errorf("restoring mailbox claim receipt: %w", err)
			}
		}
	}
	return nil
}

func mailClaimPrefix(accountID string, userID int64) string {
	return fmt.Sprintf("mailbox:%s:%d:", accountID, userID)
}
