package economy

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
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// extraDoc 是物品使用/兑换/背包/仓库/银票用例的初始角色档。
const extraDoc = `{
	"userid": 42,
	"dataVer": 7,
	"currencyVersion": 3,
	"name": "程药发",
	"money": 20000,
	"yinpiao": 0,
	"items": [
		{"itemId": "minditem1", "count": 5, "id": 1},
		{"itemId": "guanfugongwen", "count": 1, "id": 2},
		{"itemId": "chair", "count": 2, "id": 3},
		{"itemId": "homemoney200", "count": 1, "id": 4},
		{"itemId": "byfenshenfu", "count": 2, "id": 5},
		{"itemId": "22jianghureelbox", "count": 2, "id": 6},
		{"itemId": "tianjiling002", "count": 2, "id": 7},
		{"itemId": "herb", "total": 2, "web_id": "1"}
	],
	"storage": {
		"home": [{"itemId": "lamp", "count": 4}]
	}
}`

type extraEnv struct {
	proto  *protocol.Store
	server *httptest.Server
	store  *saves.Store
	ledger *wallet.Ledger
}

func newExtraEnv(t *testing.T) *extraEnv {
	t.Helper()

	db, err := database.Open(filepath.Join(t.TempDir(), "economy-extra.db"))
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
	savesMod := saves.New(db, nil, log)
	walletMod := wallet.New(db)
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
	); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mod := New(roledata.New(savesMod.Store()), walletMod.Ledger(), proto, log)
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &extraEnv{proto: proto, server: server, store: savesMod.Store(), ledger: walletMod.Ledger()}
}

func (e *extraEnv) seed(t *testing.T, doc string) {
	t.Helper()
	if err := e.store.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  []byte(doc),
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func (e *extraEnv) credit(t *testing.T, amount int64) {
	t.Helper()
	if _, err := e.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: fmt.Sprintf("test-credit-%d", amount),
		AccountID:      testAccount,
		RoleID:         "42",
		Currency:       wallet.AccountCurrency,
		Amount:         amount,
		Reference:      "test",
	}); err != nil {
		t.Fatalf("crediting yuanbao: %v", err)
	}
}

func (e *extraEnv) post(t *testing.T, path string, body any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshaling body: %v", err)
	}
	return e.postRaw(t, path, raw)
}

func (e *extraEnv) postRaw(t *testing.T, path string, body []byte) map[string]any {
	t.Helper()
	encrypted, err := e.proto.BusinessBytes(body)
	if err != nil {
		t.Fatalf("encrypting request: %v", err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, e.server.URL+path, bytes.NewReader(encrypted))
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	return e.do(t, req)
}

func (e *extraEnv) get(t *testing.T, path string) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, e.server.URL+path, nil)
	if err != nil {
		t.Fatalf("creating request: %v", err)
	}
	req.Header.Set("uuid", testAccount)
	req.Header.Set("userid", strconv.FormatInt(testUserID, 10))
	return e.do(t, req)
}

func (e *extraEnv) do(t *testing.T, req *http.Request) map[string]any {
	t.Helper()
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("sending request: %v", err)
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
	plain, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		t.Fatalf("decoding response: %v (%s)", err, plain)
	}
	return out
}

// roleDoc 读取当前角色档 (含 _economy/_fist 等私有字段)。
func (e *extraEnv) roleDoc(t *testing.T) map[string]any {
	t.Helper()
	saved, err := e.store.GetRoleSave(t.Context(), testAccount, testUserID)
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

// itemCount 读取角色档某物品的总数量。
func (e *extraEnv) itemCount(t *testing.T, itemID string) int64 {
	t.Helper()
	doc := e.roleDoc(t)
	role := &roledata.Role{Doc: doc}
	return role.ItemCount(itemID)
}

// privateState 解出角色档里的 _economy 状态。
func (e *extraEnv) privateState(t *testing.T) map[string]any {
	t.Helper()
	raw, _ := e.roleDoc(t)["_economy"].(string)
	if raw == "" {
		return map[string]any{}
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatalf("decoding _economy: %v", err)
	}
	return st
}

// currency 读取角色档里的货币余额。
func (e *extraEnv) currency(t *testing.T, name string) int64 {
	t.Helper()
	role := &roledata.Role{Doc: e.roleDoc(t)}
	return role.Currency(name)
}

// objectInt 读取角色档里的整数 (角色档用 UseNumber 解码)。
func objectInt(t *testing.T, object map[string]any, key string) int64 {
	t.Helper()
	value, ok := object[key]
	if !ok {
		t.Fatalf("missing %q in %v", key, object)
	}
	switch typed := value.(type) {
	case json.Number:
		number, err := typed.Int64()
		if err != nil {
			t.Fatalf("%q is not an integer: %v", key, typed)
		}
		return number
	case float64:
		return int64(typed)
	default:
		t.Fatalf("%q is %T, want number", key, value)
		return 0
	}
}

func (e *extraEnv) yuanbao(t *testing.T) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, "42", wallet.AccountCurrency)
	if err != nil {
		t.Fatalf("reading yuanbao: %v", err)
	}
	return balance
}

func dataArray(t *testing.T, response map[string]any) []any {
	t.Helper()
	rows, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array (response: %v)", response["data"], response)
	}
	return rows
}

func rowObject(t *testing.T, rows []any, index int) map[string]any {
	t.Helper()
	if index >= len(rows) {
		t.Fatalf("row %d missing (rows: %v)", index, rows)
	}
	row, ok := rows[index].(map[string]any)
	if !ok {
		t.Fatalf("row %d is %T, want object", index, rows[index])
	}
	return row
}

func mustOK(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := numberAt(t, response, "errcode"); code != 0 {
		t.Fatalf("errcode = %d, want 0 (response: %v)", code, response)
	}
	return response
}

func mustErr(t *testing.T, response map[string]any, want int64) {
	t.Helper()
	if code := numberAt(t, response, "errcode"); code != want {
		t.Fatalf("errcode = %d, want %d (response: %v)", code, want, response)
	}
}

