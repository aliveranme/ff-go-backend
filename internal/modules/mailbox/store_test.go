package mailbox

import (
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/database"
)

const (
	testAccount = "acct-mailbox"
	testUserID  = int64(42)
	// fixtureUnix 是测试用的固定时钟，种子邮件过期时间因此可预测。
	fixtureUnix = int64(1_760_000_000)
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "mailbox.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})
	return db
}

func migrateMailbox(t *testing.T, db *sql.DB) {
	t.Helper()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mod := New(db, nil, nil, nil, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: mod.Name(), FS: mod.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
}

func newTestStore(t *testing.T) *Store {
	t.Helper()
	db := newTestDB(t)
	migrateMailbox(t, db)
	return NewStore(db)
}

func TestEnsureStateSeedsOnce(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()

	state, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix)
	if err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	if state.NextID != 4 {
		t.Fatalf("NextID = %d, want 4", state.NextID)
	}
	if state.CurrencyVersion != 1 {
		t.Fatalf("CurrencyVersion = %d, want 1", state.CurrencyVersion)
	}

	mails, err := store.Mails(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Mails() error = %v", err)
	}
	if len(mails) != 3 {
		t.Fatalf("Mails() len = %d, want 3", len(mails))
	}
	if mails[0].ID != 1 || mails[1].ID != 2 || mails[2].ID != 3 {
		t.Fatalf("mail order = %v, want 1,2,3", []int64{mails[0].ID, mails[1].ID, mails[2].ID})
	}
	wantExpiry := fixtureUnix + 30*daySeconds
	for _, mail := range mails {
		if mail.ExpireAt != wantExpiry {
			t.Fatalf("mail %d ExpireAt = %d, want %d", mail.ID, mail.ExpireAt, wantExpiry)
		}
	}

	// 清空邮箱后再初始化：不能把种子邮件又撒回来。
	if _, err := store.DeleteMails(ctx, testAccount, testUserID, []int64{1, 2, 3}); err != nil {
		t.Fatalf("DeleteMails() error = %v", err)
	}
	if _, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix+60); err != nil {
		t.Fatalf("EnsureState() (second) error = %v", err)
	}
	mails, err = store.Mails(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Mails() (second) error = %v", err)
	}
	if len(mails) != 0 {
		t.Fatalf("mails after clear = %d, want 0 (seeds must not come back)", len(mails))
	}
}

func TestEnsureStateIsPerRole(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()

	if _, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix); err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	if _, err := store.EnsureState(ctx, testAccount, 7, fixtureUnix); err != nil {
		t.Fatalf("EnsureState() (other role) error = %v", err)
	}
	if err := store.DeleteMail(ctx, testAccount, 7, 1); err != nil {
		t.Fatalf("DeleteMail() error = %v", err)
	}

	first, err := store.Mails(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Mails() error = %v", err)
	}
	second, err := store.Mails(ctx, testAccount, 7)
	if err != nil {
		t.Fatalf("Mails() (other role) error = %v", err)
	}
	if len(first) != 3 || len(second) != 2 {
		t.Fatalf("mail counts = %d/%d, want 3/2", len(first), len(second))
	}
}

func TestMailMutations(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()

	if _, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix); err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	mail, err := store.Mail(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Mail() error = %v", err)
	}
	if mail.Title != "江湖邮驿·开箱礼" {
		t.Fatalf("mail 1 title = %q", mail.Title)
	}
	if len(mail.Attachments.LocItems) != 1 || mail.Attachments.LocItems[0].ID != "liuyunganlu" {
		t.Fatalf("mail 1 loc_items = %+v", mail.Attachments.LocItems)
	}
	if _, err := store.Mail(ctx, testAccount, testUserID, 99); !errors.Is(err, errNoMail) {
		t.Fatalf("Mail(99) error = %v, want errNoMail", err)
	}

	if err := store.SetRead(ctx, testAccount, testUserID, 1); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}
	mail, err = store.Mail(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Mail() (after read) error = %v", err)
	}
	if mail.IsRead != IsRead {
		t.Fatalf("IsRead = %d, want %d", mail.IsRead, IsRead)
	}

	if err := store.DeleteMail(ctx, testAccount, testUserID, 1); err != nil {
		t.Fatalf("DeleteMail() error = %v", err)
	}
	if _, err := store.Mail(ctx, testAccount, testUserID, 1); !errors.Is(err, errNoMail) {
		t.Fatalf("Mail() after delete error = %v, want errNoMail", err)
	}

	// 过期清理：只删 expire_at <= now 的邮件。
	if err := store.InsertMail(ctx, testAccount, testUserID, Mail{
		ID:       50,
		Title:    "过期邮件",
		ExpireAt: fixtureUnix - 1,
	}); err != nil {
		t.Fatalf("InsertMail() error = %v", err)
	}
	pruned, err := store.PruneExpired(ctx, testAccount, testUserID, fixtureUnix)
	if err != nil {
		t.Fatalf("PruneExpired() error = %v", err)
	}
	if pruned != 1 {
		t.Fatalf("PruneExpired() = %d, want 1", pruned)
	}
	mails, err := store.Mails(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Mails() error = %v", err)
	}
	if len(mails) != 2 {
		t.Fatalf("mails after prune = %d, want 2", len(mails))
	}
}

