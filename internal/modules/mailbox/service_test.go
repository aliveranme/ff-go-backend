package mailbox

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
)

const seededRoleDoc = `{
	"userid": 42,
	"pot": 10,
	"items": [
		{"itemId": "herb", "count": 2, "id": 1}
	]
}`

type testEnv struct {
	db     *sql.DB
	store  *Store
	roles  *roledata.Service
	saves  *saves.Store
	ledger *wallet.Ledger
	svc    *Service
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	db := newTestDB(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	savesMod := saves.New(db, nil, log)
	walletMod := wallet.New(db)
	mod := New(db, nil, nil, nil, log)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
		database.Source{Name: mod.Name(), FS: mod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	env := &testEnv{
		db:     db,
		store:  NewStore(db),
		roles:  roledata.New(savesMod.Store()),
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
	}
	env.putRole(t, seededRoleDoc)
	env.svc = NewService(env.store, env.roles, env.ledger, log)
	env.svc.now = func() time.Time { return time.Unix(fixtureUnix, 0) }
	return env
}

func (e *testEnv) putRole(t *testing.T, document string) {
	t.Helper()
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(document),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("roledata.Load() error = %v", err)
	}
	return role
}

func (e *testEnv) storedMail(t *testing.T, mailID int64) Mail {
	t.Helper()
	mail, err := e.store.Mail(t.Context(), testAccount, testUserID, mailID)
	if err != nil {
		t.Fatalf("store.Mail(%d) error = %v", mailID, err)
	}
	return mail
}

func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount,
		strconv.FormatInt(testUserID, 10), wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("ledger.Balance() error = %v", err)
	}
	return balance
}

