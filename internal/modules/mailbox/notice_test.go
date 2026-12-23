package mailbox

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/database"
)

func TestDeliverNoticePersistsAndDeduplicates(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "notices.db")
	open := func() *sql.DB {
		t.Helper()
		db, err := database.Open(path)
		if err != nil {
			t.Fatalf("database.Open() error = %v", err)
		}
		migrateMailbox(t, db)
		return db
	}
	ctx := t.Context()
	notice := Notice{AccountID: testAccount, UserID: testUserID, Key: "room:3:full", Title: "Room full", Text: "Ready"}
	db := open()
	service := NewService(NewStore(db), nil, nil, nil)
	if err := service.DeliverNotice(ctx, notice); err != nil {
		t.Fatalf("DeliverNotice() error = %v", err)
	}
	queued := notice
	queued.Key = "room:3:started"
	queued.Title = "Fight started"
	id, err := service.EnqueueNotice(ctx, queued)
	if err != nil {
		t.Fatalf("EnqueueNotice() error = %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("closing original database: %v", err)
	}

	db = open()
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing reopened database: %v", err)
		}
	})
	service = NewService(NewStore(db), nil, nil, nil)
	if pending, err := service.PendingNotices(ctx); err != nil || pending != 1 {
		t.Fatalf("PendingNotices() after restart = %d, %v, want 1, nil", pending, err)
	}
	if acknowledged, err := service.AcknowledgeNotice(ctx, id); err != nil || !acknowledged {
		t.Fatalf("AcknowledgeNotice() after restart = %t, %v, want true, nil", acknowledged, err)
	}

	findNotice := func(recipient Notice) []MailView {
		t.Helper()
		result, err := service.List(ctx, recipient.AccountID, recipient.UserID)
		if err != nil {
			t.Fatalf("List() for %q/%d: %v", recipient.AccountID, recipient.UserID, err)
		}
		matches := []MailView{}
		for _, mail := range result.Mails {
			if mail.Title == recipient.Title {
				matches = append(matches, mail)
			}
		}
		return matches
	}
	if mails := findNotice(queued); len(mails) != 1 || mails[0].Contents != queued.Text {
		t.Fatalf("mailbox notices queued before restart = %+v, want one with original text", mails)
	}
	mails := findNotice(notice)
	if len(mails) != 1 || mails[0].Contents != notice.Text || mails[0].IsRead != Unread {
		t.Fatalf("mailbox after restart = %+v, want one unread notice with original text", mails)
	}
	retry := notice
	retry.Text = "Changed retry"
	if err := service.DeliverNotice(ctx, retry); err != nil {
		t.Fatalf("DeliverNotice() retry error = %v", err)
	}
	if replayed := findNotice(notice); len(replayed) != 1 || replayed[0].ID != mails[0].ID || replayed[0].Contents != notice.Text {
		t.Fatalf("mailbox after retry = %+v, want original notice %+v", replayed, mails[0])
	}

	otherAccount := notice
	otherAccount.AccountID = "other-account"
	otherRole := notice
	otherRole.UserID++
	for _, recipient := range []Notice{otherAccount, otherRole} {
		if mails := findNotice(recipient); len(mails) != 0 {
			t.Fatalf("notice leaked to %q/%d: %+v", recipient.AccountID, recipient.UserID, mails)
		}
		if err := service.DeliverNotice(ctx, recipient); err != nil {
			t.Fatalf("DeliverNotice() for %q/%d: %v", recipient.AccountID, recipient.UserID, err)
		}
		if mails := findNotice(recipient); len(mails) != 1 {
			t.Fatalf("mailbox notices for %q/%d = %+v, want one", recipient.AccountID, recipient.UserID, mails)
		}
	}

	if err := service.Delete(ctx, notice.AccountID, notice.UserID, mails[0].ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if err := service.DeliverNotice(ctx, notice); err != nil {
		t.Fatalf("DeliverNotice() retry after deletion error = %v", err)
	}
	if mails := findNotice(notice); len(mails) != 0 {
		t.Fatalf("retry restored deleted notice: %+v", mails)
	}
	if pending, err := service.PendingNotices(ctx); err != nil || pending != 0 {
		t.Fatalf("PendingNotices() = %d, %v, want 0, nil", pending, err)
	}
}

func TestDeliverNoticeDeduplicatesConcurrentRetries(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "notices.db")
	services := make([]*Service, 2)
	for i := range services {
		db, err := database.Open(path)
		if err != nil {
			t.Fatalf("database.Open() error = %v", err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Errorf("closing database: %v", err)
			}
		})
		migrateMailbox(t, db)
		services[i] = NewService(NewStore(db), nil, nil, nil)
	}

	ctx := t.Context()
	notice := Notice{AccountID: testAccount, UserID: testUserID, Key: "replay", Title: "Once"}
	var wg sync.WaitGroup
	for _, service := range services {
		wg.Go(func() {
			if err := service.DeliverNotice(ctx, notice); err != nil {
				t.Errorf("DeliverNotice() error = %v", err)
			}
		})
	}
	wg.Wait()

	result, err := services[0].List(ctx, notice.AccountID, notice.UserID)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	var delivered int
	for _, mail := range result.Mails {
		if mail.Title == notice.Title {
			delivered++
		}
	}
	if delivered != 1 {
		t.Fatalf("concurrent retries delivered %d notices, want 1", delivered)
	}
}

