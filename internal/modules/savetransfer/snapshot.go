package savetransfer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// snapshotAccount reads slot contents and independent gameplay tables from one SQLite snapshot.
func (s *Service) snapshotAccount(ctx context.Context, accountID string) (accountSnapshot, error) {
	if strings.TrimSpace(accountID) == "" {
		return accountSnapshot{}, fmt.Errorf("%w: empty account id", ErrState)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: beginning snapshot: %w", ErrState, err)
	}
	defer tx.Rollback()
	tables, err := findProgressTables(ctx, tx)
	if err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: %w", ErrState, err)
	}
	snapshot, err := s.snapshotInTx(ctx, tx, accountID, tables)
	if err != nil {
		return accountSnapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: committing snapshot: %w", ErrState, err)
	}
	return snapshot, nil
}

func (s *Service) snapshotInTx(ctx context.Context, tx *sql.Tx, accountID string, tables progressTables) (accountSnapshot, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT slot_index, role_id, userid, active
		 FROM account_slots WHERE account_id = ? ORDER BY slot_index`,
		accountID,
	)
	if err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: listing slots: %v", ErrState, err)
	}
	type slotRow struct {
		index  int
		roleID string
		userID int64
		active bool
	}
	slots := make([]slotRow, 0, maxRoles)
	for rows.Next() {
		var slot slotRow
		if err := rows.Scan(&slot.index, &slot.roleID, &slot.userID, &slot.active); err != nil {
			_ = rows.Close()
			return accountSnapshot{}, fmt.Errorf("%w: scanning slot: %v", ErrState, err)
		}
		slots = append(slots, slot)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return accountSnapshot{}, fmt.Errorf("%w: iterating slots: %v", ErrState, err)
	}
	if err := rows.Close(); err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: closing slots: %v", ErrState, err)
	}

	snapshot := accountSnapshot{AccountID: accountID, CreatedAt: s.now().UTC()}
	seenRoles := make(map[string]struct{}, len(slots))
	activeSlot := 0
	var totalSize int64
	for _, slot := range slots {
		if slot.active {
			if activeSlot != 0 {
				return accountSnapshot{}, fmt.Errorf("%w: multiple active slots %d/%d", ErrState, activeSlot, slot.index)
			}
			activeSlot = slot.index
		}
		if slot.roleID == "" && slot.userID == 0 {
			snapshot.EmptySlots = append(snapshot.EmptySlots, slot.index)
			continue
		}
		if slot.roleID == "" {
			return accountSnapshot{}, fmt.Errorf("%w: slot %d has userid without role id", ErrState, slot.index)
		}
		if _, dup := seenRoles[slot.roleID]; dup {
			return accountSnapshot{}, fmt.Errorf("%w: role %s appears in more than one slot", ErrState, slot.roleID)
		}
		var roleID string
		var userID int64
		var document []byte
		var size int64
		err := tx.QueryRowContext(ctx,
			`SELECT role_id, userid, length(document), CASE WHEN length(document) <= ? THEN document END
			 FROM role_saves WHERE account_id = ? AND role_id = ?`,
			maxFileBytes, accountID, slot.roleID,
		).Scan(&roleID, &userID, &size, &document)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return accountSnapshot{}, fmt.Errorf("%w: slot %d role %s has no save", ErrState, slot.index, slot.roleID)
		case err != nil:
			return accountSnapshot{}, fmt.Errorf("%w: reading role %s: %v", ErrState, slot.roleID, err)
		}
		if size > maxFileBytes {
			return accountSnapshot{}, fmt.Errorf("%w: role %s is %d bytes", ErrLimit, roleID, size)
		}
		totalSize += size
		if totalSize > maxTotalBytes {
			return accountSnapshot{}, fmt.Errorf("%w: account role documents total %d bytes", ErrLimit, totalSize)
		}
		if slot.userID > 0 && userID > 0 && slot.userID != userID {
			return accountSnapshot{}, fmt.Errorf("%w: role %s userid %d (slot %d)", ErrState, roleID, userID, slot.userID)
		}
		effectiveUserID := slot.userID
		if effectiveUserID == 0 {
			effectiveUserID = userID
		}
		if effectiveUserID <= 0 {
			return accountSnapshot{}, fmt.Errorf("%w: slot %d has no userid", ErrState, slot.index)
		}
		if _, err := validateRoleDocument(document, effectiveUserID); err != nil {
			return accountSnapshot{}, fmt.Errorf("%w: slot %d role %s: %v", ErrState, slot.index, roleID, err)
		}
		seenRoles[slot.roleID] = struct{}{}
		snapshot.Roles = append(snapshot.Roles, roleSnapshot{
			RoleID:    roleID,
			UserID:    effectiveUserID,
			SlotIndex: slot.index,
			Document:  document,
		})
	}
	if activeSlot == 0 && len(slots) != 0 {
		activeSlot = slots[0].index
	}
	snapshot.Active = activeSlot
	if err := readProgress(ctx, tx, &snapshot, tables); err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: %w", ErrState, err)
	}
	return snapshot, nil
}

func writeRoleSaves(ctx context.Context, tx *sql.Tx, plan restorePlan) error {
	snapshot, now := plan.snapshot, plan.now
	accountID := snapshot.AccountID
	if _, err := tx.ExecContext(ctx, `DELETE FROM role_saves WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("%w: clearing role saves: %v", ErrRestore, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_slots WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("%w: clearing account slots: %v", ErrRestore, err)
	}
	for _, slot := range snapshot.EmptySlots {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO account_slots (account_id, slot_index, active, updated_at_ms) VALUES (?, ?, ?, ?)`,
			accountID, slot, slot == snapshot.Active, now,
		); err != nil {
			return fmt.Errorf("%w: writing empty slot %d: %w", ErrRestore, slot, err)
		}
	}
	for _, role := range snapshot.Roles {
		sum := sha256.Sum256(role.Document)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO role_saves
			 (account_id, role_id, userid, slot_index, document, sha256, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			accountID, role.RoleID, role.UserID, role.SlotIndex, role.Document,
			hex.EncodeToString(sum[:]), now,
		); err != nil {
			return fmt.Errorf("%w: writing role %s: %v", ErrRestore, role.RoleID, err)
		}
		active := 0
		if role.SlotIndex == snapshot.Active {
			active = 1
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO account_slots
			 (account_id, slot_index, role_id, userid, active, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			accountID, role.SlotIndex, role.RoleID, role.UserID, active, now,
		); err != nil {
			return fmt.Errorf("%w: writing slot %d: %v", ErrRestore, role.SlotIndex, err)
		}
	}
	return nil
}
