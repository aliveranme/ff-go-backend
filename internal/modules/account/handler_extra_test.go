package account

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

type extraEnv struct {
	t      *testing.T
	mod    *Module
	proto  *protocol.Store
	server *httptest.Server
	saves  *saves.Store
	ledger *wallet.Ledger
	db     *sql.DB
}

func newExtraEnv(t *testing.T) *extraEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "account_extra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing db: %v", err)
		}
	})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	savesMod := saves.New(db, nil, log)
	walletMod := wallet.New(db)
	mod := New(db, savesMod.Store(), walletMod.Ledger(), proto, log)
	mod.now = func() time.Time { return time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local) }
	if err := database.Migrate(t.Context(), db,
		database.Source{Name: mod.Name(), FS: mod.Migrations()},
		database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()},
		database.Source{Name: walletMod.Name(), FS: walletMod.Migrations()},
	); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &extraEnv{
		t:      t,
		mod:    mod,
		proto:  proto,
		server: server,
		saves:  savesMod.Store(),
		ledger: walletMod.Ledger(),
		db:     db,
	}
}

func (e *extraEnv) call(method, path, uuid string, userID int64, body any) map[string]any {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		encrypted, err := e.proto.BusinessBytes(raw)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(encrypted)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("uuid", uuid)
	req.Header.Set("userid", strconv.FormatInt(userID, 10))
	resp, err := e.server.Client().Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			e.t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatal(err)
	}
	plain, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		e.t.Fatalf("decrypting response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		e.t.Fatalf("decoding response: %v (%s)", err, plain)
	}
	return out
}

// newRole 走官方建号/建角色流程, 并写入一份最小角色档 (create_role 只分配
// userid, 存档要等客户端上传; 手写一份以便直接测账号接口)。
func (e *extraEnv) newRole(accountID string, doc map[string]any) int64 {
	e.t.Helper()
	if resp := e.call(http.MethodPost, "/api/v5/create_account", accountID, -1, nil); num(resp["errcode"]) != 0 {
		e.t.Fatalf("create_account errcode = %v", resp["errcode"])
	}
	resp := e.call(http.MethodPost, "/api/v5/create_role", accountID, 0, nil)
	if num(resp["errcode"]) != 0 {
		e.t.Fatalf("create_role errcode = %v", resp["errcode"])
	}
	userID := int64(num(resp["data"].(map[string]any)["userid"]))
	if userID <= 0 {
		e.t.Fatalf("create_role userid = %d", userID)
	}
	if doc == nil {
		doc = map[string]any{"name": "", "money": int64(100)}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.saves.PutRoleSave(e.t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: userID, SlotIndex: 1, Document: raw,
	}); err != nil {
		e.t.Fatal(err)
	}
	return userID
}

func (e *extraEnv) roleDoc(accountID string, userID int64) map[string]any {
	e.t.Helper()
	saved, err := e.saves.GetRoleSave(e.t.Context(), accountID, userID)
	if err != nil {
		e.t.Fatalf("loading role save: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(saved.Document, &doc); err != nil {
		e.t.Fatalf("decoding role save: %v (%s)", err, saved.Document)
	}
	return doc
}

// accountState 把角色档里的 _account 字符串解析回对象。
func (e *extraEnv) accountState(accountID string, userID int64) map[string]any {
	e.t.Helper()
	doc := e.roleDoc(accountID, userID)
	raw, ok := doc[stateKey].(string)
	if !ok {
		e.t.Fatalf("role state = %T, want JSON string (%v)", doc[stateKey], doc)
	}
	var state map[string]any
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		e.t.Fatalf("decoding role state: %v (%s)", err, raw)
	}
	return state
}

func (e *extraEnv) roleRaw(accountID string, userID int64) []byte {
	e.t.Helper()
	saved, err := e.saves.GetRoleSave(e.t.Context(), accountID, userID)
	if err != nil {
		e.t.Fatalf("loading role save: %v", err)
	}
	return saved.Document
}

func num(value any) float64 {
	n, _ := value.(float64)
	return n
}