func TestMarkClaimedRewritesAttachmentsAndVersion(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()

	if _, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix); err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	mail, err := store.Mail(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Mail() error = %v", err)
	}

	version, err := store.MarkClaimed(ctx, testAccount, testUserID, []Mail{mail}, fixtureUnix+5)
	if err != nil {
		t.Fatalf("MarkClaimed() error = %v", err)
	}
	if version != 2 {
		t.Fatalf("CurrencyVersion = %d, want 2", version)
	}

	claimed, err := store.Mail(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Mail() after claim error = %v", err)
	}
	if claimed.IsGet != GetAward {
		t.Fatalf("IsGet = %d, want %d", claimed.IsGet, GetAward)
	}
	if claimed.Attachments.Unclaimed() {
		t.Fatalf("attachments still unclaimed: %+v", claimed.Attachments)
	}

	// 空领取只 bump 版本，不动邮件。
	version, err = store.MarkClaimed(ctx, testAccount, testUserID, nil, fixtureUnix+10)
	if err != nil {
		t.Fatalf("MarkClaimed() (empty) error = %v", err)
	}
	if version != 3 {
		t.Fatalf("CurrencyVersion after empty claim = %d, want 3", version)
	}
}

func TestDeliverAllocatesSequentialIDs(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()

	if _, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix); err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	for want := int64(4); want <= 5; want++ {
		id, err := store.Deliver(ctx, testAccount, testUserID, Mail{
			Title:    "系统邮件",
			IsGet:    UngetAward,
			ExpireAt: fixtureUnix + daySeconds,
			Attachments: Attachments{
				LocItems: []Attachment{{ID: "herb", Num: 1}},
			},
		}, fixtureUnix)
		if err != nil {
			t.Fatalf("Deliver() error = %v", err)
		}
		if id != want {
			t.Fatalf("Deliver() id = %d, want %d", id, want)
		}
	}

	state, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix)
	if err != nil {
		t.Fatalf("EnsureState() (after deliver) error = %v", err)
	}
	if state.NextID != 6 || state.CurrencyVersion != 3 {
		t.Fatalf("state = %+v, want next_id 6 currency_version 3", state)
	}
}

func TestDeliverEnforcesMailboxCapacity(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()
	if _, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix); err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	// 种子 3 封 + 57 封 = 60；容量 50，插入后应只剩最新 50 封。
	lastID := int64(0)
	for i := 0; i < 57; i++ {
		id, err := store.Deliver(ctx, testAccount, testUserID, Mail{
			Title:    "系统邮件",
			IsGet:    UngetAward,
			ExpireAt: fixtureUnix + daySeconds,
		}, fixtureUnix)
		if err != nil {
			t.Fatalf("Deliver(%d) error = %v", i, err)
		}
		lastID = id
	}
	mails, err := store.Mails(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Mails() error = %v", err)
	}
	if len(mails) != EmailMaxNum {
		t.Fatalf("mail count = %d, want %d", len(mails), EmailMaxNum)
	}
	foundLast := false
	for _, mail := range mails {
		if mail.ID == lastID {
			foundLast = true
		}
	}
	if !foundLast {
		t.Fatalf("newest mail %d was evicted", lastID)
	}
	// 已处理的种子邮件（id=3）优先级最低，应先被淘汰。
	for _, mail := range mails {
		if mail.ID == 3 {
			t.Fatalf("processed seed mail should be evicted first")
		}
	}
}