func TestListSeedsAndNormalizes(t *testing.T) {
	env := newTestEnv(t)

	result, err := env.svc.List(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if result.Max != EmailMaxNum {
		t.Fatalf("Max = %d, want %d", result.Max, EmailMaxNum)
	}
	if len(result.Mails) != 3 {
		t.Fatalf("Mails len = %d, want 3", len(result.Mails))
	}

	first := result.Mails[0]
	if first.ID != 1 || first.IsRead != Unread || first.IsGet != UngetAward {
		t.Fatalf("mail 1 = %+v", first)
	}
	if first.ExpiredTime != 30*daySeconds {
		t.Fatalf("mail 1 ExpiredTime = %d, want %d", first.ExpiredTime, 30*daySeconds)
	}
	if first.ExpireAt != fixtureUnix+30*daySeconds {
		t.Fatalf("mail 1 ExpireAt = %d", first.ExpireAt)
	}
	if len(first.LocItems) != 1 || first.LocItems[0].ID != "liuyunganlu" ||
		first.LocItems[0].Num != 2 || first.LocItems[0].OnlyID != "loc_items_1_0_2" {
		t.Fatalf("mail 1 loc_items = %+v", first.LocItems)
	}
	if len(first.NewCurrencies) != 1 || first.NewCurrencies[0].OnlyID != "new_currencys_1_0_5" {
		t.Fatalf("mail 1 new_currencys = %+v", first.NewCurrencies)
	}
	if len(first.LocAttrs) != 1 || first.LocAttrs[0].ID != "pot" || first.LocAttrs[0].Num != 200 ||
		first.LocAttrs[0].OnlyID != "loc_attrs_1_0_200" {
		t.Fatalf("mail 1 loc_attrs = %+v", first.LocAttrs)
	}

	second := result.Mails[1]
	if len(second.NewCurrencies) != 1 || second.NewCurrencies[0].ID != "amartial" {
		t.Fatalf("mail 2 new_currencys = %+v", second.NewCurrencies)
	}
	if len(second.TitleItems) != 1 || second.TitleItems[0].ID != "50174" ||
		second.TitleItems[0].OnlyID != "title_items_2_0_1" {
		t.Fatalf("mail 2 title_items = %+v", second.TitleItems)
	}

	third := result.Mails[2]
	if third.IsRead != IsRead || third.IsGet != NotAward {
		t.Fatalf("mail 3 = %+v", third)
	}
	if len(third.LocItems)+len(third.NewCurrencies)+len(third.TitleItems) != 0 {
		t.Fatalf("mail 3 has attachments: %+v", third)
	}

	// 再拉一次不会重复撒种子。
	result, err = env.svc.List(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("List() (second) error = %v", err)
	}
	if len(result.Mails) != 3 {
		t.Fatalf("Mails len after second list = %d, want 3", len(result.Mails))
	}
}

func TestReadMarksMailRead(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	view, err := env.svc.Read(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if view.IsRead != IsRead || view.Title != "江湖邮驿·开箱礼" {
		t.Fatalf("Read() view = %+v", view)
	}
	if len(view.LocItems) != 1 {
		t.Fatalf("Read() loc_items = %+v", view.LocItems)
	}
	if stored := env.storedMail(t, 1); stored.IsRead != IsRead {
		t.Fatalf("stored is_read = %d, want %d", stored.IsRead, IsRead)
	}

	if _, err := env.svc.Read(ctx, testAccount, testUserID, 999); !errors.Is(err, ErrMailNotFound) {
		t.Fatalf("Read(999) error = %v, want ErrMailNotFound", err)
	}

	if err := env.store.InsertMail(ctx, testAccount, testUserID, Mail{
		ID:       80,
		Title:    "过期邮件",
		ExpireAt: fixtureUnix - 1,
	}); err != nil {
		t.Fatalf("InsertMail() error = %v", err)
	}
	if _, err := env.svc.Read(ctx, testAccount, testUserID, 80); !errors.Is(err, ErrMailExpired) {
		t.Fatalf("Read(expired) error = %v, want ErrMailExpired", err)
	}
	if err := env.svc.Delete(ctx, testAccount, testUserID, 80); !errors.Is(err, ErrMailExpired) {
		t.Fatalf("Delete(expired) error = %v, want ErrMailExpired", err)
	}
}

func TestClaimGrantsOnceAndMarks(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	result, err := env.svc.Claim(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if result.IsGet != GetAward {
		t.Fatalf("IsGet = %d, want %d", result.IsGet, GetAward)
	}
	if result.Msg != "已领取《江湖邮驿·开箱礼》的全部附件" {
		t.Fatalf("Msg = %q", result.Msg)
	}
	if result.CurrencyVersion != 2 {
		t.Fatalf("CurrencyVersion = %d, want 2", result.CurrencyVersion)
	}
	if result.ExpiredTime != 30*daySeconds {
		t.Fatalf("ExpiredTime = %d, want %d", result.ExpiredTime, 30*daySeconds)
	}
	if len(result.LocItems) != 1 || result.LocItems[0].OnlyID != "loc_items_1_0" {
		t.Fatalf("claim loc_items = %+v", result.LocItems)
	}
	if len(result.NewCurrencies) != 1 || len(result.LocAttrs) != 1 {
		t.Fatalf("claim currencies/attrs = %+v / %+v", result.NewCurrencies, result.LocAttrs)
	}

	role := env.role(t)
	if got := role.ItemCount("liuyunganlu"); got != 2 {
		t.Fatalf("liuyunganlu = %d, want 2", got)
	}
	if got := role.Currency("ningshendan"); got != 5 {
		t.Fatalf("ningshendan = %d, want 5", got)
	}
	if got := role.Currency("pot"); got != 210 {
		t.Fatalf("pot = %d, want 210", got)
	}
	if got := role.ItemCount("herb"); got != 2 {
		t.Fatalf("herb = %d, want 2 (untouched)", got)
	}

	stored := env.storedMail(t, 1)
	if stored.IsGet != GetAward || stored.Attachments.Unclaimed() {
		t.Fatalf("stored mail after claim = %+v", stored)
	}

	// 第二次领取：空附件、版本继续加一、账不变。
	again, err := env.svc.Claim(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Claim() (second) error = %v", err)
	}
	if len(again.LocItems)+len(again.NetItems)+len(again.LocAttrs)+
		len(again.NetAttrs)+len(again.NewCurrencies)+len(again.TitleItems) != 0 {
		t.Fatalf("second claim rewards = %+v, want empty", again.Rewards)
	}
	if again.IsGet != GetAward || again.CurrencyVersion != 3 {
		t.Fatalf("second claim = %+v", again)
	}
	role = env.role(t)
	if got := role.ItemCount("liuyunganlu"); got != 2 {
		t.Fatalf("liuyunganlu after second claim = %d, want 2", got)
	}
	if got := role.Currency("ningshendan"); got != 5 {
		t.Fatalf("ningshendan after second claim = %d, want 5", got)
	}

	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 999); !errors.Is(err, ErrMailNotFound) {
		t.Fatalf("Claim(999) error = %v, want ErrMailNotFound", err)
	}
}

func TestClaimAllMergesAndMarks(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	rewards, err := env.svc.RewardsList(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Rewards() error = %v", err)
	}
	if len(rewards.LocItems) != 1 || len(rewards.NewCurrencies) != 2 ||
		len(rewards.LocAttrs) != 1 || len(rewards.TitleItems) != 1 {
		t.Fatalf("rewards list = %+v", rewards)
	}

	result, err := env.svc.ClaimAll(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("ClaimAll() error = %v", err)
	}
	if len(result.IsGetList) != 2 {
		t.Fatalf("IsGetList = %+v, want 2 mails", result.IsGetList)
	}
	if result.IsGetList[0].ID != 1 || result.IsGetList[1].ID != 2 {
		t.Fatalf("IsGetList ids = %+v", result.IsGetList)
	}
	if result.IsGetList[0].ExpiredTime != 30*daySeconds {
		t.Fatalf("IsGetList[0].ExpiredTime = %d", result.IsGetList[0].ExpiredTime)
	}
	if result.Msg != "已领取全部邮件附件" {
		t.Fatalf("Msg = %q", result.Msg)
	}
	if result.CurrencyVersion != 2 {
		t.Fatalf("CurrencyVersion = %d, want 2", result.CurrencyVersion)
	}
	if len(result.ExpiredIDs) != 0 {
		t.Fatalf("ExpiredIDs = %v, want empty", result.ExpiredIDs)
	}
	if len(result.LocItems) != 1 || len(result.NewCurrencies) != 2 || len(result.TitleItems) != 1 {
		t.Fatalf("claim all rewards = %+v", result.Rewards)
	}

	role := env.role(t)
	if got := role.Currency("amartial"); got != 20 {
		t.Fatalf("amartial = %d, want 20", got)
	}
	if got := role.ItemCount("liuyunganlu"); got != 2 {
		t.Fatalf("liuyunganlu = %d, want 2", got)
	}

	rewards, err = env.svc.RewardsList(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Rewards() (after claim all) error = %v", err)
	}
	if len(rewards.LocItems)+len(rewards.NewCurrencies)+len(rewards.TitleItems) != 0 {
		t.Fatalf("rewards after claim all = %+v, want empty", rewards)
	}

	// 一键全领之后再领一次：成功但空，与 Python 一致。
	again, err := env.svc.ClaimAll(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("ClaimAll() (second) error = %v", err)
	}
	if len(again.IsGetList) != 0 || again.Msg != "" {
		t.Fatalf("second ClaimAll = %+v", again)
	}
	if again.CurrencyVersion != 3 {
		t.Fatalf("second ClaimAll CurrencyVersion = %d, want 3", again.CurrencyVersion)
	}
	if got := env.role(t).Currency("amartial"); got != 20 {
		t.Fatalf("amartial after second claim all = %d, want 20", got)
	}
}

func TestDeleteProcessedRules(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	// 种子 3 是已读纯文本 → 可直接清。
	deleted, err := env.svc.DeleteProcessed(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("DeleteProcessed() error = %v", err)
	}
	if len(deleted) != 1 || deleted[0] != 3 {
		t.Fatalf("DeleteProcessed() = %v, want [3]", deleted)
	}

	// 已读但附件没领完的不能删；读信之后仍是“未处理”。
	if _, err := env.svc.Read(ctx, testAccount, testUserID, 1); err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	deleted, err = env.svc.DeleteProcessed(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("DeleteProcessed() (after read) error = %v", err)
	}
	if len(deleted) != 0 {
		t.Fatalf("DeleteProcessed() after read = %v, want empty", deleted)
	}

	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 1); err != nil {
		t.Fatalf("Claim(1) error = %v", err)
	}
	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 2); err != nil {
		t.Fatalf("Claim(2) error = %v", err)
	}
	deleted, err = env.svc.DeleteProcessed(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("DeleteProcessed() (after claims) error = %v", err)
	}
	if len(deleted) != 2 || deleted[0] != 1 || deleted[1] != 2 {
		t.Fatalf("DeleteProcessed() after claims = %v, want [1 2]", deleted)
	}

	mails, err := env.store.Mails(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("Mails() error = %v", err)
	}
	if len(mails) != 0 {
		t.Fatalf("mails after delete processed = %d, want 0", len(mails))
	}

	if err := env.svc.Delete(ctx, testAccount, testUserID, 1); !errors.Is(err, ErrMailNotFound) {
		t.Fatalf("Delete(1) error = %v, want ErrMailNotFound", err)
	}
}

