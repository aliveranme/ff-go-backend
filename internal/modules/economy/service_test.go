package economy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
)

const (
	testAccount = "acct-economy"
	testUserID  = int64(42)
)

const seededRoleDoc = `{
	"userid": 42,
	"dataVer": 7,
	"currencyVersion": 3,
	"items": [
		{"itemId": "minditem1", "count": 5, "id": 1},
		{"itemId": "herb", "total": 2, "web_id": "1"},
		{"itemId": "chair", "count": 2, "id": 2}
	],
	"storage": {
		"home": [{"itemId": "chair", "count": 9}, {"itemId": "lamp", "count": 4}]
	}
}`

func newTestService(t *testing.T) (*Service, *saves.Store, *wallet.Ledger) {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "economy.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	savesMod := saves.New(db, nil, log)
	walletMod := wallet.New(db)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	return NewService(roledata.New(savesMod.Store()), walletMod.Ledger()), savesMod.Store(), walletMod.Ledger()
}

func seedRole(t *testing.T, store *saves.Store) {
	t.Helper()
	if err := store.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(seededRoleDoc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func storedRole(t *testing.T, store *saves.Store) map[string]any {
	t.Helper()
	saved, err := store.GetRoleSave(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("GetRoleSave() error = %v", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(saved.Document))
	decoder.UseNumber()
	var doc map[string]any
	if err := decoder.Decode(&doc); err != nil {
		t.Fatalf("decoding role document: %v", err)
	}
	return doc
}

func mustItem(t *testing.T, svc *Service, itemID string) Item {
	t.Helper()
	item, err := svc.Item(t.Context(), testAccount, testUserID, itemID)
	if err != nil {
		t.Fatalf("Item(%q) error = %v", itemID, err)
	}
	return item
}

func TestItemAddGetSpend(t *testing.T) {
	svc, store, _ := newTestService(t)
	seedRole(t, store)

	item := mustItem(t, svc, "minditem1")
	if item.Count != 5 {
		t.Fatalf("initial count = %d, want 5", item.Count)
	}
	if item.Limit != DefaultItemLimit {
		t.Fatalf("limit = %d, want %d", item.Limit, DefaultItemLimit)
	}
	if item.DataVer != 7 {
		t.Fatalf("dataVer = %d, want 7", item.DataVer)
	}

	item, err := svc.AddItem(t.Context(), testAccount, testUserID, "minditem1", 3)
	if err != nil {
		t.Fatalf("AddItem(+3) error = %v", err)
	}
	if item.Count != 8 {
		t.Fatalf("count after +3 = %d, want 8", item.Count)
	}

	item, err = svc.SpendItem(t.Context(), testAccount, testUserID, "minditem1", 6)
	if err != nil {
		t.Fatalf("SpendItem(6) error = %v", err)
	}
	if item.Count != 2 {
		t.Fatalf("count after spend = %d, want 2", item.Count)
	}

	if _, err := svc.AddItem(t.Context(), testAccount, testUserID, "minditem1", -3); !errors.Is(err, roledata.ErrInsufficientItem) {
		t.Fatalf("AddItem(-3) error = %v, want ErrInsufficientItem", err)
	}
	if item := mustItem(t, svc, "minditem1"); item.Count != 2 {
		t.Fatalf("count after rejected spend = %d, want 2", item.Count)
	}

	// total 形态的堆也能扣。
	item, err = svc.SpendItem(t.Context(), testAccount, testUserID, "herb", 1)
	if err != nil {
		t.Fatalf("SpendItem(herb,1) error = %v", err)
	}
	if item.Count != 1 {
		t.Fatalf("herb count = %d, want 1", item.Count)
	}

	// 档里没有的物品按 0 件处理, 扣减回 ErrInsufficientItem。
	if item := mustItem(t, svc, "ghost"); item.Count != 0 {
		t.Fatalf("unknown item count = %d, want 0", item.Count)
	}
	if _, err := svc.SpendItem(t.Context(), testAccount, testUserID, "ghost", 1); !errors.Is(err, roledata.ErrInsufficientItem) {
		t.Fatalf("SpendItem(ghost) error = %v, want ErrInsufficientItem", err)
	}

	// 新物品追加到 items 数组。
	if _, err := svc.AddItem(t.Context(), testAccount, testUserID, "400039", 30); err != nil {
		t.Fatalf("AddItem(new) error = %v", err)
	}
	if item := mustItem(t, svc, "400039"); item.Count != 30 {
		t.Fatalf("new item count = %d, want 30", item.Count)
	}
	doc := storedRole(t, store)
	items, ok := doc["items"].([]any)
	if !ok {
		t.Fatalf("stored items type = %T, want array", doc["items"])
	}
	found := false
	for _, element := range items {
		stack, ok := element.(map[string]any)
		if !ok {
			continue
		}
		if stack["itemId"] == "400039" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stored items missing new stack: %v", items)
	}
}

func TestItemMap(t *testing.T) {
	svc, store, _ := newTestService(t)
	seedRole(t, store)

	snapshot, err := svc.ItemMap(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("ItemMap() error = %v", err)
	}
	if snapshot.DataVer != 7 {
		t.Fatalf("dataVer = %d, want 7", snapshot.DataVer)
	}

	counts := make(map[string]int64, len(snapshot.Items))
	for _, item := range snapshot.Items {
		counts[item.ItemID] = item.Count
		if item.Limit != DefaultItemLimit {
			t.Fatalf("item %q limit = %d, want %d", item.ItemID, item.Limit, DefaultItemLimit)
		}
	}
	want := map[string]int64{"minditem1": 5, "herb": 2, "chair": 2, "lamp": 4}
	for itemID, count := range want {
		if counts[itemID] != count {
			t.Fatalf("item %q count = %d, want %d (all: %v)", itemID, counts[itemID], count, counts)
		}
	}
	if len(counts) != len(want) {
		t.Fatalf("item map = %v, want %v", counts, want)
	}
	if snapshot.Items[0].ItemID != "chair" || snapshot.Items[len(snapshot.Items)-1].ItemID != "minditem1" {
		t.Fatalf("items not sorted by itemId: %+v", snapshot.Items)
	}
}

func TestCurrencyViewAndUpdate(t *testing.T) {
	svc, store, ledger := newTestService(t)
	seedRole(t, store)

	view, err := svc.CurrencyView(t.Context(), testAccount, testUserID, "yinpiao")
	if err != nil {
		t.Fatalf("CurrencyView() error = %v", err)
	}
	if view.Number != 0 || view.Yuanbao != 0 {
		t.Fatalf("initial view = %+v, want zero balances", view)
	}
	if view.LimitNumber != CurrencyLimitUnknown || view.CostYB != CurrencyCostYB {
		t.Fatalf("view limits = %+v", view)
	}
	if view.CurrencyVersion != 3 || view.DataVer != 7 {
		t.Fatalf("view versions = %+v, want currencyVersion 3 dataVer 7", view)
	}

	update, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", []CurrencyDelta{
		{Currency: "mingbi", Amount: 100},
	}, "")
	if err != nil {
		t.Fatalf("UpdateCurrencies(add mingbi) error = %v", err)
	}
	if update.Balances["mingbi"] != 100 || update.First != "mingbi" {
		t.Fatalf("update = %+v", update)
	}
	if update.CurrencyVersion != 4 {
		t.Fatalf("currencyVersion = %d, want 4", update.CurrencyVersion)
	}

	view, err = svc.CurrencyView(t.Context(), testAccount, testUserID, "mingbi")
	if err != nil {
		t.Fatalf("CurrencyView(mingbi) error = %v", err)
	}
	if view.Number != 100 || view.CurrencyVersion != 4 {
		t.Fatalf("view after add = %+v", view)
	}

	update, err = svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "remove", []CurrencyDelta{
		{Currency: "mingbi", Amount: 40},
	}, "")
	if err != nil {
		t.Fatalf("UpdateCurrencies(remove mingbi) error = %v", err)
	}
	if update.Balances["mingbi"] != 60 {
		t.Fatalf("balance after remove = %d, want 60", update.Balances["mingbi"])
	}

	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "remove", []CurrencyDelta{
		{Currency: "mingbi", Amount: 100},
	}, ""); !errors.Is(err, roledata.ErrInsufficientCurrency) {
		t.Fatalf("overdraw error = %v, want ErrInsufficientCurrency", err)
	}
	if view, err = svc.CurrencyView(t.Context(), testAccount, testUserID, "mingbi"); err != nil || view.Number != 60 {
		t.Fatalf("balance after rejected spend = %+v, err = %v", view, err)
	}

	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", []CurrencyDelta{
		{Currency: "not_a_currency", Amount: 1},
	}, ""); !errors.Is(err, wallet.ErrUnknownCurrency) {
		t.Fatalf("unknown currency error = %v, want ErrUnknownCurrency", err)
	}

	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "multiply", []CurrencyDelta{
		{Currency: "mingbi", Amount: 1},
	}, ""); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("unknown action error = %v, want ErrInvalidRequest", err)
	}

	// 元宝走账号钱包, 同时回写角色档。
	update, err = svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", []CurrencyDelta{
		{Currency: wallet.AccountCurrency, Amount: 50},
	}, "")
	if err != nil {
		t.Fatalf("UpdateCurrencies(add yuanbao) error = %v", err)
	}
	if update.Balances[wallet.AccountCurrency] != 50 {
		t.Fatalf("yuanbao balance = %d, want 50", update.Balances[wallet.AccountCurrency])
	}
	balance, err := ledger.Balance(t.Context(), testAccount, "42", wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("ledger.Balance() error = %v", err)
	}
	if balance != 50 {
		t.Fatalf("ledger yuanbao = %d, want 50", balance)
	}
	if doc := storedRole(t, store); doc[wallet.AccountCurrency] == nil {
		t.Fatalf("role document missing yuanbao mirror: %v", doc)
	}

	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "remove", []CurrencyDelta{
		{Currency: wallet.AccountCurrency, Amount: 60},
	}, ""); !errors.Is(err, wallet.ErrInsufficientFunds) {
		t.Fatalf("overdraw yuanbao error = %v, want ErrInsufficientFunds", err)
	}

	view, err = svc.CurrencyView(t.Context(), testAccount, testUserID, wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("CurrencyView(yuanbao) error = %v", err)
	}
	if view.Number != 50 || view.Yuanbao != 50 {
		t.Fatalf("yuanbao view = %+v", view)
	}
}

