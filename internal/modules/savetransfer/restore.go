package savetransfer

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"uuid"
)

func newImportReceipt() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generating import receipt: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

type restorePlan struct {
	snapshot accountSnapshot
	tables   progressTables
	now      int64
	userIDs  map[int64]int64 // Source user ID to destination user ID.
}

func (s *Service) restoreAccount(ctx context.Context, accountID string, snapshot accountSnapshot, upload bool) (backupRecord, string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return backupRecord{}, "", fmt.Errorf("%w: beginning restore: %w", ErrRestore, err)
	}
	defer tx.Rollback()
	tables, err := findProgressTables(ctx, tx)
	if err != nil {
		return backupRecord{}, "", fmt.Errorf("%w: %w", ErrRestore, err)
	}
	current, err := s.snapshotInTx(ctx, tx, accountID, tables)
	if err != nil {
		return backupRecord{}, "", fmt.Errorf("%w: %w", ErrBackupFailed, err)
	}
	plan, err := planRestore(ctx, tx, current, snapshot, tables, upload)
	if err != nil {
		return backupRecord{}, "", err
	}
	plan.now = s.now().UnixMilli()

	// Hold the same database snapshot through preimport backup and restore. If
	// writing the backup fails, the transaction has not written any data.
	backup, err := s.writeBackup(ctx, accountID, current, preimportPrefix)
	if err != nil {
		return backupRecord{}, "", fmt.Errorf("%w: %w", ErrBackupFailed, err)
	}
	if err := restoreProfiles(ctx, tx, current, plan); err != nil {
		return backup, "", fmt.Errorf("%w: %w", ErrRestore, err)
	}
	if err := writeRoleSaves(ctx, tx, plan); err != nil {
		return backup, "", err
	}
	if err := restoreProgress(ctx, tx, current, plan); err != nil {
		return backup, "", fmt.Errorf("%w: %w", ErrRestore, err)
	}
	receipt, err := newImportReceipt()
	if err != nil {
		return backup, "", fmt.Errorf("%w: %w", ErrRestore, err)
	}
	if err := saves.NewStore(s.db).SetImportPendingTx(ctx, tx, accountID, receipt, plan.now); err != nil {
		return backup, "", fmt.Errorf("%w: %w", ErrRestore, err)
	}
	if err := tx.Commit(); err != nil {
		return backup, "", fmt.Errorf("%w: committing restore: %w", ErrRestore, err)
	}
	return backup, receipt, nil
}