func mustCode(t *testing.T, resp map[string]any, want int) {
	t.Helper()
	if got := num(resp["errcode"]); got != float64(want) {
		t.Fatalf("errcode = %v, want %d (%v)", resp["errcode"], want, resp)
	}
}

func dataOf(t *testing.T, resp map[string]any) map[string]any {
	t.Helper()
	data, ok := resp["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %T, want object (%v)", resp["data"], resp)
	}
	return data
}

// validID 按 GB 11643 权重给 17 位前缀补校验位。
func validID(base17 string) string {
	sum := 0
	for i, weight := range idCardWeights {
		sum += int(base17[i]-'0') * weight
	}
	return base17 + string(idCardCheckCodes[sum%11])
}

func TestGetGameUserInfoAndYuanbao(t *testing.T) {
	env := newExtraEnv(t)
	const accountID = "acc-info"
	userID := env.newRole(accountID, map[string]any{"name": "Alice", "cid": int64(0)})

	if _, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "test:info:yuanbao",
		AccountID:      accountID,
		RoleID:         strconv.FormatInt(userID, 10),
		Currency:       wallet.AccountCurrency,
		Amount:         275,
		Reference:      "account-test",
	}); err != nil {
		t.Fatalf("crediting yuanbao: %v", err)
	}

	resp := env.call(http.MethodGet, "/api/v5/get_yuanbao", accountID, userID, nil)
	mustCode(t, resp, 0)
	if got := int64(num(dataOf(t, resp)["yuanbao"])); got != 275 {
		t.Fatalf("get_yuanbao data.yuanbao = %d, want 275", got)
	}

	// 没有 userid 头时按账号当前角色解析。
	resp = env.call(http.MethodPost, "/api/v5/get_game_user_info", accountID, 0, nil)
	mustCode(t, resp, 0)
	data := dataOf(t, resp)
	if len(data) != 2 {
		t.Fatalf("get_game_user_info keys = %v, want account/role only", data)
	}
	account := data["account"].(map[string]any)
	if _, ok := account["guanqialimit"].(map[string]any); !ok {
		t.Fatalf("guanqialimit must be a map: %v", account["guanqialimit"])
	}
	if int64(num(account["createTime"])) <= 0 {
		t.Fatalf("account.createTime missing: %v", account)
	}
	if int64(num(account["duocundang"])) != 0 {
		t.Fatalf("duocundang = %v, want 0", account["duocundang"])
	}
	if _, ok := account["cid"]; !ok {
		t.Fatalf("account.cid missing: %v", account)
	}
	role := data["role"].(map[string]any)
	if int64(num(role["yueka"])) != 0 || int64(num(role["baoyuefengshenfu"])) != 0 {
		t.Fatalf("role = %v, want zeroed yueka/baoyuefengshenfu", role)
	}

	// get_game_user_info_2 follows the official account/role contract; the
	// local deployment disables the real-name gate by returning an empty
	// idauth object.
	resp2 := env.call(http.MethodPost, "/api/v5/get_game_user_info_2", accountID, userID, nil)
	mustCode(t, resp2, 0)
	data2 := dataOf(t, resp2)
	account2 := data2["account"].(map[string]any)
	if _, ok := account2["guanqialimit"].(map[string]any); !ok {
		t.Fatalf("account.guanqialimit must be a map: %v", account2)
	}
	if int64(num(account2["cid"])) <= 0 {
		t.Fatalf("account.cid missing: %v", account2)
	}
	if _, ok := data2["role"].(map[string]any); !ok {
		t.Fatalf("role must be an object: %v", data2["role"])
	}
	if got := data2["idauth"].(map[string]any); len(got) != 0 {
		t.Fatalf("local deployment must not require real-name auth: %v", got)
	}
	if int64(num(data2["is_cheat"])) != 0 {
		t.Fatalf("get_game_user_info_2 is_cheat = %v", data2["is_cheat"])
	}
}

