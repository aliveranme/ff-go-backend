package contentfill

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-contentfill"
	testUserID  = int64(42)
)

type testEnv struct {
	module *Module
	server *httptest.Server
	proto  *protocol.Store
	saves  *saves.Store
	ledger *wallet.Ledger
	roles  *roledata.Service
	store  *Store
}

// newTestEnv 起一套临时 SQLite + 内嵌迁移 + 合成协议密钥的完整 contentfill 栈。
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "contentfill.db"))
	if err != nil {
		t.Fatalf("database.Open() error = %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing database: %v", err)
		}
	})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatalf("protocol.New() error = %v", err)
	}
	savesMod := saves.New(db, proto, log)
	walletMod := wallet.New(db)
	roles := roledata.New(savesMod.Store())
	economySvc := economy.NewService(roles, walletMod.Ledger())
	mod := New(db, roles, economySvc, walletMod.Ledger(), dataver.New(1), proto, log)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
		database.Source{Name: mod.Name(), FS: mod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	env := &testEnv{
		module: mod,
		server: server,
		proto:  proto,
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
		roles:  roles,
		store:  mod.Service().store,
	}
	env.seed(t, testAccount, testUserID)
	return env
}

func seededDoc(userID int64) []byte {
	return []byte(fmt.Sprintf(`{
	"userid": %d,
	"lv": 600,
	"dataVer": 3,
	"currencyVersion": 2,
	"items": [],
	"family": {"name": "wudang", "id": "wudang"},
	"_teacherBuild": {
		"seeded": true,
		"familyId": "wudang",
		"featscount": 200,
		"builds": {
			"100": {"exp": 0, "lv": 0, "state": 0},
			"101": {"exp": 0, "lv": 0, "state": 0},
			"115": {"exp": 90, "lv": 1, "state": 0}
		}
	}
}`, userID))
}

// seed 写入角色存档并给钱包充好各币种。
func (e *testEnv) seed(t *testing.T, account string, userID int64) {
	t.Helper()
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: account,
		UserID:    userID,
		SlotIndex: 1,
		Document:  seededDoc(userID),
	}); err != nil {
		t.Fatalf("PutRoleSave(%s/%d) error = %v", account, userID, err)
	}
	seed := map[string]int64{
		"yuanbao":      100_000,
		"gongxiandian": 50_000,
		"gbpoint":      500,
		"sgbpoint":     1_000,
		"bmaterials1":  360,
		"bmaterials2":  360,
		"bmaterials3":  360,
		"bmaterials4":  360,
		"bmaterials5":  360,
		"bmaterials6":  360,
	}
	for currency, amount := range seed {
		bucket := roleBucket(userID)
		if currency == wallet.AccountCurrency {
			bucket = ""
		}
		if _, err := e.ledger.Credit(t.Context(), wallet.Entry{
			IdempotencyKey: fmt.Sprintf("seed-%s-%s-%d", account, currency, userID),
			AccountID:      account,
			RoleID:         bucket,
			Currency:       currency,
			Amount:         amount,
			Reference:      "test-seed",
		}); err != nil {
			t.Fatalf("seeding %s for %s/%d: %v", currency, account, userID, err)
		}
	}
}

// call 发一次 FZJH03 加密请求并解出应答 (account/userID 为空时用缺省值)。
func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	return e.callAs(t, method, path, body, testAccount, testUserID)
}

func (e *testEnv) callAs(t *testing.T, method, path string, body map[string]any, account string, userID int64) map[string]any {
	t.Helper()
	plain := []byte("{}")
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encoding request body: %v", err)
		}
		plain = encoded
	}
	encrypted, err := e.proto.BusinessBytes(plain)
	if err != nil {
		t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", account)
	req.Header.Set("userid", strconv.FormatInt(userID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return out
}

// dataOf 断言 errcode 为 0 并返回 data 对象。
func dataOf(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := errcode(response); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object: %v", response["data"], response)
	}
	return data
}

// listOf 断言 errcode 为 0 并返回 data 数组。
func listOf(t *testing.T, response map[string]any) []any {
	t.Helper()
	if code := errcode(response); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	rows, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array: %v", response["data"], response)
	}
	return rows
}

func errcode(response map[string]any) int64 {
	return int64(numAt(response, "errcode"))
}

func numAt(container map[string]any, key string) float64 {
	if value, ok := container[key].(float64); ok {
		return value
	}
	return 0
}

func intAt(container map[string]any, key string) int64 {
	return int64(numAt(container, key))
}

func textAt(container map[string]any, key string) string {
	if value, ok := container[key].(string); ok {
		return value
	}
	return ""
}

func mapAt(container map[string]any, key string) map[string]any {
	if value, ok := container[key].(map[string]any); ok {
		return value
	}
	return map[string]any{}
}

// walletBalance 读钱包余额 (元宝走账号桶)。
func (e *testEnv) walletBalance(t *testing.T, account string, userID int64, currency string) int64 {
	t.Helper()
	bucket := roleBucket(userID)
	if currency == wallet.AccountCurrency {
		bucket = ""
	}
	value, err := e.ledger.Balance(t.Context(), account, bucket, currency)
	if err != nil {
		t.Fatalf("reading %s balance: %v", currency, err)
	}
	return value
}

// roleDoc 读取角色档。
func (e *testEnv) roleDoc(t *testing.T, account string, userID int64) map[string]any {
	t.Helper()
	saved, err := e.saves.GetRoleSave(t.Context(), account, userID)
	if err != nil {
		t.Fatalf("GetRoleSave() error = %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(saved.Document, &document); err != nil {
		// 存档可能是 [ {...} ] 形状。
		var array []any
		if err := json.Unmarshal(saved.Document, &array); err != nil {
			t.Fatalf("decoding role save: %v", err)
		}
		document, _ = array[0].(map[string]any)
	}
	return document
}

// itemCount 返回角色档 items 里某件物品的数量。
func (e *testEnv) itemCount(t *testing.T, itemID string) int64 {
	t.Helper()
	doc := e.roleDoc(t, testAccount, testUserID)
	items, _ := doc["items"].([]any)
	var total int64
	for _, raw := range items {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if textAt(entry, "itemId") == itemID {
			total += intAt(entry, "count")
		}
	}
	return total
}

// teacherBuild 返回角色档 _teacherBuild。
func (e *testEnv) teacherBuild(t *testing.T) map[string]any {
	t.Helper()
	return mapAt(e.roleDoc(t, testAccount, testUserID), "_teacherBuild")
}

// setTeacherBuild 直接改角色档里的师门建设账 (模拟 social 模块的既有进度)。
func (e *testEnv) setTeacherBuild(t *testing.T, build map[string]any) {
	t.Helper()
	doc := e.roleDoc(t, testAccount, testUserID)
	current := mapAt(doc, "_teacherBuild")
	for key, value := range build {
		current[key] = value
	}
	doc["_teacherBuild"] = current
	encoded, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding role doc: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  encoded,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

// content 是模块的内容层 (测试断言借用)。
func (e *testEnv) content() *Content { return e.module.Service().Content() }