func TestListPrunesExpiredMails(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	if err := env.store.InsertMail(ctx, testAccount, testUserID, Mail{
		ID:       90,
		Title:    "过期邮件",
		IsGet:    UngetAward,
		ExpireAt: fixtureUnix - 10,
		Attachments: Attachments{
			LocItems: []Attachment{{ID: "herb", Num: 1}},
		},
	}); err != nil {
		t.Fatalf("InsertMail() error = %v", err)
	}
	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 90); !errors.Is(err, ErrMailExpired) {
		t.Fatalf("Claim(expired) error = %v, want ErrMailExpired", err)
	}

	result, err := env.svc.List(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(result.Mails) != 3 {
		t.Fatalf("List() len = %d, want 3 (expired pruned)", len(result.Mails))
	}
	if _, err := env.store.Mail(ctx, testAccount, testUserID, 90); !errors.Is(err, errNoMail) {
		t.Fatalf("expired mail still stored: %v", err)
	}
}

func TestClaimFailureKeepsMailClaimable(t *testing.T) {
	env := newTestEnv(t)
	env.putRole(t, `{"userid": 42, "pot": "abc", "items": []}`)
	ctx := t.Context()

	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 1); !errors.Is(err, ErrGrant) {
		t.Fatalf("Claim() error = %v, want ErrGrant", err)
	}
	stored := env.storedMail(t, 1)
	if stored.IsGet != UngetAward || !stored.Attachments.Unclaimed() {
		t.Fatalf("mail must stay claimable after grant failure: %+v", stored)
	}
	role := env.role(t)
	if got := role.ItemCount("liuyunganlu"); got != 0 {
		t.Fatalf("liuyunganlu = %d, want 0 (role update rolled back)", got)
	}
	if got := role.Currency("ningshendan"); got != 0 {
		t.Fatalf("ningshendan = %d, want 0 (role update rolled back)", got)
	}

	// 修好存档后同一封邮件还能领：失败路径不会吞奖励。
	env.putRole(t, `{"userid": 42, "pot": 1, "items": []}`)
	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 1); err != nil {
		t.Fatalf("Claim() after repair error = %v", err)
	}
	role = env.role(t)
	if got := role.ItemCount("liuyunganlu"); got != 2 {
		t.Fatalf("liuyunganlu after repair = %d, want 2", got)
	}
	if got := role.Currency("pot"); got != 201 {
		t.Fatalf("pot after repair = %d, want 201", got)
	}
}

