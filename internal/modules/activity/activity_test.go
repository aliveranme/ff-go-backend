package activity

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-activity"
	testUserID  = int64(42)
)

// seededRoleDoc 是一份最小的客户端存档: 活动会读的货币与空背包。
const seededRoleDoc = `{
	"userid": 42,
	"dataVer": 3,
	"family": {"name": "baituoshan"},
	"items": [],
	"ckitems": [],
	"jinchanzhu": 5,
	"jianghuling": 0,
	"wuxueminglu": 0,
	"yirenitem1": 0,
	"baifangmingtie": 0,
	"miyao": 10,
	"baiduo": 20,
	"bianpao": 8,
	"xiangnang": 40,
	"canyechoice": 100,
	"liujinye": 0,
	"yuanbao": 0
}`

type testEnv struct {
	module *Module
	server *httptest.Server
	proto  *protocol.Store
	saves  *saves.Store
	ledger *wallet.Ledger
	roles  *roledata.Service
}

// newTestEnv 起一套临时 SQLite + 内嵌资产 + 合成协议密钥的完整活动栈。
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "activity.db"))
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
	mod, err := New(roles, walletMod.Ledger(), nil, proto, dataver.New(0), log)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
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
	}
	env.seed(t)
	return env
}

// seed 写入角色存档并给钱包充元宝。
func (e *testEnv) seed(t *testing.T) {
	t.Helper()
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(seededRoleDoc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
	if _, err := e.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "seed-yuanbao",
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       wallet.AccountCurrency,
		Amount:         1_000_000,
		Reference:      "test-seed",
	}); err != nil {
		t.Fatalf("seeding yuanbao: %v", err)
	}
}

// call 发一次 FZJH03 加密请求并解出应答。
func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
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
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))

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

// mustData 断言 errcode 为 0 并返回 data 对象。
func mustData(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := number(response["errcode"]); code != 0 {
		t.Fatalf("errcode = %v, response = %v", response["errcode"], response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	if _, ok := data["dataVer"]; !ok {
		t.Fatalf("data has no dataVer: %v", data)
	}
	return data
}

// mustErr 断言业务失败码。
func mustErr(t *testing.T, response map[string]any, want int64) {
	t.Helper()
	if code := number(response["errcode"]); code != want {
		t.Fatalf("errcode = %v, want %d (response = %v)", response["errcode"], want, response)
	}
}

// role 读取当前角色档。
func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role
}

// currency 读角色档币种余额。
func (e *testEnv) currency(t *testing.T, name string) int64 {
	t.Helper()
	return e.role(t).Currency(name)
}

// item 读角色档物品数量。
func (e *testEnv) item(t *testing.T, itemID string) int64 {
	t.Helper()
	return e.role(t).ItemCount(itemID)
}

// yuanbao 读钱包余额。
func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao balance: %v", err)
	}
	return balance
}

// content 暴露内嵌内容供断言。
func (e *testEnv) content() *Content { return e.module.Service().Content() }

// ownedAmount 返回某 itemId 的持有量（货币读角色档币种, 物品读背包）。
func ownedAmount(t *testing.T, env *testEnv, itemID string) int64 {
	t.Helper()
	if itemID == "yxjianghuling1" {
		return env.currency(t, "jianghuling")
	}
	if _, isCurrency := currencyItems[itemID]; isCurrency {
		return env.currency(t, itemID)
	}
	return env.item(t, itemID)
}

// assertOwned 断言某 itemId 至少有一件（货币读角色档币种, 物品读背包）。
func assertOwned(t *testing.T, env *testEnv, itemID string) {
	t.Helper()
	if got := ownedAmount(t, env, itemID); got < 1 {
		t.Fatalf("owned %q = %d, want >= 1", itemID, got)
	}
}