// ---------------------------------------------------------------------------
// useItem
// ---------------------------------------------------------------------------

func TestUseItemEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)

	first := mustOK(t, env.post(t, pathUseItem, map[string]any{
		"dataVer": 7, "codeVer": 1, "itemId": "minditem1",
	}))
	data := dataObject(t, first)
	if got := numberAt(t, data, "count"); got != 4 {
		t.Fatalf("count after use = %d, want 4", got)
	}
	if data["itemId"] != "minditem1" {
		t.Fatalf("itemId = %v", data["itemId"])
	}
	if got := numberAt(t, data, "dataVer"); got != 8 {
		t.Fatalf("dataVer = %d, want 8 (mutation must bump)", got)
	}

	// 心神效果写进 _fist.xsCurr (与拳脚模块同一字段)。
	raw, _ := env.roleDoc(t)["_fist"].(string)
	var fist map[string]any
	if err := json.Unmarshal([]byte(raw), &fist); err != nil {
		t.Fatalf("decoding _fist: %v (%q)", err, raw)
	}
	if numberAt(t, fist, "xsCurr") != 50 {
		t.Fatalf("xsCurr = %v, want 50", fist["xsCurr"])
	}

	second := mustOK(t, env.post(t, pathUseItem, map[string]any{
		"dataVer": 8, "codeVer": 1, "itemId": "minditem1", "count": 2,
	}))
	data = dataObject(t, second)
	if numberAt(t, data, "count") != 2 {
		t.Fatalf("count after use x2 = %v, want 2", data["count"])
	}
	raw, _ = env.roleDoc(t)["_fist"].(string)
	fist = map[string]any{}
	if err := json.Unmarshal([]byte(raw), &fist); err != nil {
		t.Fatalf("decoding _fist: %v", err)
	}
	if numberAt(t, fist, "xsCurr") != 150 {
		t.Fatalf("xsCurr after x2 = %v, want 150", fist["xsCurr"])
	}

	// 数量不足: 失败且不改档。
	mustErr(t, env.post(t, pathUseItem, map[string]any{
		"dataVer": 9, "codeVer": 1, "itemId": "minditem1", "count": 3,
	}), 1)
	if got := env.itemCount(t, "minditem1"); got != 2 {
		t.Fatalf("minditem1 after rejected use = %d, want 2", got)
	}

	// 没有登记效果的物品不伪造成功。
	mustErr(t, env.post(t, pathUseItem, map[string]any{
		"dataVer": 9, "codeVer": 1, "itemId": "not_configured",
	}), 1)
	// 数量越界。
	mustErr(t, env.post(t, pathUseItem, map[string]any{
		"dataVer": 9, "codeVer": 1, "itemId": "minditem1", "count": 0,
	}), 1)
	// 官方先校验 dataVer / codeVer。
	missingDataVer := env.post(t, pathUseItem, map[string]any{"codeVer": 1, "itemId": "minditem1"})
	mustErr(t, missingDataVer, 1)
	if missingDataVer["errmsg"] != "存档版本为空。" {
		t.Fatalf("missing dataVer errmsg = %v", missingDataVer["errmsg"])
	}
	missingCodeVer := env.post(t, pathUseItem, map[string]any{"dataVer": 9, "itemId": "minditem1"})
	mustErr(t, missingCodeVer, 2)
	if missingCodeVer["errmsg"] != "功能版本为空。" {
		t.Fatalf("missing codeVer errmsg = %v", missingCodeVer["errmsg"])
	}
}

// ---------------------------------------------------------------------------
// use_shop_goods
// ---------------------------------------------------------------------------

func TestUseShopGoodsEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)

	response := mustOK(t, env.get(t, pathUseShopGoodsPrefix+"guanfugongwen"))
	data := dataObject(t, response)
	if numberAt(t, data, "count") != 0 {
		t.Fatalf("count = %v, want 0", data["count"])
	}
	if numberAt(t, data, "dataVer") != 8 {
		t.Fatalf("dataVer = %v, want 8", data["dataVer"])
	}
	doc := env.roleDoc(t)
	if doc["name"] != "无名氏" {
		t.Fatalf("name = %v, want 无名氏", doc["name"])
	}
	if got := env.itemCount(t, "guanfugongwen"); got != 0 {
		t.Fatalf("guanfugongwen = %d, want 0", got)
	}

	// 未知商品按官方 illegal action 失败。
	mustErr(t, env.get(t, pathUseShopGoodsPrefix+"yuhuiling"), 1)
	// 畸形路径 id (编码空格) 也失败, 不能当成空 itemId 成功。
	mustErr(t, env.get(t, pathUseShopGoodsPrefix+"%20"), 1)
	// 已用完的改名卡: 不能凭空再用一次。
	mustErr(t, env.get(t, pathUseShopGoodsPrefix+"guanfugongwen"), 1)
}

// pathUseShopGoodsPrefix 是 use_shop_goods 路径前缀, 便于拼测试 URL。
const pathUseShopGoodsPrefix = "/api/v5/use_shop_goods/"

// ---------------------------------------------------------------------------
// check_goods_valid
// ---------------------------------------------------------------------------

func TestCheckGoodsValidEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	seedDoc := strings.Replace(extraDoc, `"storage"`, `"_shop": {"privilege": {"byfenshenfu_expired_time": 4102444800, "yuhuiling_expired_time": 1}}, "storage"`, 1)
	env.seed(t, seedDoc)

	response := mustOK(t, env.post(t, pathCheckGoodsValid, map[string]any{
		"itemIds": []any{"byfenshenfu", "yuhuiling"},
	}))
	rows := dataArray(t, response)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	first := rowObject(t, rows, 0)
	if first["itemId"] != "byfenshenfu" || numberAt(t, first, "number") != 1 {
		t.Fatalf("first row = %v, want byfenshenfu/1 (active buff)", first)
	}
	second := rowObject(t, rows, 1)
	if second["itemId"] != "yuhuiling" || numberAt(t, second, "number") != 0 {
		t.Fatalf("second row = %v, want yuhuiling/0", second)
	}

	// 对象形态同样接受。
	response = mustOK(t, env.post(t, pathCheckGoodsValid, map[string]any{
		"itemIds": []any{map[string]any{"id": "byfenshenfu"}},
	}))
	if rows := dataArray(t, response); len(rows) != 1 {
		t.Fatalf("object form rows = %d, want 1", len(rows))
	}

	// 只读: dataVer 与物品数不变。
	doc := env.roleDoc(t)
	if objectInt(t, doc, "dataVer") != 7 {
		t.Fatalf("dataVer = %v, want 7 (check must not mutate)", doc["dataVer"])
	}
	if got := env.itemCount(t, "byfenshenfu"); got != 2 {
		t.Fatalf("byfenshenfu = %d, want 2", got)
	}

	// 未登记/缺失参数按官方 invalid param (errcode -1)。
	mustErr(t, env.post(t, pathCheckGoodsValid, map[string]any{
		"itemIds": []any{"minditem1"},
	}), -1)
	mustErr(t, env.post(t, pathCheckGoodsValid, map[string]any{}), -1)
	mustErr(t, env.post(t, pathCheckGoodsValid, map[string]any{"itemIds": "byfenshenfu"}), -1)
}

// ---------------------------------------------------------------------------
// get_server_resource_count
// ---------------------------------------------------------------------------

func TestServerResourceCountEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)
	env.credit(t, 500)

	response := mustOK(t, env.post(t, pathServerResourceCount, map[string]any{
		"itemList": []any{
			map[string]any{"id": "minditem1", "type": 4},
			map[string]any{"id": "yinpiao", "type": 10},
			map[string]any{"id": "not_a_resource", "type": 4},
			map[string]any{"id": "yuanbao", "type": 5},
			map[string]any{"id": "money", "type": 10},
		},
	}))
	data := dataObject(t, response)
	rows, ok := data["countData"].([]any)
	if !ok {
		t.Fatalf("countData is %T, want array", data["countData"])
	}
	if len(rows) != 5 {
		t.Fatalf("countData rows = %d, want one per requested id", len(rows))
	}
	want := []struct {
		id    string
		kind  float64
		count int64
	}{
		{"minditem1", 4, 5},      // 物品
		{"yinpiao", 10, 0},       // 角色货币
		{"not_a_resource", 4, 0}, // 缺失行也必须回, 客户端缺行会报错
		{"yuanbao", 5, 500},      // 账号钱包
		{"money", 10, 20000},     // 角色货币
	}
	for i, expected := range want {
		row := rowObject(t, rows, i)
		if row["id"] != expected.id {
			t.Fatalf("row %d id = %v, want %s", i, row["id"], expected.id)
		}
		if numberAt(t, row, "type") != int64(expected.kind) {
			t.Fatalf("row %d type = %v, want %v", i, row["type"], expected.kind)
		}
		if got := numberAt(t, row, "count"); got != expected.count {
			t.Fatalf("row %d count = %d, want %d", i, got, expected.count)
		}
	}

	mustErr(t, env.post(t, pathServerResourceCount, map[string]any{"itemList": "bad"}), 1)
}

// ---------------------------------------------------------------------------
// special_item_exchange
// ---------------------------------------------------------------------------

func TestSpecialItemExchangeEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)

	response := mustOK(t, env.post(t, pathSpecialItemExchange, map[string]any{
		"exchangeItems": []any{map[string]any{"id": "tianjiling002", "num": 1}},
		"targetItems":   []any{map[string]any{"id": "22jianghureelbox", "num": 1}},
	}))
	data := dataObject(t, response)
	rows, ok := data["targetItems"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("targetItems = %v", data["targetItems"])
	}
	row := rowObject(t, rows, 0)
	if row["id"] != "22jianghureelbox" || numberAt(t, row, "num") != 1 {
		t.Fatalf("target row = %v", row)
	}
	if got := env.itemCount(t, "tianjiling002"); got != 1 {
		t.Fatalf("tianjiling002 = %d, want 1", got)
	}
	if got := env.itemCount(t, "22jianghureelbox"); got != 3 {
		t.Fatalf("22jianghureelbox = %d, want 3", got)
	}
	if numberAt(t, data, "dataVer") != 8 {
		t.Fatalf("dataVer = %v, want 8", data["dataVer"])
	}

	// 材料不足: 整单拒绝, 仓库里的东西不动。
	mustErr(t, env.post(t, pathSpecialItemExchange, map[string]any{
		"exchangeItems": []any{map[string]any{"id": "tianjiling001", "num": 1}},
		"targetItems":   []any{map[string]any{"id": "22quanreelbox", "num": 1}},
	}), 1)
	if got := env.itemCount(t, "tianjiling002"); got != 1 {
		t.Fatalf("tianjiling002 after rejected exchange = %d, want 1", got)
	}
	// 不在客户端配方表里的兑换: 官方「非法」, 不凭空造物品。
	mustErr(t, env.post(t, pathSpecialItemExchange, map[string]any{
		"exchangeItems": []any{map[string]any{"id": "herb", "num": 1}},
		"targetItems":   []any{map[string]any{"id": "newreel", "num": 1}},
	}), 1)
	if got := env.itemCount(t, "newreel"); got != 0 {
		t.Fatalf("newreel = %d, want 0 after rejected exchange", got)
	}
	// 数量超过上限。
	mustErr(t, env.post(t, pathSpecialItemExchange, map[string]any{
		"exchangeItems": []any{map[string]any{"id": "tianjiling002", "num": 1}},
		"targetItems":   []any{map[string]any{"id": "22jianghureelbox", "num": maxExchangeNum + 1}},
	}), 1)
	// 同一件物品同时出现在两侧。
	mustErr(t, env.post(t, pathSpecialItemExchange, map[string]any{
		"exchangeItems": []any{map[string]any{"id": "herb", "num": 1}},
		"targetItems":   []any{map[string]any{"id": "herb", "num": 1}},
	}), 1)
	// 空清单 = 空动作, 官方/Python 都回成功。
	empty := mustOK(t, env.post(t, pathSpecialItemExchange, map[string]any{}))
	targets, ok := dataObject(t, empty)["targetItems"].([]any)
	if !ok || len(targets) != 0 {
		t.Fatalf("empty exchange targetItems = %v", dataObject(t, empty)["targetItems"])
	}
	// 成对数组写法也接受, 配方相同。
	batch := mustOK(t, env.post(t, pathSpecialItemExchange, map[string]any{
		"exchangeItems": []any{[]any{"tianjiling002", 1}},
		"targetItems":   []any{[]any{"22menpaireelbox", 1}},
	}))
	if rows := dataObject(t, batch)["targetItems"].([]any); len(rows) != 1 {
		t.Fatalf("pair form targetItems = %v", rows)
	}
	if got := env.itemCount(t, "tianjiling002"); got != 0 {
		t.Fatalf("tianjiling002 after pair exchange = %d, want 0", got)
	}
	if got := env.itemCount(t, "22menpaireelbox"); got != 1 {
		t.Fatalf("22menpaireelbox = %d, want 1", got)
	}
}

