package players

import (
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"uuid"

	"github.com/aliveranme/ff-go-backend/internal/platform/database"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "players.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mod := New(db, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	return NewStore(db)
}

func TestStoreCreateAndGet(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Millisecond)

	want := Player{
		ID:        uuid.New(),
		Name:      "Alice",
		Level:     3,
		Gold:      42,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := store.Create(ctx, want); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got, err := store.Get(ctx, want.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if got.ID != want.ID || got.Name != want.Name || got.Level != want.Level || got.Gold != want.Gold {
		t.Errorf("Get() = %+v, want %+v", got, want)
	}
	if !got.CreatedAt.Equal(want.CreatedAt) {
		t.Errorf("CreatedAt = %v, want %v", got.CreatedAt, want.CreatedAt)
	}
}

func TestStoreGetNotFound(t *testing.T) {
	store := newTestStore(t)

	if _, err := store.Get(t.Context(), uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get() error = %v, want ErrNotFound", err)
	}
}

func TestStoreNameTakenCaseInsensitive(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Millisecond)

	first := Player{ID: uuid.New(), Name: "Alice", Level: 1, CreatedAt: now, UpdatedAt: now}
	if _, err := store.Create(ctx, first); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	second := Player{ID: uuid.New(), Name: "alice", Level: 1, CreatedAt: now, UpdatedAt: now}
	if _, err := store.Create(ctx, second); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("Create() error = %v, want ErrNameTaken", err)
	}
}
