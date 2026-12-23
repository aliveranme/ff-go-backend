// Package auth implements tenant token authentication and admin authorization.
//
// The official client only sends uuid/userid headers, so token mode is intended
// for a patched launcher/APK that injects a tenant token. Mode=off preserves the
// original single-player behaviour and is the default.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Roles understood by the token store.
const (
	RolePlayer = "player"
	RoleAdmin  = "admin"
)

// Tenant is one authenticated principal.
type Tenant struct {
	AccountID string
	Role      string
	CreatedAt time.Time
	LastUsed  time.Time
}

// Store persists hashed tenant tokens. Raw tokens are returned once and never
// stored.
type Store struct {
	db *sql.DB
}

// NewStore constructs a token store over an existing SQLite handle.
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// Migrate creates the tenant token table.
func (s *Store) Migrate(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("auth: nil database")
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS tenant_tokens (
		account_id TEXT PRIMARY KEY,
		token_hash TEXT NOT NULL UNIQUE,
		role TEXT NOT NULL DEFAULT 'player',
		enabled INTEGER NOT NULL DEFAULT 1,
		created_at TEXT NOT NULL,
		last_used_at TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		return fmt.Errorf("auth: creating tenant_tokens: %w", err)
	}
	return nil
}

// Provision creates or rotates a tenant token and returns the raw token once.
func (s *Store) Provision(ctx context.Context, accountID, role string) (string, error) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" || len(accountID) > 128 {
		return "", errors.New("auth: account_id must be 1..128 characters")
	}
	role = strings.TrimSpace(role)
	if role == "" {
		role = RolePlayer
	}
	if role != RolePlayer && role != RoleAdmin {
		return "", fmt.Errorf("auth: unknown role %q", role)
	}
	token, err := newToken()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.ExecContext(ctx, `INSERT INTO tenant_tokens
		(account_id, token_hash, role, enabled, created_at, last_used_at)
		VALUES (?, ?, ?, 1, ?, '')
		ON CONFLICT(account_id) DO UPDATE SET
			token_hash = excluded.token_hash,
			role = excluded.role,
			enabled = 1,
			created_at = excluded.created_at,
			last_used_at = ''`,
		accountID, hashToken(token), role, now)
	if err != nil {
		return "", fmt.Errorf("auth: provisioning tenant: %w", err)
	}
	return token, nil
}

// Lookup resolves a raw token. The returned tenant is zero and ok=false when the
// token is unknown or disabled.
func (s *Store) Lookup(ctx context.Context, token string) (Tenant, bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Tenant{}, false, nil
	}
	var (
		tenant  Tenant
		created string
		last    string
		enabled int
	)
	err := s.db.QueryRowContext(ctx, `SELECT account_id, role, enabled, created_at, last_used_at
		FROM tenant_tokens WHERE token_hash = ?`, hashToken(token)).
		Scan(&tenant.AccountID, &tenant.Role, &enabled, &created, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return Tenant{}, false, nil
	}
	if err != nil {
		return Tenant{}, false, fmt.Errorf("auth: looking up tenant: %w", err)
	}
	if enabled == 0 {
		return Tenant{}, false, nil
	}
	tenant.CreatedAt, _ = time.Parse(time.RFC3339, created)
	tenant.LastUsed, _ = time.Parse(time.RFC3339, last)
	now := time.Now().UTC()
	if tenant.LastUsed.IsZero() || now.Sub(tenant.LastUsed) >= time.Minute {
		_, _ = s.db.ExecContext(ctx, `UPDATE tenant_tokens SET last_used_at = ? WHERE account_id = ?`,
			now.Format(time.RFC3339), tenant.AccountID)
		tenant.LastUsed = now
	}
	return tenant, true, nil
}

// List returns every provisioned tenant without token hashes.
func (s *Store) List(ctx context.Context) ([]Tenant, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT account_id, role, created_at, last_used_at
		FROM tenant_tokens ORDER BY account_id`)
	if err != nil {
		return nil, fmt.Errorf("auth: listing tenants: %w", err)
	}
	defer rows.Close()
	out := make([]Tenant, 0)
	for rows.Next() {
		var (
			tenant  Tenant
			created string
			last    string
		)
		if err := rows.Scan(&tenant.AccountID, &tenant.Role, &created, &last); err != nil {
			return nil, fmt.Errorf("auth: scanning tenant: %w", err)
		}
		tenant.CreatedAt, _ = time.Parse(time.RFC3339, created)
		tenant.LastUsed, _ = time.Parse(time.RFC3339, last)
		out = append(out, tenant)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("auth: iterating tenants: %w", err)
	}
	return out, nil
}

// Revoke disables a tenant token. It reports whether a row existed.
func (s *Store) Revoke(ctx context.Context, accountID string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE tenant_tokens SET enabled = 0 WHERE account_id = ?`,
		strings.TrimSpace(accountID))
	if err != nil {
		return false, fmt.Errorf("auth: revoking tenant: %w", err)
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// AdminTokenMatches compares a candidate token with the bootstrap admin token in
// constant time. An empty configured token never matches.
func AdminTokenMatches(configured, candidate string) bool {
	if configured == "" || candidate == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(configured), []byte(candidate)) == 1
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generating token: %w", err)
	}
	return "ff_" + hex.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}