func TestGrantCurrencies(t *testing.T) {
	svc, store, _ := newTestService(t)
	seedRole(t, store)

	grant, err := svc.GrantCurrencies(t.Context(), testAccount, testUserID, []CurrencyDelta{
		{Currency: "mingbi", Amount: -5}, // add_currency_by_type 取绝对值
		{Currency: "mingbi", Amount: 0},  // 0 视作 1
	})
	if err != nil {
		t.Fatalf("GrantCurrencies() error = %v", err)
	}
	if grant.Balances["mingbi"] != 6 {
		t.Fatalf("mingbi = %d, want 6", grant.Balances["mingbi"])
	}
	if grant.DataVer != 7 {
		t.Fatalf("dataVer = %d, want 7", grant.DataVer)
	}

	if _, err := svc.GrantCurrencies(t.Context(), testAccount, testUserID, []CurrencyDelta{
		{Currency: "not_a_currency", Amount: 1},
	}); !errors.Is(err, wallet.ErrUnknownCurrency) {
		t.Fatalf("unknown currency error = %v, want ErrUnknownCurrency", err)
	}

	result, err := svc.GrantCurrencyNumbers(t.Context(), testAccount, testUserID, []CurrencyDelta{
		{Currency: "yinpiao", Amount: 10},
		{Currency: "mingbi", Amount: -3},
	})
	if err != nil {
		t.Fatalf("GrantCurrencyNumbers() error = %v", err)
	}
	if got := result.Entries["yinpiao"]; got.Value != 10 || got.Count != 10 {
		t.Fatalf("yinpiao entry = %+v, want value 10 count 10", got)
	}
	if got := result.Entries["mingbi"]; got.Value != -3 || got.Count != 3 {
		t.Fatalf("mingbi entry = %+v, want value -3 count 3", got)
	}

	if _, err := svc.GrantCurrencyNumbers(t.Context(), testAccount, testUserID, []CurrencyDelta{
		{Currency: "mingbi", Amount: -100},
	}); !errors.Is(err, roledata.ErrInsufficientCurrency) {
		t.Fatalf("overdraw error = %v, want ErrInsufficientCurrency", err)
	}

	empty, err := svc.GrantCurrencyNumbers(t.Context(), testAccount, testUserID, nil)
	if err != nil {
		t.Fatalf("GrantCurrencyNumbers(empty) error = %v", err)
	}
	if len(empty.Entries) != 0 || empty.DataVer != 7 {
		t.Fatalf("empty result = %+v", empty)
	}
}

