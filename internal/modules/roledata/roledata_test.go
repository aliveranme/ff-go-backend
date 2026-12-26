package roledata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
)

const (
	testAccount = "acct-1"
	testUserID  = int64(42)
)

func newTestService(t *testing.T) (*Service, *saves.Store) {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "roledata.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})

	module := saves.New(db, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := database.Migrate(t.Context(), db, database.Source{Name: module.Name(), FS: module.Migrations()}); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	store := module.Store()
	return New(store), store
}

func seedRole(t *testing.T, store *saves.Store, document string) {
	t.Helper()

	err := store.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(document),
	})
	if err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func storedDocument(t *testing.T, store *saves.Store) []byte {
	t.Helper()

	saved, err := store.GetRoleSave(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("GetRoleSave() error = %v", err)
	}
	return saved.Document
}

func decodeStored(t *testing.T, raw []byte) any {
	t.Helper()

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("decoding stored document %q: %v", raw, err)
	}
	return value
}

func objectAt(t *testing.T, value any) map[string]any {
	t.Helper()

	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("value is %T, want object", value)
	}
	return object
}

func numberText(t *testing.T, value any) string {
	t.Helper()

	number, ok := value.(json.Number)
	if !ok {
		t.Fatalf("value is %T (%v), want json.Number", value, value)
	}
	return number.String()
}

func TestServiceRoundTripArray(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `[{"name":"hero","big":9007199254740993,"nested":{"keep":true,"list":[1,2,{"deep":"x"}]},"items":[],"_ItemOnlyId":5},{"tail":{"big":9007199254740995},"k":"v"}]`)

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if role.AccountID != testAccount || role.UserID != testUserID {
		t.Fatalf("Load() identity = %q/%d, want %q/%d", role.AccountID, role.UserID, testAccount, testUserID)
	}
	if got := role.Int("big"); got != 9007199254740993 {
		t.Fatalf("Int(big) = %d, want 9007199254740993", got)
	}
	if got := role.String("name"); got != "hero" {
		t.Fatalf("String(name) = %q, want hero", got)
	}

	if err := service.Update(t.Context(), testAccount, testUserID, func(role *Role) error {
		role.SetString("added", "yes")
		role.AddItem("potion", 2)
		return nil
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	role, err = service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() after update error = %v", err)
	}
	if got := role.String("added"); got != "yes" {
		t.Fatalf("String(added) = %q, want yes", got)
	}
	if got := role.ItemCount("potion"); got != 2 {
		t.Fatalf("ItemCount(potion) = %d, want 2", got)
	}

	value := decodeStored(t, storedDocument(t, store))
	array, ok := value.([]any)
	if !ok || len(array) != 2 {
		t.Fatalf("stored document = %T with %d elements, want array with 2", value, len(array))
	}
	first := objectAt(t, array[0])
	if got := numberText(t, first["big"]); got != "9007199254740993" {
		t.Fatalf("stored big = %s, want 9007199254740993", got)
	}
	nested := objectAt(t, first["nested"])
	if nested["keep"] != true {
		t.Fatalf("stored nested.keep = %v, want true", nested["keep"])
	}
	list, ok := nested["list"].([]any)
	if !ok || len(list) != 3 {
		t.Fatalf("stored nested.list = %v, want 3 elements", nested["list"])
	}
	if deep := objectAt(t, list[2])["deep"]; deep != "x" {
		t.Fatalf("stored nested.list[2].deep = %v, want x", deep)
	}

	tail := objectAt(t, array[1])
	if tail["k"] != "v" {
		t.Fatalf("stored tail.k = %v, want v", tail["k"])
	}
	tailInner := objectAt(t, tail["tail"])
	if got := numberText(t, tailInner["big"]); got != "9007199254740995" {
		t.Fatalf("stored tail.big = %s, want 9007199254740995", got)
	}

	items, ok := first["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("stored items = %v, want one item", first["items"])
	}
	item := objectAt(t, items[0])
	if item["itemId"] != "potion" || numberText(t, item["count"]) != "2" {
		t.Fatalf("stored item = %v, want potion x2", item)
	}
	if numberText(t, item["id"]) != "5" {
		t.Fatalf("stored item id = %v, want 5", item["id"])
	}
	if got := numberText(t, first["_ItemOnlyId"]); got != "6" {
		t.Fatalf("stored _ItemOnlyId = %s, want 6", got)
	}
}

