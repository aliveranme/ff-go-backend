package wallet

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/database"
)

func newTestLedger(t *testing.T) *Ledger {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "wallet.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	mod := New(db)
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	return mod.Ledger()
}

func TestCreditDebitAndBuckets(t *testing.T) {
	ledger := newTestLedger(t)
	ctx := t.Context()

	res, err := ledger.Credit(ctx, Entry{
		IdempotencyKey: "buy:1", AccountID: "acc", RoleID: "role-1",
		Currency: "money", Amount: 100, Reference: "shop",
	})
	if err != nil {
		t.Fatalf("Credit() error = %v", err)
	}
	if res.Balance != 100 || res.Replayed {
		t.Fatalf("Credit() = %+v", res)
	}

	// 账号级元宝与角色级碎银必须分桶。
	if _, err := ledger.Credit(ctx, Entry{
		IdempotencyKey: "topup:1", AccountID: "acc", RoleID: "role-1",
		Currency: "yuanbao", Amount: 7,
	}); err != nil {
		t.Fatalf("Credit(yuanbao) error = %v", err)
	}
	money, err := ledger.Balance(ctx, "acc", "role-1", "money")
	if err != nil || money != 100 {
		t.Fatalf("money balance = %d, err = %v", money, err)
	}
	yuanbao, err := ledger.Balance(ctx, "acc", "role-2", "yuanbao")
	if err != nil || yuanbao != 7 {
		t.Fatalf("yuanbao balance = %d, err = %v", yuanbao, err)
	}

	res, err = ledger.Debit(ctx, Entry{
		IdempotencyKey: "spend:1", AccountID: "acc", RoleID: "role-1",
		Currency: "money", Amount: 40,
	})
	if err != nil {
		t.Fatalf("Debit() error = %v", err)
	}
	if res.Balance != 60 {
		t.Fatalf("Debit() balance = %d, want 60", res.Balance)
	}
}

func TestDebitRejectsOverdraft(t *testing.T) {
	ledger := newTestLedger(t)
	ctx := t.Context()

	if _, err := ledger.Debit(ctx, Entry{
		IdempotencyKey: "spend:empty", AccountID: "acc", RoleID: "role",
		Currency: "money", Amount: 1,
	}); !errors.Is(err, ErrInsufficientFunds) {
		t.Fatalf("Debit() error = %v, want ErrInsufficientFunds", err)
	}
	if _, err := ledger.Balance(ctx, "acc", "role", "money"); err != nil {
		t.Fatal(err)
	}
}

func TestIdempotencyReplayAndConflict(t *testing.T) {
	ledger := newTestLedger(t)
	ctx := t.Context()
	entry := Entry{
		IdempotencyKey: "reward:42", AccountID: "acc", RoleID: "role",
		Currency: "money", Amount: 10, Reference: "quest",
	}

	first, err := ledger.Credit(ctx, entry)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := ledger.Credit(ctx, entry)
	if err != nil {
		t.Fatal(err)
	}
	if !replay.Replayed || replay.Balance != first.Balance {
		t.Fatalf("replay = %+v, first = %+v", replay, first)
	}

	conflict := entry
	conflict.Amount = 11
	if _, err := ledger.Credit(ctx, conflict); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("conflict error = %v, want ErrIdempotencyConflict", err)
	}
}

func TestUnknownCurrencyAndMissingRole(t *testing.T) {
	ledger := newTestLedger(t)
	ctx := t.Context()

	if _, err := ledger.Credit(ctx, Entry{
		IdempotencyKey: "x", AccountID: "acc", RoleID: "role",
		Currency: "not_a_currency", Amount: 1,
	}); !errors.Is(err, ErrUnknownCurrency) {
		t.Fatalf("error = %v, want ErrUnknownCurrency", err)
	}
	if _, err := ledger.Credit(ctx, Entry{
		IdempotencyKey: "y", AccountID: "acc", Currency: "money", Amount: 1,
	}); !errors.Is(err, ErrMissingRole) {
		t.Fatalf("error = %v, want ErrMissingRole", err)
	}
}

func TestImportLegacyWallet(t *testing.T) {
	ledger := newTestLedger(t)
	ctx := t.Context()
	raw := []byte(`{
		"currencies": {"yuanbao": 50},
		"roles": {"role-1": {"currencies": {"money": 120, "yinpiao": 3}}}
	}`)

	if err := ledger.ImportLegacy(ctx, "acc", raw); err != nil {
		t.Fatalf("ImportLegacy() error = %v", err)
	}
	if got, _ := ledger.Balance(ctx, "acc", "", "yuanbao"); got != 50 {
		t.Errorf("yuanbao = %d, want 50", got)
	}
	if got, _ := ledger.Balance(ctx, "acc", "role-1", "money"); got != 120 {
		t.Errorf("money = %d, want 120", got)
	}

	// 重复导入必须幂等。
	if err := ledger.ImportLegacy(ctx, "acc", raw); err != nil {
		t.Fatalf("second ImportLegacy() error = %v", err)
	}
	if got, _ := ledger.Balance(ctx, "acc", "role-1", "money"); got != 120 {
		t.Errorf("money after reimport = %d, want 120", got)
	}

	history, err := ledger.History(ctx, "acc", "role-1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
}

func TestConcurrentSameIdempotencyKey(t *testing.T) {
	ledger := newTestLedger(t)
	const workers = 10

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			_, err := ledger.Credit(t.Context(), Entry{
				IdempotencyKey: "quest:concurrent", AccountID: "acc", RoleID: "role",
				Currency: "money", Amount: 100,
			})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Credit() error = %v", err)
		}
	}

	balance, err := ledger.Balance(t.Context(), "acc", "role", "money")
	if err != nil {
		t.Fatalf("Balance() error = %v", err)
	}
	if balance != 100 {
		t.Fatalf("balance = %d, want 100 (idempotent single effect)", balance)
	}
}

func TestConcurrentDistinctKeysApplyAll(t *testing.T) {
	ledger := newTestLedger(t)
	const workers = 10

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Go(func() {
			_, err := ledger.Credit(t.Context(), Entry{
				IdempotencyKey: fmt.Sprintf("quest:%d", i), AccountID: "acc", RoleID: "role",
				Currency: "money", Amount: 1,
			})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Credit() error = %v", err)
		}
	}

	balance, err := ledger.Balance(t.Context(), "acc", "role", "money")
	if err != nil {
		t.Fatalf("Balance() error = %v", err)
	}
	if balance != workers {
		t.Fatalf("balance = %d, want %d", balance, workers)
	}
}