func TestUpdateUsernameFlow(t *testing.T) {
	env := newExtraEnv(t)
	const accountA = "acc-rename-a"
	const accountB = "acc-rename-b"
	userA := env.newRole(accountA, nil)
	userB := env.newRole(accountB, nil)

	resp := env.call(http.MethodGet, "/api/v5/is_changed_name", accountA, userA, nil)
	mustCode(t, resp, 0)
	if got := int64(num(dataOf(t, resp)["isChanged"])); got != 0 {
		t.Fatalf("isChanged before rename = %d, want 0", got)
	}
	if num(dataOf(t, resp)["dataVer"]) <= 0 {
		t.Fatalf("dataVer missing: %v", resp)
	}

	mustCode(t, env.call(http.MethodPost, "/api/v5/update_username", accountA, userA, map[string]any{"name": "张三"}), 0)
	resp = env.call(http.MethodGet, "/api/v5/is_changed_name", accountA, userA, nil)
	mustCode(t, resp, 1)
	if got := int64(num(dataOf(t, resp)["isChanged"])); got != 1 {
		t.Fatalf("isChanged after rename = %d, want 1", got)
	}
	doc := env.roleDoc(accountA, userA)
	if doc["name"] != "张三" {
		t.Fatalf("role name = %v, want 张三", doc["name"])
	}
	if doc["isChangeName"] != true {
		t.Fatalf("role isChangeName = %v, want true", doc["isChangeName"])
	}
	state := env.accountState(accountA, userA)
	if num(state["profile"].(map[string]any)["nameChangedAt"]) <= 0 {
		t.Fatalf("profile.nameChangedAt missing: %v", state)
	}

	// 客户端上传存档时本地文档可能没有 isChangeName；账号 profile 仍须判定为已改名。
	delete(doc, "isChangeName")
	rawDoc, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountA, UserID: userA, Document: rawDoc,
	}); err != nil {
		t.Fatal(err)
	}
	resp = env.call(http.MethodGet, "/api/v5/is_changed_name", accountA, userA, nil)
	mustCode(t, resp, 1)
	resp = env.call(http.MethodPost, "/api/v5/update_username", accountA, userA, map[string]any{"name": "李四"})
	mustCode(t, resp, 542)

	// 只允许改一次。
	resp = env.call(http.MethodPost, "/api/v5/update_username", accountA, userA, map[string]any{"name": "李四"})
	mustCode(t, resp, 542)

	// 全服唯一: 另一个角色不能抢同一个名字。
	resp = env.call(http.MethodPost, "/api/v5/update_username", accountB, userB, map[string]any{"name": "张三"})
	mustCode(t, resp, 540)

	// 只在存档正文里出现的名字也算占用 (官方查 tbl_user.name)。
	env.newRole("acc-rename-c", map[string]any{"name": "赵六"})
	resp = env.call(http.MethodPost, "/api/v5/update_username", accountB, userB, map[string]any{"name": "赵六"})
	mustCode(t, resp, 540)

	// 名字最长 4 个字符。
	resp = env.call(http.MethodPost, "/api/v5/update_username", accountB, userB, map[string]any{"name": "一二三四五"})
	mustCode(t, resp, 545)

	// 空名字按官方 544 处理。
	resp = env.call(http.MethodPost, "/api/v5/update_username", accountB, userB, map[string]any{"name": "  "})
	mustCode(t, resp, 544)

	mustCode(t, env.call(http.MethodPost, "/api/v5/update_username", accountB, userB, map[string]any{"name": "王五"}), 0)
	name, err := env.mod.store.RoleName(t.Context(), userB)
	if err != nil {
		t.Fatalf("querying role name: %v", err)
	}
	if name != "王五" {
		t.Fatalf("stored role name = %q, want 王五", name)
	}
}