func planRestore(ctx context.Context, tx *sql.Tx, current, incoming accountSnapshot, tables progressTables, upload bool) (restorePlan, error) {
	plan := restorePlan{
		snapshot: incoming,
		tables:   tables,
		userIDs:  make(map[int64]int64, len(incoming.Roles)),
	}
	if upload && !tables.accounts {
		return restorePlan{}, fmt.Errorf("%w: account storage is unavailable", ErrRestore)
	}
	if !upload && incoming.AccountID != current.AccountID {
		return restorePlan{}, ErrAccountMismatch
	}
	if progress := incoming.Progress; progress != nil {
		if len(progress.Wallets) > 0 && !tables.wallet {
			return restorePlan{}, fmt.Errorf("%w: wallet storage is unavailable", ErrRestore)
		}
		if len(progress.Mailboxes) > 0 && !tables.mailbox {
			return restorePlan{}, fmt.Errorf("%w: mailbox storage is unavailable", ErrRestore)
		}
		if !tables.wallet && hasMailClaims(progress.Mailboxes) {
			return restorePlan{}, fmt.Errorf("%w: mailbox receipt storage is unavailable", ErrRestore)
		}
		if len(progress.Notices) > 0 && !tables.notices {
			return restorePlan{}, fmt.Errorf("%w: mailbox notice storage is unavailable", ErrRestore)
		}
	}
	plan.snapshot.AccountID = current.AccountID
	plan.snapshot.Roles = slices.Clone(incoming.Roles)
	bySlot := make(map[int]roleSnapshot, len(current.Roles))
	byUser := make(map[int64][]byte, len(current.Roles))
	for _, role := range current.Roles {
		bySlot[role.SlotIndex] = role
		byUser[role.UserID] = role.Document
	}
	var lastID int64
	for i, source := range incoming.Roles {
		role := &plan.snapshot.Roles[i]
		if upload {
			role.UserID = bySlot[source.SlotIndex].UserID
		}
		if role.UserID == 0 {
			if lastID == 0 {
				var err error
				lastID, err = lastRoleID(ctx, tx)
				if err != nil {
					return restorePlan{}, fmt.Errorf("%w: %w", ErrRestore, err)
				}
			}
			var err error
			lastID, err = nextFreeRoleID(ctx, tx, lastID)
			if err != nil {
				return restorePlan{}, fmt.Errorf("%w: %w", ErrRestore, err)
			}
			role.UserID = lastID
		}
		if upload {
			// Match the key the normal saves upload endpoint derives from userid.
			role.RoleID = strconv.FormatInt(role.UserID, 10)
		}
		if tables.accounts {
			foreign, err := foreignRole(ctx, tx, current.AccountID, *role)
			if err != nil {
				return restorePlan{}, fmt.Errorf("%w: %w", ErrRestore, err)
			}
			if foreign {
				return restorePlan{}, fmt.Errorf("%w: destination role belongs to another account", ErrAccountMismatch)
			}
		}
		var rewriteID int64
		if upload {
			rewriteID = role.UserID
		}
		var err error
		role.Document, err = portableRoleDocument(source.Document, byUser[role.UserID], rewriteID)
		if err != nil {
			return restorePlan{}, err
		}
		if int64(len(role.Document)) > maxFileBytes {
			return restorePlan{}, fmt.Errorf("%w: remapped role exceeds maximum size", ErrLimit)
		}
		plan.userIDs[source.UserID] = role.UserID
	}
	return plan, nil
}

func lastRoleID(ctx context.Context, tx *sql.Tx) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx,
		`SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'account_roles'), 0)`,
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("finding the next local userid: %w", err)
	}
	return id, nil
}

// Account profiles use a global autoincrement sequence. Some older saves
// have no account_roles row, so skip occupied save IDs without advancing the
// sequence to an unrelated high legacy or heir ID.
func nextFreeRoleID(ctx context.Context, tx *sql.Tx, lastID int64) (int64, error) {
	for lastID < math.MaxInt64 {
		lastID++
		var exists bool
		roleID := strconv.FormatInt(lastID, 10)
		err := tx.QueryRowContext(ctx, `SELECT
			EXISTS (SELECT 1 FROM account_roles WHERE userid = ? OR role_id = ?) OR
			EXISTS (SELECT 1 FROM role_saves WHERE userid = ? OR role_id = ?) OR
			EXISTS (SELECT 1 FROM account_slots WHERE userid = ? OR role_id = ?)`,
			lastID, roleID, lastID, roleID, lastID, roleID,
		).Scan(&exists)
		if err != nil {
			return 0, fmt.Errorf("checking the next local userid: %w", err)
		}
		if !exists {
			return lastID, nil
		}
	}
	return 0, errors.New("userid space exhausted")
}