func TestTokenAliases(t *testing.T) {
	svc, store, _ := newTestService(t)
	seedRole(t, store)

	update, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", []CurrencyDelta{
		{Currency: "nian_bianpao", Amount: 3},
		{Currency: "sachet_key", Amount: 2},
		{Currency: "lucky_coin", Amount: 4},
	}, "")
	if err != nil {
		t.Fatalf("UpdateCurrencies(aliases) error = %v", err)
	}
	if update.Balances["bianpao"] != 3 {
		t.Fatalf("bianpao = %d, want 3", update.Balances["bianpao"])
	}
	if update.Balances["xiangnang"] != 2 {
		t.Fatalf("xiangnang = %d, want 2", update.Balances["xiangnang"])
	}
	if update.Balances["haoyuntongbao"] != 4 {
		t.Fatalf("haoyuntongbao = %d, want 4", update.Balances["haoyuntongbao"])
	}
}

func TestDispatchGrantDedupe(t *testing.T) {
	svc, store, _ := newTestService(t)
	seedRole(t, store)

	changes := []CurrencyDelta{{Currency: "yinpiao", Amount: 50}}
	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", changes, "task123"); err != nil {
		t.Fatalf("first dispatch grant error = %v", err)
	}
	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", changes, "task123"); !errors.Is(err, ErrDuplicateGrant) {
		t.Fatalf("duplicate dispatch grant error = %v, want ErrDuplicateGrant", err)
	}
	// 被拒的重复领取不能改余额。
	view, err := svc.CurrencyView(t.Context(), testAccount, testUserID, "yinpiao")
	if err != nil {
		t.Fatalf("CurrencyView() error = %v", err)
	}
	if view.Number != 50 {
		t.Fatalf("yinpiao = %d, want 50", view.Number)
	}

	// 另一个任务 id 正常发放; 非派遣形态的 addType 不去重。
	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", changes, "task124_y"); err != nil {
		t.Fatalf("second task grant error = %v", err)
	}
	for i := range 2 {
		if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", changes, "daily"); err != nil {
			t.Fatalf("non-dispatch grant %d error = %v", i, err)
		}
	}
	view, err = svc.CurrencyView(t.Context(), testAccount, testUserID, "yinpiao")
	if err != nil {
		t.Fatalf("CurrencyView() error = %v", err)
	}
	if view.Number != 200 {
		t.Fatalf("yinpiao = %d, want 200", view.Number)
	}
	if _, ok := storedRole(t, store)[grantLogKey]; !ok {
		t.Fatalf("role document missing %q", grantLogKey)
	}
}

func TestUnknownRole(t *testing.T) {
	svc, _, _ := newTestService(t)

	if _, err := svc.Item(t.Context(), testAccount, testUserID, "minditem1"); !errors.Is(err, roledata.ErrNotFound) {
		t.Fatalf("Item() error = %v, want ErrNotFound", err)
	}
	if _, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", []CurrencyDelta{
		{Currency: "mingbi", Amount: 1},
	}, ""); !errors.Is(err, roledata.ErrNotFound) {
		t.Fatalf("UpdateCurrencies() error = %v, want ErrNotFound", err)
	}
}

func TestConcurrentItemAdds(t *testing.T) {
	svc, store, _ := newTestService(t)
	seedRole(t, store)

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := range workers {
		wg.Go(func() {
			_, errs[i] = svc.AddItem(t.Context(), testAccount, testUserID, "minditem1", 1)
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d error = %v", i, err)
		}
	}
	if item := mustItem(t, svc, "minditem1"); item.Count != 5+workers {
		t.Fatalf("count = %d, want %d", item.Count, 5+workers)
	}
}