func TestNewRealNameAuthAndQuery(t *testing.T) {
	env := newExtraEnv(t)
	const accountID = "acc-realname"
	userID := env.newRole(accountID, nil)

	adultID := validID("11010119900101123")
	resp := env.call(http.MethodPost, "/api/v5/new_real_auth", accountID, userID, map[string]any{
		"name": "张三", "idNum": adultID,
	})
	mustCode(t, resp, 0)
	data := dataOf(t, resp)
	if data["adult"] != true || data["isadult"] != "成年" {
		t.Fatalf("adult real-name response = %v", data)
	}

	resp = env.call(http.MethodPost, "/api/v5/new_real_query", accountID, userID, nil)
	mustCode(t, resp, 0)
	query := dataOf(t, resp)
	if query["name"] != "张*" {
		t.Fatalf("masked name = %v, want 张*", query["name"])
	}
	masked, _ := query["idNum"].(string)
	if masked == adultID || !bytes.Contains([]byte(masked), []byte("********")) {
		t.Fatalf("masked idNum = %q, want stars and no raw id", masked)
	}
	if len(masked) != len(adultID) {
		t.Fatalf("masked idNum length = %d, want %d", len(masked), len(adultID))
	}

	// 隐私: 原始姓名/证件号不落盘。
	raw := string(env.roleRaw(accountID, userID))
	if bytes.Contains([]byte(raw), []byte(adultID)) || bytes.Contains([]byte(raw), []byte("张三")) {
		t.Fatalf("role document leaked real-name data: %s", raw)
	}

	// 校验位错误。
	bad := adultID[:17] + "0"
	if bad == adultID {
		bad = adultID[:17] + "1"
	}
	mustCode(t, env.call(http.MethodPost, "/api/v5/new_real_auth", accountID, userID, map[string]any{
		"name": "张三", "idNum": bad,
	}), 1)
	// 格式错误。
	mustCode(t, env.call(http.MethodPost, "/api/v5/new_real_auth", accountID, userID, map[string]any{
		"name": "张三", "idNum": "12345",
	}), 1)
	// 缺参数。
	mustCode(t, env.call(http.MethodPost, "/api/v5/new_real_auth", accountID, userID, map[string]any{
		"name": "张三",
	}), 1)

	// 未成年人。
	minorID := validID("11010120200101123")
	resp = env.call(http.MethodPost, "/api/v5/new_real_auth", accountID, userID, map[string]any{
		"name": "欧阳锋", "idNum": minorID,
	})
	mustCode(t, resp, 0)
	if dataOf(t, resp)["adult"] != false || dataOf(t, resp)["isadult"] != "未成年" {
		t.Fatalf("minor real-name response = %v", resp)
	}
	resp = env.call(http.MethodPost, "/api/v5/new_real_query", accountID, userID, nil)
	mustCode(t, resp, 0)
	query = dataOf(t, resp)
	if query["adult"] != false || query["name"] != "欧**" {
		t.Fatalf("minor query = %v", query)
	}

	// 查不到时按失败返回。
	otherUser := env.newRole("acc-realname-other", nil)
	resp = env.call(http.MethodPost, "/api/v5/new_real_query", "acc-realname-other", otherUser, nil)
	mustCode(t, resp, 1)
}

func TestReportRealLoginoutBoundedAndIdempotent(t *testing.T) {
	env := newExtraEnv(t)
	const accountID = "acc-loginout"
	userID := env.newRole(accountID, nil)

	body := map[string]any{
		"dataArr": []any{
			map[string]any{"no": "e1", "si": "s1", "bt": 1000, "ot": 2000, "ct": 2500, "pi": "raw-pi-value"},
			map[string]any{"no": "e2", "si": "s1", "bt": 3000, "ot": 4000, "ct": 4500, "pi": "raw-pi-value"},
		},
	}
	mustCode(t, env.call(http.MethodPost, "/api/v5/report_real_loginout", accountID, userID, body), 0)
	sessions := env.accountState(accountID, userID)["sessions"].([]any)
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(sessions))
	}

	raw := string(env.roleRaw(accountID, userID))
	if bytes.Contains([]byte(raw), []byte("raw-pi-value")) {
		t.Fatalf("pi leaked into role document: %s", raw)
	}
	first := sessions[0].(map[string]any)
	if first["pih"] != hashToken("raw-pi-value") {
		t.Fatalf("pih = %v, want hashed pi", first["pih"])
	}

	// 重放同样的事件不重复落账。
	mustCode(t, env.call(http.MethodPost, "/api/v5/report_real_loginout", accountID, userID, body), 0)
	if got := len(env.accountState(accountID, userID)["sessions"].([]any)); got != 2 {
		t.Fatalf("sessions after replay = %d, want 2", got)
	}

	// 大批量上报只保留最近 100 条。
	many := make([]any, 0, 130)
	for i := range 130 {
		many = append(many, map[string]any{"no": "bulk-" + strconv.Itoa(i), "bt": 5000 + i})
	}
	mustCode(t, env.call(http.MethodPost, "/api/v5/report_real_loginout", accountID, userID, map[string]any{"dataArr": many}), 0)
	if got := len(env.accountState(accountID, userID)["sessions"].([]any)); got > maxSessions {
		t.Fatalf("sessions = %d, want <= %d", got, maxSessions)
	}
}