// ---------------------------------------------------------------------------
// consume_special_props
// ---------------------------------------------------------------------------

func TestConsumeSpecialPropsEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)

	response := mustOK(t, env.post(t, pathConsumeSpecialProps, map[string]any{
		"itemId": "22jianghureelbox", "number": 1, "currencyVersion": 3,
	}))
	data := dataObject(t, response)
	rows, ok := data["rewards"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("rewards = %v", data["rewards"])
	}
	reward := rowObject(t, rows, 0)
	if reward["id"] != "skillUpItem05" || numberAt(t, reward, "num") != 1 {
		t.Fatalf("reward = %v, want skillUpItem05 x1", reward)
	}
	if numberAt(t, data, "count") != 1 {
		t.Fatalf("count = %v, want 1 reel left", data["count"])
	}
	if numberAt(t, data, "currencyVersion") != 4 {
		t.Fatalf("currencyVersion = %v, want 4", data["currencyVersion"])
	}
	if numberAt(t, data, "dataVer") != 8 {
		t.Fatalf("dataVer = %v, want 8", data["dataVer"])
	}
	if got := env.itemCount(t, "skillUpItem05"); got != 1 {
		t.Fatalf("skillUpItem05 = %d, want 1", got)
	}

	// 只剩 1 个却要开 2 个: 失败且不扣不发。
	mustErr(t, env.post(t, pathConsumeSpecialProps, map[string]any{
		"itemId": "22jianghureelbox", "number": 2,
	}), 1)
	if got := env.itemCount(t, "22jianghureelbox"); got != 1 {
		t.Fatalf("reel after rejected consume = %d, want 1", got)
	}
	if got := env.itemCount(t, "skillUpItem05"); got != 1 {
		t.Fatalf("skillUpItem05 after rejected consume = %d, want 1", got)
	}
	// 未登记礼盒不伪造奖励。
	mustErr(t, env.post(t, pathConsumeSpecialProps, map[string]any{
		"itemId": "not_a_reel", "number": 1,
	}), 1)
	// number 缺省/0 按 1 处理 (客户端固定传 1)。
	last := mustOK(t, env.post(t, pathConsumeSpecialProps, map[string]any{
		"itemId": "22jianghureelbox", "number": 0,
	}))
	if numberAt(t, dataObject(t, last), "count") != 0 {
		t.Fatalf("count after default consume = %v, want 0", dataObject(t, last)["count"])
	}
}

// ---------------------------------------------------------------------------
// upgrade_user_bag
// ---------------------------------------------------------------------------

func TestUpgradeUserBagEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)
	env.credit(t, 20000)

	response := mustOK(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 1, "level": 1001}))
	data := dataObject(t, response)
	if numberAt(t, data, "count") != 12000 || numberAt(t, data, "currency") != 1 ||
		numberAt(t, data, "level") != 1001 || numberAt(t, data, "bagcount") != 35 ||
		numberAt(t, data, "type") != 1 {
		t.Fatalf("bag upgrade data = %v", data)
	}
	if numberAt(t, data, "dataVer") != 8 {
		t.Fatalf("dataVer = %v, want 8", data["dataVer"])
	}
	doc := env.roleDoc(t)
	if objectInt(t, doc, "money") != 8000 {
		t.Fatalf("money = %v, want 8000", doc["money"])
	}
	st := env.privateState(t)
	if numberAt(t, st, "bagLevel") != 1001 {
		t.Fatalf("bagLevel = %v, want 1001", st["bagLevel"])
	}

	// 请求不高于当前档位: 只回信息, 不重复收费。
	same := mustOK(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 1, "level": 1001}))
	if numberAt(t, dataObject(t, same), "level") != 1001 {
		t.Fatalf("same-level data = %v", same)
	}
	if objectInt(t, env.roleDoc(t), "money") != 8000 {
		t.Fatalf("money after same-level = %v, want 8000", env.roleDoc(t)["money"])
	}

	// 碎银不足。
	mustErr(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 1, "level": 1002}), 1)
	if objectInt(t, env.roleDoc(t), "money") != 8000 {
		t.Fatalf("money after failed upgrade = %v", env.roleDoc(t)["money"])
	}
	// 档位不存在。
	mustErr(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 1, "level": 9999}), 1)

	// 仓库升级: 6000 碎银 (客户端表 currency=1), 余额 8000 足够。
	warehouse := mustOK(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 2, "level": 1001}))
	if numberAt(t, dataObject(t, warehouse), "bagcount") != 35 ||
		numberAt(t, dataObject(t, warehouse), "currency") != 1 {
		t.Fatalf("warehouse upgrade = %v", warehouse)
	}
	if got := objectInt(t, env.roleDoc(t), "money"); got != 2000 {
		t.Fatalf("money after warehouse upgrade = %d, want 2000", got)
	}
	if got := env.yuanbao(t); got != 20000 {
		t.Fatalf("yuanbao after warehouse upgrade = %d, want 20000", got)
	}
	// 神兵两档用各自表与元宝计价。
	carry := mustOK(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 3, "level": 2}))
	if numberAt(t, dataObject(t, carry), "bagcount") != 2 {
		t.Fatalf("carry upgrade = %v", carry)
	}
	hold := mustOK(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 5, "level": 2}))
	if numberAt(t, dataObject(t, hold), "bagcount") != 11 {
		t.Fatalf("hold upgrade = %v", hold)
	}
	if got := env.yuanbao(t); got != 20000-800-400 {
		t.Fatalf("yuanbao after shenbing upgrades = %d, want %d", got, 20000-800-400)
	}
	// 悬兵洞 (type 4) 只有 1 档 (bagcount=1000, 不扣费)。
	xbd := mustOK(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 4, "level": 1}))
	if d := dataObject(t, xbd); numberAt(t, d, "bagcount") != 1000 ||
		numberAt(t, d, "count") != 0 || numberAt(t, d, "currency") != 0 ||
		numberAt(t, d, "type") != 4 || numberAt(t, d, "level") != 1 {
		t.Fatalf("xuanbingdong upgrade = %v", xbd)
	}
	mustErr(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 4, "level": 2}), 1)
	if got := objectInt(t, env.roleDoc(t), "money"); got != 2000 {
		t.Fatalf("money after xuanbingdong = %d, want 2000", got)
	}
	if got := env.yuanbao(t); got != 20000-800-400 {
		t.Fatalf("yuanbao after xuanbingdong = %d, want %d", got, 20000-800-400)
	}
	// 未登记的 type 官方直接回参数错误，不能回落成仓库升级。
	mustErr(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 9, "level": 1001}), 1)
	mustErr(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 0, "level": 1001}), 1)
	if got := objectInt(t, env.roleDoc(t), "money"); got != 2000 {
		t.Fatalf("money after invalid type = %d, want 2000", got)
	}
}

// ---------------------------------------------------------------------------
// 仓库
// ---------------------------------------------------------------------------

func TestWarehouseFlowEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)

	put := mustOK(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "total": 1,
		"onlyid": "chair-9", "nonce": "n1", "ver": 1,
	}))
	data := dataObject(t, put)
	if numberAt(t, data, "ver") != 2 || numberAt(t, data, "total") != 1 || data["itemId"] != "chair" {
		t.Fatalf("put data = %v", data)
	}
	numberAt(t, data, "update_time")
	if numberAt(t, data, "dataVer") != 8 {
		t.Fatalf("put dataVer = %v, want 8", data["dataVer"])
	}
	if got := env.itemCount(t, "chair"); got != 1 {
		t.Fatalf("chair after put = %d, want 1", got)
	}

	// 同 onlyid+nonce+ver 的重发: 幂等回放, 不重复扣背包/入库。
	replay := mustOK(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "total": 1,
		"onlyid": "chair-9", "nonce": "n1", "ver": 1,
	}))
	replayData := dataObject(t, replay)
	if replayData["duplicate"] != true || numberAt(t, replayData, "ver") != 2 {
		t.Fatalf("replay data = %v", replayData)
	}
	if numberAt(t, replayData, "dataVer") != 8 {
		t.Fatalf("replay dataVer = %v, want 8 (no mutation)", replayData["dataVer"])
	}
	if got := env.itemCount(t, "chair"); got != 1 {
		t.Fatalf("chair after replay = %d, want 1", got)
	}

	// 旧 ver: 冲突, 不改档。
	mustErr(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "total": 1, "ver": 1,
	}), 1)
	// 物品不足。
	mustErr(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "total": 5, "ver": 2,
	}), 1)
	// 未知仓库/负版本。
	mustErr(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "vault", "itemId": "chair", "total": 1, "ver": 2,
	}), 1)
	mustErr(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "total": 1, "ver": -1,
	}), 1)

	// 藏衣阁: 同种衣服只能收藏一件; 冲突按官方 200 + errcode -1 + data.ver。
	cang := mustOK(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "cangyige", "itemId": "chair", "total": 1,
		"onlyid": "chair-10", "nonce": "c1", "ver": 1,
	}))
	if numberAt(t, dataObject(t, cang), "ver") != 2 {
		t.Fatalf("cangyige put = %v", cang)
	}
	mustErr(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "cangyige", "itemId": "chair", "total": 1,
		"onlyid": "chair-11", "nonce": "c2", "ver": 2,
	}), 1)
	conflict := env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "cangyige", "itemId": "chair", "total": 1, "ver": 1,
	})
	mustErr(t, conflict, -1)
	if numberAt(t, dataObject(t, conflict), "ver") != 2 {
		t.Fatalf("cangyige conflict data = %v", conflict)
	}

	// 出库: 回到角色物品账, 版本前进。
	take := mustOK(t, env.post(t, pathOutgoingCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "count": 1, "ver": 2,
	}))
	takeData := dataObject(t, take)
	if numberAt(t, takeData, "ver") != 3 || numberAt(t, takeData, "total") != 1 || takeData["itemId"] != "chair" {
		t.Fatalf("take data = %v", takeData)
	}
	if got := env.itemCount(t, "chair"); got != 1 {
		// 初始 2 件: 入库 1 剩 1, 出库 1 回到 2? 入库再出库后应为 1+1=2。
		t.Fatalf("chair after take = %d, want 2", got)
	}
	// 旧 ver 的重放: 不会重复出库。
	mustErr(t, env.post(t, pathOutgoingCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "count": 1, "ver": 2,
	}), 1)
	// 仓库里没有这么多。
	mustErr(t, env.post(t, pathOutgoingCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "count": 5, "ver": 3,
	}), 1)

	// 清空仓库: 版本前进, 内容清空。
	clear := mustOK(t, env.post(t, pathDelCkitems, map[string]any{"ckname": "shenbing"}))
	clearData := dataObject(t, clear)
	if numberAt(t, clearData, "ver") != 4 || clearData["ckname"] != "shenbing" {
		t.Fatalf("clear data = %v", clearData)
	}
	mustErr(t, env.post(t, pathOutgoingCkitems, map[string]any{
		"ckname": "shenbing", "itemId": "chair", "count": 1, "ver": 4,
	}), 1)
	mustErr(t, env.post(t, pathDelCkitems, map[string]any{"ckname": "vault"}), 1)
}