func TestServiceRoundTripBareObject(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"userid":42,"big":9007199254740993,"unknown":{"a":[1,{"b":2}]}}`)

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := role.Int("big"); got != 9007199254740993 {
		t.Fatalf("Int(big) = %d, want 9007199254740993", got)
	}
	if err := service.Update(t.Context(), testAccount, testUserID, func(role *Role) error {
		role.SetString("note", "kept")
		return nil
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	raw := storedDocument(t, store)
	if len(raw) == 0 || raw[0] != '{' {
		t.Fatalf("stored document starts with %q, want bare object", raw)
	}
	object := objectAt(t, decodeStored(t, raw))
	if got := numberText(t, object["big"]); got != "9007199254740993" {
		t.Fatalf("stored big = %s, want 9007199254740993", got)
	}
	unknown := objectAt(t, object["unknown"])
	if _, ok := unknown["a"].([]any); !ok {
		t.Fatalf("stored unknown.a = %v, want array", unknown["a"])
	}
	if object["note"] != "kept" {
		t.Fatalf("stored note = %v, want kept", object["note"])
	}
}

func TestUpdateFailingClosureDoesNotSave(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"money":5,"items":[]}`)

	injected := errors.New("boom")
	err := service.Update(t.Context(), testAccount, testUserID, func(role *Role) error {
		role.SetInt("money", 99)
		return injected
	})
	if !errors.Is(err, injected) {
		t.Fatalf("Update() error = %v, want %v", err, injected)
	}

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := role.Int("money"); got != 5 {
		t.Fatalf("money after failed update = %d, want 5", got)
	}
}

func TestLoadMissingRole(t *testing.T) {
	service, _ := newTestService(t)

	if _, err := service.Load(t.Context(), testAccount, testUserID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Load() error = %v, want ErrNotFound", err)
	}
}

