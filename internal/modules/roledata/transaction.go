package roledata

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

// Identity identifies a role within its account.
type Identity struct {
	AccountID string
	UserID    int64
}

// Transaction permits existing role documents and domain state to commit together.
type Transaction struct {
	SQL     *sql.Tx
	writers map[Identity]struct{}
}

// InTransaction runs fn against the saves database. Writes to the supplied
// roles are serialized with Update. The callback must use the transaction for
// database access.
func (s *Service) InTransaction(ctx context.Context, writers []Identity, fn func(*Transaction) error) error {
	ordered := slices.Clone(writers)
	slices.SortFunc(ordered, func(a, b Identity) int {
		return cmp.Or(cmp.Compare(a.AccountID, b.AccountID), cmp.Compare(a.UserID, b.UserID))
	})
	locked := make(map[Identity]struct{}, len(ordered))
	for _, id := range slices.Compact(ordered) {
		unlock := s.locks.lock(lockKey{accountID: id.AccountID, userID: id.UserID})
		defer unlock()
		locked[id] = struct{}{}
	}
	return s.store.InTransaction(ctx, func(tx *sql.Tx) error {
		return fn(&Transaction{SQL: tx, writers: locked})
	})
}

// Load reads the role's document within the transaction.
func (tx *Transaction) Load(ctx context.Context, id Identity) (*Role, error) {
	save, err := saves.GetRoleInTx(ctx, tx.SQL, id.AccountID, id.UserID)
	if errors.Is(err, saves.ErrNoSave) {
		return nil, fmt.Errorf("roledata: loading role %q/%d: %w", id.AccountID, id.UserID, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return decodeSavedRole(save)
}

// Save updates a role loaded by Load. Its identity must have been declared to InTransaction.
func (tx *Transaction) Save(ctx context.Context, role *Role) error {
	id := Identity{AccountID: role.AccountID, UserID: role.UserID}
	if _, ok := tx.writers[id]; !ok {
		return fmt.Errorf("roledata: role %q/%d is not locked for writing", id.AccountID, id.UserID)
	}
	document, err := role.encode()
	if err != nil {
		return fmt.Errorf("roledata: encoding role %q/%d: %w", id.AccountID, id.UserID, err)
	}
	return saves.UpdateRoleInTx(ctx, tx.SQL, saves.RoleSave{
		AccountID: id.AccountID,
		RoleID:    role.roleID,
		UserID:    id.UserID,
		Document:  document,
	})
}

// LocalRoles lists other readable local roles for local multiplayer features.
func (s *Service) LocalRoles(ctx context.Context, except Identity) ([]*Role, error) {
	saved, err := s.store.LocalRoles(ctx, except.AccountID, except.UserID)
	if err != nil {
		return nil, err
	}
	roles := make([]*Role, 0, len(saved))
	seen := make(map[Identity]bool, len(saved))
	for _, row := range saved {
		id := Identity{AccountID: row.AccountID, UserID: row.UserID}
		if seen[id] {
			continue
		}
		if role, err := decodeSavedRole(row); err == nil {
			seen[id] = true
			roles = append(roles, role)
		}
	}
	return roles, nil
}

func decodeSavedRole(save saves.RoleSave) (*Role, error) {
	role, err := decodeRole(save.Document)
	if err != nil {
		return nil, fmt.Errorf("roledata: decoding role %q/%d: %w", save.AccountID, save.UserID, err)
	}
	role.AccountID = save.AccountID
	role.UserID = save.UserID
	role.roleID = save.RoleID
	role.slotIndex = save.SlotIndex
	return role, nil
}