// TestWarehouseCapacityEncrypted 验证仓库格数上限 (默认仓库 1000 档 = 30 格)。
func TestWarehouseCapacityEncrypted(t *testing.T) {
	var items []string
	for i := 0; i < 31; i++ {
		items = append(items, fmt.Sprintf(`{"itemId":"cap%02d","count":1,"id":%d}`, i, 100+i))
	}
	doc := fmt.Sprintf(`{"userid":42,"dataVer":7,"currencyVersion":3,"items":[%s]}`, joinStrings(items, ","))
	env := newExtraEnv(t)
	env.seed(t, doc)

	ver := int64(1)
	for i := 0; i < 30; i++ {
		response := env.post(t, pathBeputCkitems, map[string]any{
			"ckname": "cangku", "itemId": fmt.Sprintf("cap%02d", i), "total": 1, "ver": ver,
		})
		mustOK(t, response)
		ver = numberAt(t, dataObject(t, response), "ver")
	}
	// 第 31 格: 仓库已满。
	mustErr(t, env.post(t, pathBeputCkitems, map[string]any{
		"ckname": "cangku", "itemId": "cap30", "total": 1, "ver": ver,
	}), 1)
	if got := env.itemCount(t, "cap30"); got != 1 {
		t.Fatalf("cap30 after full warehouse = %d, want 1", got)
	}
}

func joinStrings(values []string, sep string) string {
	out := ""
	for i, value := range values {
		if i > 0 {
			out += sep
		}
		out += value
	}
	return out
}

// ---------------------------------------------------------------------------
// exchange_yinpiao
// ---------------------------------------------------------------------------

func TestExchangeYinpiaoEncrypted(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)
	env.credit(t, 1000)

	response := mustOK(t, env.post(t, pathExchangeYinpiao, map[string]any{"number": 5, "type": "yuanbao"}))
	data := dataObject(t, response)
	if numberAt(t, data, "get_yinpiao") != 50 || numberAt(t, data, "next_yuanbao") != CurrencyCostYB ||
		numberAt(t, data, "costYb") != 5 {
		t.Fatalf("yuanbao exchange data = %v", data)
	}
	if got := env.yuanbao(t); got != 995 {
		t.Fatalf("yuanbao = %d, want 995", got)
	}
	if got := env.currency(t, "yinpiao"); got != 50 {
		t.Fatalf("yinpiao = %d, want 50", got)
	}

	// 同 nonce 重放: 不重复扣元宝/发银票。
	body := map[string]any{"number": 5, "type": "yuanbao", "nonce": "ex-1"}
	first := mustOK(t, env.post(t, pathExchangeYinpiao, body))
	second := mustOK(t, env.post(t, pathExchangeYinpiao, body))
	if numberAt(t, dataObject(t, first), "get_yinpiao") != 50 ||
		numberAt(t, dataObject(t, second), "get_yinpiao") != 50 {
		t.Fatalf("nonce exchange responses = %v / %v", first, second)
	}
	if got := env.yuanbao(t); got != 990 {
		t.Fatalf("yuanbao after replay = %d, want 990", got)
	}
	if got := env.currency(t, "yinpiao"); got != 100 {
		t.Fatalf("yinpiao after replay = %d, want 100", got)
	}

	// 超出余额/单次上限。
	mustErr(t, env.post(t, pathExchangeYinpiao, map[string]any{"number": 1000000, "type": "yuanbao"}), 1)
	if got := env.yuanbao(t); got != 990 {
		t.Fatalf("yuanbao after rejected exchange = %d, want 990", got)
	}
	// number<=0 使用弹窗默认 50 银票 (=5 元宝)。
	def := mustOK(t, env.post(t, pathExchangeYinpiao, map[string]any{"number": 0, "type": "gold"}))
	if numberAt(t, dataObject(t, def), "get_yinpiao") != 50 {
		t.Fatalf("default exchange data = %v", def)
	}

	// 票据兑换: 消耗票据, 重放失败 (不能白送银票)。
	cheque := mustOK(t, env.post(t, pathExchangeYinpiao, map[string]any{"number": 0, "type": "homemoney200"}))
	chequeData := dataObject(t, cheque)
	if numberAt(t, chequeData, "get_yinpiao") != 200 {
		t.Fatalf("cheque exchange data = %v", chequeData)
	}
	if _, ok := chequeData["costYb"]; ok {
		t.Fatalf("cheque response should not include costYb: %v", chequeData)
	}
	if got := env.itemCount(t, "homemoney200"); got != 0 {
		t.Fatalf("homemoney200 = %d, want 0", got)
	}
	if got := env.currency(t, "yinpiao"); got != 50+50+50+200 {
		t.Fatalf("yinpiao after cheque = %d, want 350", got)
	}
	mustErr(t, env.post(t, pathExchangeYinpiao, map[string]any{"number": 0, "type": "homemoney200"}), 1)
	// 索引指向未持有的票据同样失败。
	mustErr(t, env.post(t, pathExchangeYinpiao, map[string]any{"number": 1, "type": ""}), 1)
}

