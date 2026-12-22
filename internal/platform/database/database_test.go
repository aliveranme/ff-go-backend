package database

import (
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestOpenMigrateAndIdempotent(t *testing.T) {
	// 目录含空格, 顺带覆盖 DSN 对路径的处理。
	path := filepath.Join(t.TempDir(), "nested dir", "game.db")

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	ctx := t.Context()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("PingContext() error = %v", err)
	}

	schema := Source{Name: "demo", FS: fstest.MapFS{
		"0001_users.sql": &fstest.MapFile{Data: []byte(`CREATE TABLE users (id TEXT PRIMARY KEY);`)},
		"0002_posts.sql": &fstest.MapFile{Data: []byte(`CREATE TABLE posts (id TEXT PRIMARY KEY);`)},
	}}
	// "demo" < "seed", 排序正确时插入才能成功。
	seed := Source{Name: "seed", FS: fstest.MapFS{
		"0001_seed.sql": &fstest.MapFile{Data: []byte(`INSERT INTO users (id) VALUES ('u1');`)},
	}}

	for i := range 2 {
		if err := Migrate(ctx, db, schema, seed); err != nil {
			t.Fatalf("Migrate() run %d error = %v", i+1, err)
		}
	}

	var applied int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&applied); err != nil {
		t.Fatalf("counting migrations: %v", err)
	}
	if applied != 3 {
		t.Errorf("applied migrations = %d, want 3", applied)
	}

	for _, table := range []string{"users", "posts"} {
		var name string
		err := db.QueryRowContext(ctx,
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}

	var journalMode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode); err != nil {
		t.Fatalf("reading journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Errorf("journal_mode = %q, want wal", journalMode)
	}
}

func TestOpenEmptyPath(t *testing.T) {
	if _, err := Open("   "); err == nil {
		t.Fatal("Open() = nil error, want error")
	}
}

func TestMigrateNilDB(t *testing.T) {
	if err := Migrate(t.Context(), nil); err == nil {
		t.Fatal("Migrate() = nil error, want error")
	}
}