func TestClaimMarkerBlocksReplay(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	// 模拟“已发放、标记已领取失败”的存档：领取记录在，邮件还没标。
	err := env.roles.Update(ctx, testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[claimsKey] = map[string]any{
			"1": json.Number(strconv.FormatInt(fixtureUnix, 10)),
		}
		return nil
	})
	if err != nil {
		t.Fatalf("roledata.Update() error = %v", err)
	}

	result, err := env.svc.Claim(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if len(result.LocItems)+len(result.NewCurrencies)+len(result.LocAttrs) != 0 {
		t.Fatalf("replayed claim rewards = %+v, want empty", result.Rewards)
	}
	if result.IsGet != GetAward {
		t.Fatalf("IsGet = %d, want %d", result.IsGet, GetAward)
	}
	if got := env.role(t).ItemCount("liuyunganlu"); got != 0 {
		t.Fatalf("liuyunganlu = %d, want 0 (marker must block re-grant)", got)
	}
	if stored := env.storedMail(t, 1); stored.IsGet != GetAward {
		t.Fatalf("stored is_get = %d, want %d", stored.IsGet, GetAward)
	}
}

func TestDeliverGrantsYuanbaoThroughLedger(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	id, err := env.svc.Deliver(ctx, testAccount, testUserID, "系统补偿", "附件见信。", []SystemItem{
		{ID: "fuyuandan", Num: 2},
		{ID: wallet.AccountCurrency, Num: 7, Currency: true},
	})
	if err != nil {
		t.Fatalf("Deliver() error = %v", err)
	}
	if id != 4 {
		t.Fatalf("Deliver() id = %d, want 4", id)
	}

	result, err := env.svc.List(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(result.Mails) != 4 {
		t.Fatalf("List() len = %d, want 4", len(result.Mails))
	}
	delivered := result.Mails[3]
	if delivered.Title != "系统补偿" || delivered.IsRead != Unread || delivered.IsGet != UngetAward {
		t.Fatalf("delivered mail = %+v", delivered)
	}
	if len(delivered.LocItems) != 1 || len(delivered.NewCurrencies) != 1 {
		t.Fatalf("delivered attachments = %+v", delivered)
	}

	claim, err := env.svc.Claim(ctx, testAccount, testUserID, id)
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	if len(claim.LocItems) != 1 || len(claim.NewCurrencies) != 1 {
		t.Fatalf("claim rewards = %+v", claim.Rewards)
	}
	if got := env.yuanbao(t); got != 7 {
		t.Fatalf("yuanbao balance = %d, want 7", got)
	}
	role := env.role(t)
	if got := role.Currency(wallet.AccountCurrency); got != 7 {
		t.Fatalf("role yuanbao = %d, want 7", got)
	}
	if got := role.ItemCount("fuyuandan"); got != 2 {
		t.Fatalf("fuyuandan = %d, want 2", got)
	}

	// 重放：钱包幂等键 + 邮件已领取，余额不变。
	if _, err := env.svc.Claim(ctx, testAccount, testUserID, id); err != nil {
		t.Fatalf("Claim() (second) error = %v", err)
	}
	if got := env.yuanbao(t); got != 7 {
		t.Fatalf("yuanbao balance after replay = %d, want 7", got)
	}
	if got := env.role(t).ItemCount("fuyuandan"); got != 2 {
		t.Fatalf("fuyuandan after replay = %d, want 2", got)
	}
}

func TestMailboxIsPerRole(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	if _, err := env.svc.List(ctx, testAccount, testUserID); err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if err := env.saves.PutRoleSave(ctx, saves.RoleSave{
		AccountID: "acct-other",
		UserID:    7,
		SlotIndex: 1,
		Document:  []byte(seededRoleDoc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
	if _, err := env.svc.List(ctx, "acct-other", 7); err != nil {
		t.Fatalf("List() (other role) error = %v", err)
	}
	first, err := env.svc.Claim(ctx, testAccount, testUserID, 1)
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	other, err := env.svc.Claim(ctx, "acct-other", 7, 1)
	if err != nil {
		t.Fatalf("Claim() (other role) error = %v", err)
	}
	if len(first.LocItems) != 1 || len(other.LocItems) != 1 {
		t.Fatalf("both roles should claim their own mail: %+v / %+v", first.Rewards, other.Rewards)
	}
}

func TestStoreMailsDecodesUnknownAttachmentFields(t *testing.T) {
	store := newTestStore(t)
	ctx := t.Context()

	if _, err := store.EnsureState(ctx, testAccount, testUserID, fixtureUnix); err != nil {
		t.Fatalf("EnsureState() error = %v", err)
	}
	// 直接写一份老格式附件（带 onlyId/name），确认读回不丢字段。
	if err := store.InsertMail(ctx, testAccount, testUserID, Mail{
		ID:       120,
		Title:    "旧格式",
		IsGet:    UngetAward,
		ExpireAt: fixtureUnix + daySeconds,
		Attachments: Attachments{
			NetItems: []Attachment{{ID: "gem", Num: 3, OnlyID: "fixed-only", Name: "宝石"}},
		},
	}); err != nil {
		t.Fatalf("InsertMail() error = %v", err)
	}
	mail, err := store.Mail(ctx, testAccount, testUserID, 120)
	if err != nil {
		t.Fatalf("Mail() error = %v", err)
	}
	rewards := mail.Attachments.Normalized(mail.ID)
	if len(rewards.NetItems) != 1 {
		t.Fatalf("net_items = %+v", rewards.NetItems)
	}
	if rewards.NetItems[0].OnlyID != "fixed-only" || rewards.NetItems[0].Name != "宝石" {
		t.Fatalf("net_items[0] = %+v", rewards.NetItems[0])
	}
}

func TestDocumentShapeRoundTrip(t *testing.T) {
	// 角色档里的数组外壳与尾部数据必须原样保留（邮箱只改顶层字段）。
	env := newTestEnv(t)
	env.putRole(t, `[{"userid": 42, "pot": 0, "items": []},{"client":"tail"}]`)
	ctx := t.Context()

	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 1); err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	saved, err := env.saves.GetRoleSave(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("GetRoleSave() error = %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(saved.Document))
	decoder.UseNumber()
	var document []any
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("decoding document: %v", err)
	}
	if len(document) != 2 {
		t.Fatalf("document len = %d, want 2", len(document))
	}
	tail, ok := document[1].(map[string]any)
	if !ok || tail["client"] != "tail" {
		t.Fatalf("document tail = %v", document[1])
	}
}

func TestClaimFailsWhenItemContainerUnsupported(t *testing.T) {
	env := newTestEnv(t)
	// items 是对象而不是数组：roledata.AddItem 无处落账，必须报错而不是静默丢物品。
	env.putRole(t, `{"userid": 42, "pot": 0, "items": {}}`)
	ctx := t.Context()

	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 1); !errors.Is(err, ErrGrant) {
		t.Fatalf("Claim() error = %v, want ErrGrant", err)
	}
	if stored := env.storedMail(t, 1); stored.IsGet != UngetAward {
		t.Fatalf("mail marked claimed despite unsupported item container: is_get = %d", stored.IsGet)
	}
}

func TestClaimPrunesStaleMarkers(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()

	// 旧记录（超出保留期）与坏值都要在写入时清掉。
	err := env.roles.Update(ctx, testAccount, testUserID, func(role *roledata.Role) error {
		role.Doc[claimsKey] = map[string]any{
			"99":  json.Number(strconv.FormatInt(fixtureUnix-claimRetentionSeconds-1, 10)),
			"bad": "not-a-number",
		}
		return nil
	})
	if err != nil {
		t.Fatalf("roledata.Update() error = %v", err)
	}

	if _, err := env.svc.Claim(ctx, testAccount, testUserID, 1); err != nil {
		t.Fatalf("Claim() error = %v", err)
	}

	saved, err := env.saves.GetRoleSave(ctx, testAccount, testUserID)
	if err != nil {
		t.Fatalf("GetRoleSave() error = %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(saved.Document))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("decoding document: %v", err)
	}
	claims, ok := document[claimsKey].(map[string]any)
	if !ok {
		t.Fatalf("%s = %T, want object", claimsKey, document[claimsKey])
	}
	if len(claims) != 1 {
		t.Fatalf("claims = %v, want only the fresh marker", claims)
	}
	if _, ok := claims["1"]; !ok {
		t.Fatalf("claims = %v, want key 1", claims)
	}
}

func TestPrivilegeGiftDeliveredOnceToActiveYueka(t *testing.T) {
	env := newTestEnv(t)
	env.putRole(t, `{"userid":42,"_shop":{"privilege":{"yueka_expired_time":`+strconv.FormatInt(fixtureUnix+86400, 10)+`}}}`)
	result, err := env.svc.List(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(result.Mails) != 4 {
		t.Fatalf("Mails len = %d, want 4 (seeds + privilege gift)", len(result.Mails))
	}
	gift := result.Mails[3]
	if gift.Title != "江湖名士赠礼" || len(gift.LocItems) != 1 ||
		gift.LocItems[0].ID != "fuyuandan" || gift.LocItems[0].Num != 2 {
		t.Fatalf("privilege gift = %+v", gift)
	}
	if len(gift.LocAttrs) != 1 || gift.LocAttrs[0].ID != "jingMax" || gift.LocAttrs[0].Num != 100 {
		t.Fatalf("privilege gift attrs = %+v, want jingMax +100", gift.LocAttrs)
	}
	beforeJing := env.role(t).Int("jingMax")
	if _, err := env.svc.Claim(t.Context(), testAccount, testUserID, gift.ID); err != nil {
		t.Fatalf("Claim(privilege gift) error = %v", err)
	}
	if got := env.role(t).Int("jingMax"); got != beforeJing+100 {
		t.Fatalf("jingMax = %d, want %d after privilege gift", got, beforeJing+100)
	}
	if err := env.svc.Delete(t.Context(), testAccount, testUserID, gift.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	again, err := env.svc.List(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("second List() error = %v", err)
	}
	if len(again.Mails) != 3 {
		t.Fatalf("privilege gift resent: %d mails", len(again.Mails))
	}
}