func TestListRetriesPendingNoticesForOnlyTheRequestedMailbox(t *testing.T) {
	t.Parallel()

	service := NewService(newTestStore(t), nil, nil, nil)
	ctx := t.Context()
	notice := Notice{AccountID: testAccount, UserID: testUserID, Title: "Queued"}
	otherAccount := notice
	otherAccount.AccountID = "other-account"
	otherAccount.Key = "account-notice"
	otherRole := notice
	otherRole.UserID++
	otherRole.Key = "role-notice"
	for _, recipient := range []Notice{otherAccount, otherRole} {
		if _, err := service.EnqueueNotice(ctx, recipient); err != nil {
			t.Fatalf("EnqueueNotice() for %q/%d: %v", recipient.AccountID, recipient.UserID, err)
		}
	}
	for i := range pendingNoticeLimit + 1 {
		notice.Key = strconv.Itoa(i)
		if _, err := service.EnqueueNotice(ctx, notice); err != nil {
			t.Fatalf("EnqueueNotice() error = %v", err)
		}
	}

	assertNotices := func(wantDelivered int, wantPending int64) {
		t.Helper()
		result, err := service.List(ctx, notice.AccountID, notice.UserID)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		var delivered int
		for _, mail := range result.Mails {
			if mail.Title == notice.Title && mail.IsRead == Unread {
				delivered++
			}
		}
		if delivered != wantDelivered {
			t.Fatalf("List() has %d unread notices, want %d", delivered, wantDelivered)
		}
		if pending, err := service.PendingNotices(ctx); err != nil || pending != wantPending {
			t.Fatalf("PendingNotices() = %d, %v, want %d, nil", pending, err, wantPending)
		}
	}
	assertNotices(pendingNoticeLimit, 3)
	assertNotices(pendingNoticeLimit+1, 2)
}

func TestNoticeRemainsPendingWhenMailboxDeliveryFails(t *testing.T) {
	t.Parallel()

	db := newTestDB(t)
	migrateMailbox(t, db)
	store := NewStore(db)
	service := NewService(store, nil, nil, nil)
	ctx := t.Context()
	notice := Notice{AccountID: testAccount, UserID: testUserID, Key: "retry", Text: "Queued notice"}
	state, err := store.EnsureState(ctx, notice.AccountID, notice.UserID, service.now().Unix())
	if err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	conflicting := Mail{ID: state.NextID, ExpireAt: service.now().Unix() + daySeconds}
	if err := store.InsertMail(ctx, notice.AccountID, notice.UserID, conflicting); err != nil {
		t.Fatalf("creating mail ID conflict: %v", err)
	}

	if err := service.DeliverNotice(ctx, notice); err == nil {
		t.Fatal("DeliverNotice() succeeded despite the conflicting mail ID")
	}
	if _, err := service.List(ctx, notice.AccountID, notice.UserID); err != nil {
		t.Fatalf("List() with a failed notice delivery error = %v", err)
	}
	if pending, err := service.PendingNotices(ctx); err != nil || pending != 1 {
		t.Fatalf("PendingNotices() = %d, %v, want 1, nil", pending, err)
	}
	if err := store.DeleteMail(ctx, notice.AccountID, notice.UserID, state.NextID); err != nil {
		t.Fatalf("removing mail ID conflict: %v", err)
	}
	if err := service.DeliverNotice(ctx, notice); err != nil {
		t.Fatalf("DeliverNotice() retry error = %v", err)
	}
	mail, err := store.Mail(ctx, notice.AccountID, notice.UserID, state.NextID)
	if err != nil || mail.Contents != notice.Text {
		t.Fatalf("Mail() = %+v, %v, want queued notice at original mail ID", mail, err)
	}
}

func TestDeliverNoticeRejectsMissingRecipientOrKey(t *testing.T) {
	t.Parallel()

	db := newTestDB(t)
	migrateMailbox(t, db)
	service := NewService(NewStore(db), nil, nil, nil)
	for _, tt := range []struct {
		name   string
		notice Notice
	}{
		{name: "missing account", notice: Notice{UserID: 1, Key: "event", Text: "notice"}},
		{name: "missing user id", notice: Notice{AccountID: "alice", Key: "event", Text: "notice"}},
		{name: "missing key", notice: Notice{AccountID: "alice", UserID: 1, Key: " ", Text: "notice"}},
		{name: "missing text", notice: Notice{AccountID: "alice", UserID: 1, Key: "event"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := service.DeliverNotice(t.Context(), tt.notice); !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("DeliverNotice() error = %v, want %v", err, ErrInvalidRequest)
			}
		})
	}
}
