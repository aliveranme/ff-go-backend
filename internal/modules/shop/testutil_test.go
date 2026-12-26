package shop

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

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-shop"
	testUserID  = int64(42)
	testYuanbao = int64(200_000)
)

// seededRoleDoc 是一份最小的客户端存档: 只带商店会读的货币与空背包。
const seededRoleDoc = `{
	"userid": 42,
	"dataVer": 3,
	"currencyVersion": 2,
	"items": [],
	"ckitems": [{"itemId": "sword1", "count": 2}],
	"_economy": "{\"version\":1,\"warehouse\":{\"shenbing\":{\"ver\":2,\"items\":{\"sword1\":2}}}}",
	"money": 100000,
	"mingbi": 50000,
	"gongxiandian": 50000,
	"reputation": 50000,
	"meiyu": 5000,
	"yinpiao": 500000,
	"donate": 5000,
	"sgbpoint": 1000,
	"renown": 500,
	"gbpoint": 500
}`

type testEnv struct {
	module  *Module
	mux     *http.ServeMux
	proto   *protocol.Store
	server  *httptest.Server
	saves   *saves.Store
	ledger  *wallet.Ledger
	roles   *roledata.Service
	service *Service
	content *Content
	audit   *Store
}

// newTestEnv 起一套临时 SQLite + 内嵌迁移 + 合成协议密钥的完整商店栈。
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "shop.db"))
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
	content, err := loadContent()
	if err != nil {
		t.Fatalf("loadContent() error = %v", err)
	}
	audit := NewStore(db)
	service, err := NewService(roles, economy.NewService(roles, walletMod.Ledger()),
		walletMod.Ledger(), audit, content, log)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	mod := &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}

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
		module:  mod,
		mux:     mux,
		proto:   proto,
		server:  server,
		saves:   savesMod.Store(),
		ledger:  walletMod.Ledger(),
		roles:   roles,
		service: service,
		content: content,
		audit:   audit,
	}
	env.seed(t)
	return env
}

// seed 写入角色存档并给钱包充元宝 (元宝真源是账本)。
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
		Amount:         testYuanbao,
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
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	return data
}

// roleCurrency 读角色档里的某币种余额。
func (e *testEnv) roleCurrency(t *testing.T, currency string) int64 {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role.Currency(currency)
}

// roleItems 返回角色档里某件物品的数量。
func (e *testEnv) roleItems(t *testing.T, itemID string) int64 {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role.ItemCount(itemID)
}

// yuanbao 读钱包余额 (元宝真源)。
func (e *testEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao balance: %v", err)
	}
	return balance
}

// auditRows 返回某请求键的审计条数。
func (e *testEnv) auditRows(t *testing.T, requestKey string) int {
	t.Helper()
	count, err := e.audit.CountRequest(t.Context(), testAccount, testUserID, requestKey)
	if err != nil {
		t.Fatalf("counting audit rows: %v", err)
	}
	return count
}

// itemsOf 把数组应答转成对象列表。
func itemsOf(t *testing.T, value any) []map[string]any {
	t.Helper()
	raw, ok := value.([]any)
	if !ok {
		t.Fatalf("value is %T, want array (%v)", value, value)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			t.Fatalf("entry is %T, want object", entry)
		}
		out = append(out, object)
	}
	return out
}