func TestGuajiRewardShimenBuffAndDailyCap(t *testing.T) {
	env := newExtraEnv(t)
	day := time.Now().Add(-5 * time.Hour).Format("20060102")
	seedDoc := fmt.Sprintf(`{"userid":42,"dataVer":7,"currencyVersion":1,"_shop":{"privilege":{"shimenbuff1_expired_time":4102444800},"devote":{"day":%q,"today":3990}}}`, day)
	env.seed(t, seedDoc)

	response := mustOK(t, env.post(t, pathAddCurrencyNumber, map[string]any{
		"currency": map[string]any{"prestige": 10, "gongxiandian": 20},
		"addType":  "guajiTask",
	}))
	data := dataObject(t, response)
	currency := data["currency"].(map[string]any)
	prestige := currency["prestige"].(map[string]any)
	if numberAt(t, prestige, "value") != 11 {
		t.Fatalf("prestige with shimenbuff1 = %v, want 11 (10 + 10%%)", prestige)
	}
	buff := data["buff"].(map[string]any)
	if numberAt(t, buff, "shimenbuff1") != 1 {
		t.Fatalf("shimenbuff1 bonus = %v, want 1", buff)
	}
	devote := currency["gongxiandian"].(map[string]any)
	if numberAt(t, devote, "value") != 10 || numberAt(t, data, "today_point") != 4000 {
		t.Fatalf("gongxiandian cap not applied: entry=%v today=%v", devote, data["today_point"])
	}
}

func TestGuajiRewardRecordIDIdempotent(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)
	body := map[string]any{
		"currency": map[string]any{"prestige": 10, "yinpiao": 100},
		"addType":  "guajiTask",
		"params":   map[string]any{"record_id": "guaji-r1"},
	}
	first := mustOK(t, env.post(t, pathAddCurrencyNumber, body))
	firstData := dataObject(t, first)
	if got := numberAt(t, objectIntObj(firstData, "currency", "prestige"), "value"); got != 10 {
		t.Fatalf("first prestige = %v, want 10", got)
	}
	beforePrestige := objectInt(t, env.roleDoc(t), "prestige")
	if beforePrestige != 10 {
		t.Fatalf("prestige after first = %d, want 10", beforePrestige)
	}
	second := mustOK(t, env.post(t, pathAddCurrencyNumber, body))
	secondData := dataObject(t, second)
	if got := numberAt(t, objectIntObj(secondData, "currency", "prestige"), "value"); got != 10 {
		t.Fatalf("replay prestige = %v, want 10", got)
	}
	if got := objectInt(t, env.roleDoc(t), "prestige"); got != beforePrestige {
		t.Fatalf("prestige after replay = %d, want %d (no double grant)", got, beforePrestige)
	}
	// 新 record_id 正常累加。
	next := map[string]any{
		"currency": map[string]any{"prestige": 5},
		"addType":  "guajiTask",
		"params":   map[string]any{"record_id": "guaji-r2"},
	}
	mustOK(t, env.post(t, pathAddCurrencyNumber, next))
	if got := objectInt(t, env.roleDoc(t), "prestige"); got != beforePrestige+5 {
		t.Fatalf("prestige after new record = %d, want %d", got, beforePrestige+5)
	}
}

func objectIntObj(value map[string]any, parent, child string) map[string]any {
	container, _ := value[parent].(map[string]any)
	item, _ := container[child].(map[string]any)
	return item
}

// G0-110: 背包扩容必须逐档升级, 不能只付最高档费用跳到高格数。
func TestBagUpgradeRejectsSkippingLevels(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)
	env.credit(t, 20000)

	mustErr(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 1, "level": 1094}), 1)
	if got := objectInt(t, env.roleDoc(t), "money"); got != 20000 {
		t.Fatalf("money after skipped upgrade = %d, want 20000", got)
	}
	if st := env.privateState(t); st["bagLevel"] != nil {
		t.Fatalf("bagLevel after skipped upgrade = %v", st["bagLevel"])
	}

	next := mustOK(t, env.post(t, pathUpgradeUserBag, map[string]any{"type": 1, "level": 1001}))
	if numberAt(t, dataObject(t, next), "level") != 1001 {
		t.Fatalf("sequential upgrade = %v", next)
	}
	if got := objectInt(t, env.roleDoc(t), "money"); got != 8000 {
		t.Fatalf("money after level 1001 = %d, want 8000", got)
	}
}

// G4-94/G7-473: 服务层角色档写入失败时钱包扣款必须随事务回滚。
func TestCurrencyMutationRollsBackWalletOnRoleFailure(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, `{"userid":42,"dataVer":7,"currencyVersion":3,"money":0,"mingbi":"not-a-number"}`)
	env.credit(t, 1000)

	svc := NewService(roledata.New(env.store), env.ledger)
	_, err := svc.UpdateCurrencies(t.Context(), testAccount, testUserID, "add", []CurrencyDelta{
		{Currency: "yuanbao", Amount: 10},
		{Currency: "mingbi", Amount: 5},
	}, "")
	if err == nil {
		t.Fatalf("corrupt mingbi update unexpectedly succeeded")
	}
	if got := env.yuanbao(t); got != 1000 {
		t.Fatalf("yuanbao after rolled-back update = %d, want 1000", got)
	}
	if got := env.currency(t, "yuanbao"); got != 0 {
		t.Fatalf("role yuanbao mirror after rollback = %d, want 0", got)
	}
	if got := env.roleDoc(t)["yuanbao"]; got != nil {
		t.Fatalf("role yuanbao field after rollback = %v, want absent", got)
	}
}

