package savetransfer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// snapshotAccount 在一个 SQLite 读事务里取出账号的全部存档位与角色档。
// 角色档就是客户端 save 的原始字节，各业务模块的 state 都在其中的命名空间键内，
// 因此不需要为每个模块单独枚举文件。
func (s *Service) snapshotAccount(ctx context.Context, accountID string) (accountSnapshot, error) {
	if strings.TrimSpace(accountID) == "" {
		return accountSnapshot{}, fmt.Errorf("%w: empty account id", ErrState)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: beginning snapshot: %v", ErrState, err)
	}
	defer func() { _ = tx.Rollback() }()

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
	for _, slot := range slots {
		if slot.roleID == "" && slot.userID == 0 {
			continue // 空存档位不是进度数据
		}
		if slot.roleID == "" {
			return accountSnapshot{}, fmt.Errorf("%w: slot %d has userid without role id", ErrState, slot.index)
		}
		if _, dup := seenRoles[slot.roleID]; dup {
			return accountSnapshot{}, fmt.Errorf("%w: role %s appears in more than one slot", ErrState, slot.roleID)
		}
		var roleID string
		var userID int64
		var slotIndex int
		var document []byte
		err := tx.QueryRowContext(ctx,
			`SELECT role_id, userid, slot_index, document
			 FROM role_saves WHERE account_id = ? AND role_id = ?`,
			accountID, slot.roleID,
		).Scan(&roleID, &userID, &slotIndex, &document)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return accountSnapshot{}, fmt.Errorf("%w: slot %d role %s has no save", ErrState, slot.index, slot.roleID)
		case err != nil:
			return accountSnapshot{}, fmt.Errorf("%w: reading role %s: %v", ErrState, slot.roleID, err)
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
		if slot.active {
			if activeSlot != 0 && activeSlot != slot.index {
				return accountSnapshot{}, fmt.Errorf("%w: multiple active slots %d/%d", ErrState, activeSlot, slot.index)
			}
			activeSlot = slot.index
		}
		seenRoles[slot.roleID] = struct{}{}
		snapshot.Roles = append(snapshot.Roles, roleSnapshot{
			RoleID:    roleID,
			UserID:    effectiveUserID,
			SlotIndex: slot.index,
			Document:  document,
		})
	}
	sort.Slice(snapshot.Roles, func(i, j int) bool {
		return snapshot.Roles[i].SlotIndex < snapshot.Roles[j].SlotIndex
	})
	if activeSlot == 0 && len(snapshot.Roles) > 0 {
		activeSlot = snapshot.Roles[0].SlotIndex
	}
	snapshot.Active = activeSlot
	for i := range snapshot.Roles {
		snapshot.Roles[i].Active = snapshot.Roles[i].SlotIndex == activeSlot
	}
	if err := tx.Commit(); err != nil {
		return accountSnapshot{}, fmt.Errorf("%w: committing snapshot: %v", ErrState, err)
	}
	return snapshot, nil
}

// restoreAccount 在一个事务里整体替换账号的 role_saves 与 account_slots：
// 先删后插，任何一步失败都会回滚，账号保持导入前的状态（幂等）。
func (s *Service) restoreAccount(ctx context.Context, accountID string, snapshot accountSnapshot) error {
	if snapshot.AccountID != accountID {
		return fmt.Errorf("%w: snapshot account %q", ErrAccountMismatch, snapshot.AccountID)
	}
	if err := validateSnapshot(snapshot); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%w: beginning restore: %v", ErrRestore, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM role_saves WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("%w: clearing role saves: %v", ErrRestore, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM account_slots WHERE account_id = ?`, accountID); err != nil {
		return fmt.Errorf("%w: clearing account slots: %v", ErrRestore, err)
	}
	now := s.now().UnixMilli()
	activeUserID := int64(0)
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
			activeUserID = role.UserID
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
	// accounts 归 account 模块所有；存在时同步活动角色指针，避免 login(0)
	// 继续指向已被替换的旧 userid。表不存在时（独立测试/裁剪部署）跳过。
	var exists int
	err = tx.QueryRowContext(ctx,
		`SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'accounts' LIMIT 1`,
	).Scan(&exists)
	switch {
	case err == nil && exists == 1 && activeUserID > 0:
		if _, err := tx.ExecContext(ctx,
			`UPDATE accounts SET active_userid = ?, updated_at_ms = ? WHERE account_id = ?`,
			activeUserID, now, accountID,
		); err != nil {
			return fmt.Errorf("%w: updating active role: %v", ErrRestore, err)
		}
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: checking accounts table: %v", ErrRestore, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%w: committing restore: %v", ErrRestore, err)
	}
	return nil
}