func TestUploadAttrLogIdempotentAndBounded(t *testing.T) {
	env := newExtraEnv(t)
	const accountID = "acc-attr"
	userID := env.newRole(accountID, nil)

	body := map[string]any{
		"codeVersion": "2.1.02",
		"version":     "v1",
		"attrName":    "exp",
		"logs": map[string]any{
			"任务": []any{
				map[string]any{"startTime": 10, "finishTime": 20, "value": 30, "extraKey": "extraValue"},
			},
		},
	}
	resp := env.call(http.MethodPost, "/api/v5/upload_attr_log", accountID, userID, body)
	mustCode(t, resp, 0)
	logVersion, _ := dataOf(t, resp)["logVersion"].(string)
	if logVersion == "" {
		t.Fatalf("logVersion missing: %v", resp)
	}

	// 同一 version 重放: 官方 errcode 1 + data.errmsg=数据已存在。
	resp = env.call(http.MethodPost, "/api/v5/upload_attr_log", accountID, userID, body)
	mustCode(t, resp, 1)
	data := dataOf(t, resp)
	if data["errmsg"] != "数据已存在" {
		t.Fatalf("replay data.errmsg = %v", data["errmsg"])
	}
	if version, _ := data["logVersion"].(string); version == "" {
		t.Fatalf("replay logVersion missing: %v", data)
	}

	state := env.accountState(accountID, userID)
	records := state["attr"].(map[string]any)["records"].(map[string]any)
	record := records["v1"].(map[string]any)
	entries := record["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	entry := entries[0].(map[string]any)
	if entry["path"] != "任务" || int64(num(entry["value"])) != 30 {
		t.Fatalf("entry = %v", entry)
	}
	if entry["extra"].(map[string]any)["extraKey"] != "extraValue" {
		t.Fatalf("entry extra = %v", entry["extra"])
	}

	// 参数缺失与空明细按官方失败处理。
	mustCode(t, env.call(http.MethodPost, "/api/v5/upload_attr_log", accountID, userID, map[string]any{
		"codeVersion": "2.1.02", "version": "v2", "attrName": "exp",
	}), 1)
	resp = env.call(http.MethodPost, "/api/v5/upload_attr_log", accountID, userID, map[string]any{
		"codeVersion": "2.1.02", "version": "v2", "attrName": "exp", "logs": map[string]any{},
	})
	mustCode(t, resp, 2)

	// 版本数有界: 超过 20 个版本后最旧的被淘汰。
	for i := 2; i <= 25; i++ {
		version := "v" + strconv.Itoa(i)
		if got := env.call(http.MethodPost, "/api/v5/upload_attr_log", accountID, userID, map[string]any{
			"codeVersion": "2.1.02",
			"version":     version,
			"attrName":    "exp",
			"logs": map[string]any{
				"path": []any{map[string]any{"value": i}},
			},
		}); num(got["errcode"]) != 0 {
			t.Fatalf("upload %s errcode = %v", version, got["errcode"])
		}
	}
	attr := env.accountState(accountID, userID)["attr"].(map[string]any)
	order := attr["order"].([]any)
	if len(order) > maxAttrVersions {
		t.Fatalf("attr order = %d, want <= %d", len(order), maxAttrVersions)
	}
	versions := make([]string, 0, len(order))
	for _, item := range order {
		versions = append(versions, item.(string))
	}
	sort.Strings(versions)
	if versions[0] == "v1" {
		t.Fatalf("oldest version v1 should be pruned: %v", versions)
	}
}

func TestCheckPaySignUnsupported(t *testing.T) {
	env := newExtraEnv(t)
	const accountID = "acc-pay"
	userID := env.newRole(accountID, nil)

	resp := env.call(http.MethodPost, "/api/v5/check_pay_sign", accountID, userID, map[string]any{
		"key": "com.mkjump.mud.product1",
	})
	if num(resp["errcode"]) == 0 {
		t.Fatalf("check_pay_sign must not fake success without a channel: %v", resp)
	}
	mustCode(t, resp, 1)

	// 缺 key / 参数形状错误都回官方失败。
	mustCode(t, env.call(http.MethodPost, "/api/v5/check_pay_sign", accountID, userID, map[string]any{}), 1)
	mustCode(t, env.call(http.MethodPost, "/api/v5/check_pay_sign", accountID, userID, map[string]any{
		"key": "com.mkjump.mud.product1", "dataVer": "not-a-number",
	}), 1)

	// 配置本地联调键后只回"签名形状可接受", 不发货币。
	env.mod.payTestKey = "local-test-key"
	resp = env.call(http.MethodPost, "/api/v5/check_pay_sign", accountID, userID, map[string]any{
		"key": "local-test-key", "activity_id": "1", "dataVer": 3, "currencyVersion": 2,
	})
	mustCode(t, resp, 0)
	if dataOf(t, resp)["test_channel"] != true {
		t.Fatalf("test channel response = %v", resp)
	}
	resp = env.call(http.MethodGet, "/api/v5/get_yuanbao", accountID, userID, nil)
	mustCode(t, resp, 0)
	if got := int64(num(dataOf(t, resp)["yuanbao"])); got != 0 {
		t.Fatalf("test channel granted yuanbao = %d, want 0", got)
	}
}

func TestDeleteLoginYuanbaoCacheProductionGate(t *testing.T) {
	env := newExtraEnv(t)
	env.mod.production = true
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
		env.server.URL+"/api/v5/delete_login_yuanbao_cache", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("uuid", "acc-prod")
	req.Header.Set("userid", "1")
	resp, err := env.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("production delete_login_yuanbao_cache status = %d, want 404", resp.StatusCode)
	}
}

