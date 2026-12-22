package players

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"uuid"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const playerColumns = `id, name, level, gold, created_at_ms, updated_at_ms`

// Store 是玩家表的 SQLite 读写实现。
type Store struct {
	db *sql.DB
}

// NewStore 构造 Store。
func NewStore(db *sql.DB) *Store {
	return &Store{db: db}
}

// Create 插入玩家; 昵称冲突时返回 ErrNameTaken。
func (s *Store) Create(ctx context.Context, p Player) (Player, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO players (`+playerColumns+`) VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID.String(), p.Name, p.Level, p.Gold,
		p.CreatedAt.UnixMilli(), p.UpdatedAt.UnixMilli(),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Player{}, ErrNameTaken
		}
		return Player{}, fmt.Errorf("inserting player %s: %w", p.ID, err)
	}
	return p, nil
}

// Get 按 ID 查询玩家; 不存在时返回 ErrNotFound。
func (s *Store) Get(ctx context.Context, id uuid.UUID) (Player, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+playerColumns+` FROM players WHERE id = ?`, id.String(),
	)
	p, err := scanPlayer(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Player{}, ErrNotFound
		}
		return Player{}, fmt.Errorf("querying player %s: %w", id, err)
	}
	return p, nil
}

// List 按创建时间返回一页玩家; limit/offset 已由 Service 规范化。
func (s *Store) List(ctx context.Context, limit, offset int) ([]Player, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+playerColumns+` FROM players ORDER BY created_at_ms, id LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("listing players: %w", err)
	}
	defer rows.Close()

	players := make([]Player, 0, limit)
	for rows.Next() {
		p, err := scanPlayer(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning player row: %w", err)
		}
		players = append(players, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating players: %w", err)
	}
	return players, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanPlayer(s rowScanner) (Player, error) {
	var (
		rawID                    string
		name                     string
		level, gold              int64
		createdAtMS, updatedAtMS int64
	)
	if err := s.Scan(&rawID, &name, &level, &gold, &createdAtMS, &updatedAtMS); err != nil {
		return Player{}, err
	}

	id, err := uuid.Parse(rawID)
	if err != nil {
		return Player{}, fmt.Errorf("parsing stored player id %q: %w", rawID, err)
	}

	return Player{
		ID:        id,
		Name:      name,
		Level:     level,
		Gold:      gold,
		CreatedAt: time.UnixMilli(createdAtMS).UTC(),
		UpdatedAt: time.UnixMilli(updatedAtMS).UTC(),
	}, nil
}

func isUniqueViolation(err error) bool {
	se, ok := errors.AsType[*sqlite.Error](err)
	return ok && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