func TestConcurrentUpdates(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"money":0,"items":[]}`)

	const workers = 10
	var wait sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			err := service.Update(context.Background(), testAccount, testUserID, func(role *Role) error {
				role.SetInt("money", role.Int("money")+1)
				return nil
			})
			if err != nil {
				errs <- err
			}
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Update() error = %v", err)
	}

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := role.Int("money"); got != workers {
		t.Fatalf("money = %d, want %d", got, workers)
	}

	service.locks.mu.Lock()
	entries := len(service.locks.entries)
	service.locks.mu.Unlock()
	if entries != 0 {
		t.Fatalf("lock entries = %d, want 0 after updates", entries)
	}
}

func TestCurrencySpendAndCap(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"money":100,"items":[]}`)

	var role *Role
	err := service.Update(t.Context(), testAccount, testUserID, func(current *Role) error {
		role = current
		if got := role.Currency("money"); got != 100 {
			t.Fatalf("Currency(money) = %d, want 100", got)
		}

		if got, err := role.SpendCurrency("money", 30); err != nil || got != 70 {
			t.Fatalf("SpendCurrency(30) = %d, %v, want 70, nil", got, err)
		}
		if got := role.Currency("money"); got != 70 {
			t.Fatalf("Currency(money) = %d, want 70", got)
		}

		if _, err := role.SpendCurrency("money", 100); !errors.Is(err, ErrInsufficientCurrency) {
			t.Fatalf("SpendCurrency(100) error = %v, want ErrInsufficientCurrency", err)
		}
		if got := role.Currency("money"); got != 70 {
			t.Fatalf("money after failed spend = %d, want 70", got)
		}

		if got, err := role.AddCurrency("money", 25, 0); err != nil || got != 95 {
			t.Fatalf("AddCurrency(+25) = %d, %v, want 95, nil", got, err)
		}
		if got, err := role.AddCurrency("money", 10, 100); err != nil || got != 100 {
			t.Fatalf("AddCurrency(+10, max 100) = %d, %v, want 100, nil", got, err)
		}
		if got, err := role.AddCurrency("money", -50, 100); err != nil || got != 50 {
			t.Fatalf("AddCurrency(-50) = %d, %v, want 50, nil", got, err)
		}
		if _, err := role.AddCurrency("money", -100, 100); !errors.Is(err, ErrInsufficientCurrency) {
			t.Fatalf("AddCurrency(-100) error = %v, want ErrInsufficientCurrency", err)
		}
		if got := role.Currency("money"); got != 50 {
			t.Fatalf("money after failed add = %d, want 50", got)
		}
		if got, err := role.AddCurrency("money", 0, 0); err != nil || got != 50 {
			t.Fatalf("AddCurrency(0) = %d, %v, want 50, nil", got, err)
		}
		if _, err := role.AddCurrency("", 1, 0); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("AddCurrency(empty) error = %v, want ErrInvalidKey", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	stored := objectAt(t, decodeStored(t, storedDocument(t, store)))
	if got := numberText(t, stored["money"]); got != "50" {
		t.Fatalf("stored money = %s, want 50", got)
	}
}

func TestCurrencyNumericString(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"money":"250","items":[]}`)

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := role.Currency("money"); got != 250 {
		t.Fatalf("Currency(money) = %d, want 250", got)
	}
	if got, err := role.SpendCurrency("money", 50); err != nil || got != 200 {
		t.Fatalf("SpendCurrency(50) = %d, %v, want 200, nil", got, err)
	}
}

func TestItemAddAndSpend(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"items":[],"_ItemOnlyId":7}`)

	var role *Role
	err := service.Update(t.Context(), testAccount, testUserID, func(current *Role) error {
		role = current

		role.AddItem("potion", 2)
		if got := role.ItemCount("potion"); got != 2 {
			t.Fatalf("ItemCount(potion) = %d, want 2", got)
		}
		role.AddItem("potion", 3)
		if got := role.ItemCount("potion"); got != 5 {
			t.Fatalf("ItemCount(potion) after add = %d, want 5", got)
		}

		items := role.Doc["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("items length = %d, want 1", len(items))
		}
		item := objectAt(t, items[0])
		if numberText(t, item["id"]) != "7" {
			t.Fatalf("first item id = %v, want 7", item["id"])
		}
		if got := role.Int("_ItemOnlyId"); got != 8 {
			t.Fatalf("_ItemOnlyId = %d, want 8", got)
		}

		if got, err := role.SpendItem("potion", 4); err != nil || got != 1 {
			t.Fatalf("SpendItem(4) = %d, %v, want 1, nil", got, err)
		}
		if got, err := role.SpendItem("potion", 2); !errors.Is(err, ErrInsufficientItem) || got != 0 {
			t.Fatalf("SpendItem(2) = %d, %v, want 0, ErrInsufficientItem", got, err)
		}
		if got := role.ItemCount("potion"); got != 1 {
			t.Fatalf("ItemCount(potion) after failed spend = %d, want 1", got)
		}
		if got, err := role.SpendItem("potion", 1); err != nil || got != 0 {
			t.Fatalf("SpendItem(1) = %d, %v, want 0, nil", got, err)
		}
		if items := role.Doc["items"].([]any); len(items) != 0 {
			t.Fatalf("items after spending all = %v, want empty", items)
		}

		role.AddItem("potion", -2)
		role.AddItem("", 5)
		if got := role.ItemCount("potion"); got != 0 {
			t.Fatalf("ItemCount after invalid adds = %d, want 0", got)
		}
		if _, err := role.SpendItem("", 1); !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("SpendItem(empty) error = %v, want ErrInvalidKey", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	stored := objectAt(t, decodeStored(t, storedDocument(t, store)))
	if items, ok := stored["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("stored items = %v, want empty array", stored["items"])
	}
}

func TestItemShapes(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{
		"items":[
			{"itemId":"herb","count":"3","id":1},
			{"itemId":"herb","count":2,"id":4,"custom":{"a":1}},
			{"itemId":"rock","count":1,"id":2},
			{"itemId":"scroll","count":"4","id":3},
			"opaque"
		],
		"equips":[],
		"ckitems":[{"itemId":"token","count":4}],
		"storage":{"cangyige":[{"itemId":"gem","total":2,"web_id":"1"}]}
	}`)

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if got := role.ItemCount("herb"); got != 5 {
		t.Fatalf("ItemCount(herb) = %d, want 5", got)
	}
	if got := role.ItemCount("token"); got != 4 {
		t.Fatalf("ItemCount(token) = %d, want 4", got)
	}
	if got := role.ItemCount("gem"); got != 2 {
		t.Fatalf("ItemCount(gem) = %d, want 2", got)
	}
	if got := role.ItemCount("rock"); got != 1 {
		t.Fatalf("ItemCount(rock) = %d, want 1", got)
	}
	if got := role.ItemCount("missing"); got != 0 {
		t.Fatalf("ItemCount(missing) = %d, want 0", got)
	}

	if got, err := role.SpendItem("herb", 4); err != nil || got != 1 {
		t.Fatalf("SpendItem(herb, 4) = %d, %v, want 1, nil", got, err)
	}
	items := role.Doc["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("items length after spend = %d, want 4", len(items))
	}
	herb := objectAt(t, items[0])
	if got := numberText(t, herb["count"]); got != "1" {
		t.Fatalf("herb count = %s, want 1", got)
	}
	custom := objectAt(t, herb["custom"])
	if numberText(t, custom["a"]) != "1" {
		t.Fatalf("herb custom.a = %v, want 1", custom["a"])
	}

	if got, err := role.SpendItem("gem", 1); err != nil || got != 1 {
		t.Fatalf("SpendItem(gem, 1) = %d, %v, want 1, nil", got, err)
	}
	storage := objectAt(t, role.Doc["storage"])
	cangyige := storage["cangyige"].([]any)
	gem := objectAt(t, cangyige[0])
	if numberText(t, gem["total"]) != "1" || gem["web_id"] != "1" {
		t.Fatalf("stored gem = %v, want total 1 and web_id 1", gem)
	}

	if _, err := role.SpendItem("token", 5); !errors.Is(err, ErrInsufficientItem) {
		t.Fatalf("SpendItem(token, 5) error = %v, want ErrInsufficientItem", err)
	}

	if got, err := role.SpendItem("scroll", 1); err != nil || got != 3 {
		t.Fatalf("SpendItem(scroll, 1) = %d, %v, want 3, nil", got, err)
	}
	scroll := objectAt(t, items[2])
	if scroll["count"] != "3" {
		t.Fatalf("scroll count = %#v, want string \"3\"", scroll["count"])
	}

	role.AddItem("herb", 2)
	if got := numberText(t, herb["count"]); got != "3" {
		t.Fatalf("herb count after add = %s, want 3", got)
	}
	if items := role.Doc["items"].([]any); len(items) != 4 {
		t.Fatalf("items length after add = %d, want 4", len(items))
	}

	role.AddItem("newitem", 2)
	items = role.Doc["items"].([]any)
	if len(items) != 5 {
		t.Fatalf("items length after new item = %d, want 5", len(items))
	}
	added := objectAt(t, items[len(items)-1])
	if added["itemId"] != "newitem" || numberText(t, added["count"]) != "2" {
		t.Fatalf("added item = %v, want newitem x2", added)
	}
	if _, ok := added["id"]; ok {
		t.Fatalf("added item has id %v, want none without _ItemOnlyId", added["id"])
	}
}

func TestItemSpecialBoxes(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{
		"items":[],
		"medicinalBox":[{"itemId":"duyaoyc001","count":3,"id":10}],
		"smeltBox":[{"itemId":"cuiliancailiao1","count":2,"id":11}],
		"shuxiang":[{"itemId":"bookpage","count":4,"id":12}],
		"zhaoShuXiang":[{"itemId":"residual","count":1,"id":13}],
		"literaryBox":[{"itemId":"jianghudushu1","count":1,"exp":120,"id":14}],
		"decorative":[{"itemId":"mask01","count":1,"portraitType":"mask"}],
		"cwItems":[{"itemId":"storageitem","count":5}]
	}`)

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	for itemID, want := range map[string]int64{
		"duyaoyc001": 3, "cuiliancailiao1": 2, "bookpage": 4,
		"residual": 1, "jianghudushu1": 1, "mask01": 1, "storageitem": 5,
	} {
		if got := role.ItemCount(itemID); got != want {
			t.Fatalf("ItemCount(%s) = %d, want %d", itemID, got, want)
		}
	}

	if got, err := role.SpendItem("duyaoyc001", 2); err != nil || got != 1 {
		t.Fatalf("SpendItem(duyaoyc001, 2) = %d, %v, want 1, nil", got, err)
	}
	box := role.Doc["medicinalBox"].([]any)
	if len(box) != 1 || numberText(t, objectAt(t, box[0])["count"]) != "1" {
		t.Fatalf("medicinalBox = %v, want one stack of 1", box)
	}
	if got, err := role.SpendItem("jianghudushu1", 1); err != nil || got != 0 {
		t.Fatalf("SpendItem(jianghudushu1, 1) = %d, %v, want 0, nil", got, err)
	}
	if box := role.Doc["literaryBox"].([]any); len(box) != 0 {
		t.Fatalf("literaryBox = %v, want empty after spend", box)
	}
	if _, err := role.SpendItem("cuiliancailiao1", 3); !errors.Is(err, ErrInsufficientItem) {
		t.Fatalf("SpendItem(cuiliancailiao1, 3) error = %v, want ErrInsufficientItem", err)
	}
}

func TestItemUnsupportedShape(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"items":{}}`)

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := role.ItemCount("anything"); got != 0 {
		t.Fatalf("ItemCount = %d, want 0", got)
	}
	role.AddItem("anything", 1)
	if _, err := role.SpendItem("anything", 1); !errors.Is(err, ErrUnsupportedShape) {
		t.Fatalf("SpendItem() error = %v, want ErrUnsupportedShape", err)
	}
	if doc, ok := role.Doc["items"].(map[string]any); !ok || len(doc) != 0 {
		t.Fatalf("items = %v, want untouched empty object", role.Doc["items"])
	}
}

func TestItemEquipsList(t *testing.T) {
	service, store := newTestService(t)
	seedRole(t, store, `{"items":[{"itemId":"herb","count":1}],"equips":[{"itemId":"sword","count":1,"durability":10}]}`)

	role, err := service.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got := role.ItemCount("sword"); got != 1 {
		t.Fatalf("ItemCount(sword) = %d, want 1", got)
	}
	if got, err := role.SpendItem("sword", 1); err != nil || got != 0 {
		t.Fatalf("SpendItem(sword, 1) = %d, %v, want 0, nil", got, err)
	}
	if equips := role.Doc["equips"].([]any); len(equips) != 0 {
		t.Fatalf("equips after spend = %v, want empty", equips)
	}
}

func TestAddItemRoutesSpecialBoxes(t *testing.T) {
	role := &Role{Doc: map[string]any{"items": []any{}, "medicinalBox": []any{}, "smeltBox": []any{}}}
	role.AddItem("duyaoyc001", 2)
	role.AddItem("poison005", 1)
	role.AddItem("cuiliancailiao1", 3)
	role.AddItem("duanzaocailiao2", 4)
	role.AddItem("zhuozi001", 1)

	for box, want := range map[string]string{
		"medicinalBox": "duyaoyc001:2,poison005:1",
		"smeltBox":     "cuiliancailiao1:3,duanzaocailiao2:4",
		"items":        "zhuozi001:1",
	} {
		list, _ := role.Doc[box].([]any)
		got := ""
		for _, raw := range list {
			entry, _ := raw.(map[string]any)
			if got != "" {
				got += ","
			}
			got += entry["itemId"].(string) + ":" + numberText(t, entry["count"])
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", box, got, want)
		}
	}
}