func TestDeleteLoginYuanbaoCache(t *testing.T) {
	env := newExtraEnv(t)
	const accountID = "acc-login-cache"
	userID := env.newRole(accountID, nil)

	seed := `{"login":{"last":"2026-12-22","got":3,"days":{"2026-12-22":1}},"other":7}`
	if err := env.mod.roles.Update(t.Context(), accountID, userID, func(role *roledata.Role) error {
		role.SetString(dailyMiscStateKey, seed)
		return nil
	}); err != nil {
		t.Fatalf("seeding daily misc state: %v", err)
	}

	mustCode(t, env.call(http.MethodGet, "/api/v5/delete_login_yuanbao_cache", accountID, userID, nil), 0)
	// 重复调用保持成功 (测试路由幂等)。
	mustCode(t, env.call(http.MethodGet, "/api/v5/delete_login_yuanbao_cache", accountID, userID, nil), 0)

	doc := env.roleDoc(accountID, userID)
	state, ok := doc[dailyMiscStateKey].(string)
	if !ok {
		t.Fatalf("daily misc state = %T, want string", doc[dailyMiscStateKey])
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(state), &parsed); err != nil {
		t.Fatalf("decoding daily misc state: %v", err)
	}
	login := parsed["login"].(map[string]any)
	if login["last"] != "" || int64(num(login["got"])) != 0 {
		t.Fatalf("login claim not cleared: %v", login)
	}
	if got := int64(num(login["days"].(map[string]any)["2026-12-22"])); got != 0 {
		t.Fatalf("today claim = %d, want 0", got)
	}
	if int64(num(parsed["other"])) != 7 {
		t.Fatalf("unrelated dailymisc state lost: %v", parsed)
	}
}
