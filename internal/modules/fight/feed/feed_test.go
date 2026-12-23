package feed

import (
	"fmt"
	"path/filepath"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
)

func TestHistoryRetentionAndPublicLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := database.Open(filepath.Join(t.TempDir(), "fight-history.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := database.Migrate(ctx, db, database.Source{Name: "fight", FS: Migrations()}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(saves.NewStore(db))
	if err := roles.InTransaction(ctx, nil, func(tx *roledata.Transaction) error {
		for index := range retainedReports + 3 {
			if err := Record(ctx, tx.SQL, Result{Player: fmt.Sprint(index), Outcome: "cancel"}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var stored int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM local_fight_history`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != retainedReports {
		t.Fatalf("stored %d results, want %d", stored, retainedReports)
	}
	messages, err := Messages(ctx, roles)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != publicLimit {
		t.Fatalf("returned %d reports, want %d", len(messages), publicLimit)
	}
	wantNewest := fmt.Sprintf("%d取消了本场比试。", retainedReports+2)
	wantLast := fmt.Sprintf("%d取消了本场比试。", retainedReports+3-publicLimit)
	if messages[0]["msg"] != wantNewest || messages[publicLimit-1]["msg"] != wantLast {
		t.Fatalf("public history order starts with %v and ends with %v", messages[0], messages[publicLimit-1])
	}
}
