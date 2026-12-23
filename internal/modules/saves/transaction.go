package saves

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// InTransaction runs fn on the saves database and commits its changes together.
// Use tx for database operations in fn because the store may use one connection.
func (s *Store) InTransaction(ctx context.Context, fn func(*sql.Tx) error) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saves: beginning transaction: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("saves: rolling back transaction: %w", rollbackErr))
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("saves: committing transaction: %w", err)
	}
	return nil
}

// GetRoleInTx reads the specific account's saved role in tx.
func GetRoleInTx(ctx context.Context, tx *sql.Tx, accountID string, userID int64) (RoleSave, error) {
	var save RoleSave
	err := tx.QueryRowContext(ctx, `SELECT account_id, role_id, userid, slot_index, document
		FROM role_saves WHERE account_id = ? AND userid = ?`, accountID, userID).
		Scan(&save.AccountID, &save.RoleID, &save.UserID, &save.SlotIndex, &save.Document)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleSave{}, ErrNoSave
	}
	if err != nil {
		return RoleSave{}, fmt.Errorf("saves: reading role in transaction: %w", err)
	}
	return save, nil
}

// UpdateRoleInTx updates a role document without changing the account's active slot.
func UpdateRoleInTx(ctx context.Context, tx *sql.Tx, save RoleSave) error {
	sum := sha256.Sum256(save.Document)
	result, err := tx.ExecContext(ctx, `UPDATE role_saves SET document = ?, sha256 = ?, updated_at_ms = ?
		WHERE account_id = ? AND role_id = ? AND userid = ?`,
		save.Document, hex.EncodeToString(sum[:]), time.Now().UnixMilli(),
		save.AccountID, save.RoleID, save.UserID,
	)
	if err != nil {
		return fmt.Errorf("saves: updating role in transaction: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("saves: counting updated roles: %w", err)
	}
	if count == 0 {
		return ErrNoSave
	}
	return nil
}

// LocalRoles returns actual saved rows with a positive user id, excluding the requested role.
func (s *Store) LocalRoles(ctx context.Context, accountID string, userID int64) ([]RoleSave, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT account_id, role_id, userid, slot_index, document
		FROM role_saves WHERE userid > 0 AND (account_id != ? OR userid != ?)
		ORDER BY account_id, userid, role_id`, accountID, userID)
	if err != nil {
		return nil, fmt.Errorf("saves: finding local roles: %w", err)
	}
	defer rows.Close()
	roles := []RoleSave{}
	for rows.Next() {
		var save RoleSave
		if err := rows.Scan(&save.AccountID, &save.RoleID, &save.UserID, &save.SlotIndex, &save.Document); err != nil {
			return nil, fmt.Errorf("saves: scanning local role: %w", err)
		}
		roles = append(roles, save)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("saves: iterating local roles: %w", err)
	}
	return roles, nil
}