// G7-389: update_currency_by_type 复刻官方币种白名单与银票 addType/上限校验。
func TestUpdateCurrencyWhitelist(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)

	mustErr(t, env.post(t, pathUpdateCurrency, map[string]any{
		"action": "add", "currency": map[string]any{"zongheng": 1},
	}), 1)
	mustErr(t, env.post(t, pathUpdateCurrency, map[string]any{
		"action": "add", "currency": map[string]any{"prestige": 1},
	}), 1)
	// 银票入账必须有官方认可的 addType。
	mustErr(t, env.post(t, pathUpdateCurrency, map[string]any{
		"action": "add", "currency": map[string]any{"yinpiao": 50},
	}), 1)
	mustErr(t, env.post(t, pathUpdateCurrency, map[string]any{
		"action": "add", "addType": "task16", "currency": map[string]any{"yinpiao": 201},
	}), 1)
	mustErr(t, env.post(t, pathUpdateCurrency, map[string]any{
		"action": "add", "addType": "actask01", "currency": map[string]any{"yinpiao": 51},
	}), 1)
	ok := mustOK(t, env.post(t, pathUpdateCurrency, map[string]any{
		"action": "add", "addType": "task16", "currency": map[string]any{"yinpiao": 50},
	}))
	if got := numberAt(t, dataObject(t, ok)["currency"].(map[string]any), "yinpiao"); got != 50 {
		t.Fatalf("yinpiao after allowed add = %d, want 50", got)
	}
}

// G3-88: 客户端 addItemCount 传货币键必须被拒绝, 且不能改动钱包/角色档;
// 服务端可信发奖仍可通过 economy.AddItem 写货币账。
func TestAddItemCountRejectsCurrencyKeys(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, `{"userid":42,"dataVer":7,"currencyVersion":3,"money":0,"items":[]}`)
	env.credit(t, 1000)

	for _, itemID := range []string{"amartial", "yuanbao", "skillUpItem01"} {
		response := env.post(t, pathAddItemCount, map[string]any{
			"dataVer": 7, "codeVer": 1, "itemId": itemID, "count": 45,
		})
		if code := numberAt(t, response, "errcode"); code != 1 {
			t.Fatalf("addItemCount %s errcode = %d, want 1 (%v)", itemID, code, response)
		}
	}
	if got := env.yuanbao(t); got != 1000 {
		t.Fatalf("yuanbao after rejected add = %d, want 1000", got)
	}
	if got := env.currency(t, "yuanbao"); got != 0 {
		t.Fatalf("role yuanbao after rejected add = %d, want 0", got)
	}
	if got := env.currency(t, "amartial"); got != 0 {
		t.Fatalf("amartial after rejected add = %d, want 0", got)
	}
	if got := env.itemCount(t, "amartial"); got != 0 {
		t.Fatalf("amartial leaked into items = %d", got)
	}

	// 服务端可信入账路径仍把货币键写进角色档货币字段而非物品堆叠。
	svc := NewService(roledata.New(env.store), env.ledger)
	item, err := svc.AddItem(t.Context(), testAccount, testUserID, "amartial", 45)
	if err != nil {
		t.Fatalf("trusted AddItem amartial error = %v", err)
	}
	if item.Count != 45 || env.currency(t, "amartial") != 45 {
		t.Fatalf("trusted AddItem = %+v, currency = %d", item, env.currency(t, "amartial"))
	}
	if got := env.itemCount(t, "amartial"); got != 0 {
		t.Fatalf("trusted amartial leaked into items = %d", got)
	}
}

// G7-392/交换幂等: 角色档凭据被裁剪或旧凭据 next=余额 时, 重放不能重复发银票,
// next_yuanbao 也固定回下一次弹窗花费。
func TestExchangeYinpiaoReplayIsDurable(t *testing.T) {
	env := newExtraEnv(t)
	env.seed(t, extraDoc)
	env.credit(t, 1000)

	body := map[string]any{"number": 5, "type": "yuanbao", "nonce": "dup-1"}
	first := mustOK(t, env.post(t, pathExchangeYinpiao, body))
	if got := numberAt(t, dataObject(t, first), "next_yuanbao"); got != CurrencyCostYB {
		t.Fatalf("first next_yuanbao = %d, want %d", got, CurrencyCostYB)
	}
	if env.yuanbao(t) != 995 || env.currency(t, "yinpiao") != 50 {
		t.Fatalf("after first exchange yuanbao=%d yinpiao=%d", env.yuanbao(t), env.currency(t, "yinpiao"))
	}

	roles := roledata.New(env.store)
	if err := roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		ack := st.Exchanges["dup-1"]
		ack.Next = 995 // 旧版本存的余额
		st.Exchanges["dup-1"] = ack
		return saveState(role, st)
	}); err != nil {
		t.Fatalf("rewriting ack: %v", err)
	}
	stale := mustOK(t, env.post(t, pathExchangeYinpiao, body))
	if got := numberAt(t, dataObject(t, stale), "next_yuanbao"); got != CurrencyCostYB {
		t.Fatalf("stale ack next_yuanbao = %d, want %d", got, CurrencyCostYB)
	}
	if env.yuanbao(t) != 995 || env.currency(t, "yinpiao") != 50 {
		t.Fatalf("after stale replay yuanbao=%d yinpiao=%d", env.yuanbao(t), env.currency(t, "yinpiao"))
	}

	// 删除角色档 ack 后再用同一 nonce: 钱包幂等流水命中, 不能再次发银票。
	if err := roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		delete(st.Exchanges, "dup-1")
		return saveState(role, st)
	}); err != nil {
		t.Fatalf("deleting ack: %v", err)
	}
	pruned := mustOK(t, env.post(t, pathExchangeYinpiao, body))
	if got := numberAt(t, dataObject(t, pruned), "next_yuanbao"); got != CurrencyCostYB {
		t.Fatalf("pruned ack next_yuanbao = %d, want %d", got, CurrencyCostYB)
	}
	if env.yuanbao(t) != 995 {
		t.Fatalf("yuanbao after pruned replay = %d, want 995", env.yuanbao(t))
	}
	if got := env.currency(t, "yinpiao"); got != 50 {
		t.Fatalf("yinpiao after pruned replay = %d, want 50 (no double grant)", got)
	}
}