func foreignRole(ctx context.Context, tx *sql.Tx, accountID string, role roleSnapshot) (bool, error) {
	var foreign bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM account_roles WHERE (userid = ? OR role_id = ?) AND account_id <> ?
	)`, role.UserID, role.RoleID, accountID).Scan(&foreign)
	if err != nil {
		return false, fmt.Errorf("checking local role ownership: %w", err)
	}
	return foreign, nil
}

func restoreProfiles(ctx context.Context, tx *sql.Tx, current accountSnapshot, plan restorePlan) error {
	if !plan.tables.accounts {
		return nil
	}
	incoming := plan.snapshot
	accountID := incoming.AccountID
	var activeID int64
	for _, role := range incoming.Roles {
		if role.SlotIndex == incoming.Active {
			activeID = role.UserID
		}
	}
	if incoming.Progress == nil {
		_, err := tx.ExecContext(ctx, `UPDATE accounts SET active_userid = ?, updated_at_ms = ? WHERE account_id = ?`,
			activeID, plan.now, accountID,
		)
		return err
	}

	// Keep installation-local identity, channel, platform and login metadata.
	// New accounts receive a destination CID using the account module's rule.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO accounts (account_id, active_userid, slots_bought, created_at_ms, updated_at_ms) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(account_id) DO UPDATE SET active_userid = excluded.active_userid,
		slots_bought = excluded.slots_bought, updated_at_ms = excluded.updated_at_ms`,
		accountID, activeID, incoming.Progress.SlotsBought, plan.now, plan.now,
	); err != nil {
		return fmt.Errorf("restoring account slot metadata: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE accounts SET cid = rowid WHERE account_id = ? AND (cid IS NULL OR cid = 0)`, accountID,
	); err != nil {
		return fmt.Errorf("assigning the local account cid: %w", err)
	}

	profiles := make(map[int64]roleProfile, len(incoming.Progress.Profiles))
	kept := make(map[int64]struct{}, len(plan.userIDs))
	for _, profile := range incoming.Progress.Profiles {
		profiles[plan.userIDs[profile.UserID]] = profile
	}
	for _, role := range incoming.Roles {
		kept[role.UserID] = struct{}{}
		profile, exists := profiles[role.UserID]
		if !exists {
			profile = roleProfile{Name: profileName(role.Document, role.UserID), CreatedAt: incoming.CreatedAt.UnixMilli()}
			err := tx.QueryRowContext(ctx,
				`SELECT name, created_at_ms FROM account_roles WHERE account_id = ? AND userid = ?`,
				accountID, role.UserID,
			).Scan(&profile.Name, &profile.CreatedAt)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("reading destination role profile: %w", err)
			}
		}
		if err := upsertRoleProfile(ctx, tx, plan, role.UserID, profile); err != nil {
			return err
		}
	}
	// Remove every account_roles row that is not part of the restored snapshot,
	// including orphan rows not referenced by any current slot.
	rows, err := tx.QueryContext(ctx, `SELECT userid FROM account_roles WHERE account_id = ?`, accountID)
	if err != nil {
		return fmt.Errorf("listing replaced local role profiles: %w", err)
	}
	var stale []int64
	for rows.Next() {
		var userID int64
		if err := rows.Scan(&userID); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scanning replaced local role profile: %w", err)
		}
		if _, ok := kept[userID]; !ok {
			stale = append(stale, userID)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterating replaced local role profiles: %w", err)
	}
	_ = rows.Close()
	for _, userID := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM account_roles WHERE account_id = ? AND userid = ?`, accountID, userID); err != nil {
			return fmt.Errorf("removing replaced local role profile: %w", err)
		}
	}
	return nil
}

func upsertRoleProfile(ctx context.Context, tx *sql.Tx, plan restorePlan, userID int64, profile roleProfile) error {
	accountID := plan.snapshot.AccountID
	result, err := tx.ExecContext(ctx,
		`INSERT INTO account_roles (userid, account_id, role_id, name, created_at_ms, updated_at_ms) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(userid) DO UPDATE SET name = excluded.name, created_at_ms = excluded.created_at_ms, updated_at_ms = excluded.updated_at_ms
		WHERE account_roles.account_id = excluded.account_id`,
		userID, accountID, uuid.New().String(), profile.Name, profile.CreatedAt, plan.now,
	)
	if err != nil {
		return fmt.Errorf("restoring role profile: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking role profile restore: %w", err)
	}
	if updated != 1 {
		return errors.New("role profile ownership changed during restore")
	}
	return nil
}
