package database

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"time"
)

// Source 是一个模块的迁移集合, 文件名形如 0001_init.sql。
// Name 会作为版本前缀写入 schema_migrations, 例如 players/0001_players.sql。
type Source struct {
	Name string
	FS   fs.FS
}

type migration struct {
	version string
	script  string
}

const schemaMigrationsDDL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version       TEXT    PRIMARY KEY,
	applied_at_ms INTEGER NOT NULL
)`

// Migrate 按版本号顺序执行尚未应用的迁移, 可重复调用。
func Migrate(ctx context.Context, db *sql.DB, sources ...Source) error {
	if db == nil {
		return errors.New("database: nil database handle")
	}
	if _, err := db.ExecContext(ctx, schemaMigrationsDDL); err != nil {
		return fmt.Errorf("database: creating schema_migrations: %w", err)
	}

	migrations, err := collectMigrations(sources)
	if err != nil {
		return err
	}
	for _, m := range migrations {
		applied, err := isApplied(ctx, db, m.version)
		if err != nil {
			return err
		}
		if applied {
			continue
		}
		if err := apply(ctx, db, m); err != nil {
			return err
		}
	}
	return nil
}

func collectMigrations(sources []Source) ([]migration, error) {
	var out []migration
	seen := make(map[string]struct{})
	for _, src := range sources {
		if src.FS == nil {
			continue
		}
		if src.Name == "" {
			return nil, errors.New("database: migration source without a name")
		}

		names, err := fs.Glob(src.FS, "*.sql")
		if err != nil {
			return nil, fmt.Errorf("database: listing migrations for %s: %w", src.Name, err)
		}
		slices.Sort(names)

		for _, name := range names {
			version := src.Name + "/" + path.Base(name)
			if _, dup := seen[version]; dup {
				return nil, fmt.Errorf("database: duplicate migration %s", version)
			}
			seen[version] = struct{}{}

			script, err := fs.ReadFile(src.FS, name)
			if err != nil {
				return nil, fmt.Errorf("database: reading migration %s: %w", version, err)
			}
			out = append(out, migration{version: version, script: string(script)})
		}
	}

	slices.SortFunc(out, func(a, b migration) int { return cmp.Compare(a.version, b.version) })
	return out, nil
}

func isApplied(ctx context.Context, db *sql.DB, version string) (bool, error) {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM schema_migrations WHERE version = ?`, version).Scan(&one)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, fmt.Errorf("database: checking migration %s: %w", version, err)
	}
}

func apply(ctx context.Context, db *sql.DB, m migration) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("database: beginning migration %s: %w", m.version, err)
	}
	defer func() {
		if rerr := tx.Rollback(); rerr != nil && !errors.Is(rerr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("database: rolling back migration %s: %w", m.version, rerr))
		}
	}()

	if _, err := tx.ExecContext(ctx, m.script); err != nil {
		return fmt.Errorf("database: applying migration %s: %w", m.version, err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, applied_at_ms) VALUES (?, ?)`,
		m.version, time.Now().UnixMilli(),
	); err != nil {
		return fmt.Errorf("database: recording migration %s: %w", m.version, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("database: committing migration %s: %w", m.version, err)
	}
	return nil
}
