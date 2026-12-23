package integration_test

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/config"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

var routeParam = regexp.MustCompile(`\{[^}]+\}`)

func TestOfficialRouteCoverage(t *testing.T) {
	h := newHarness(t)
	implemented, total := h.app.OfficialCoverage()
	if total != officialapi.ExpectedRouteCount {
		t.Fatalf("official route total = %d, want %d", total, officialapi.ExpectedRouteCount)
	}
	if missing := h.app.MissingOfficialRoutes(); len(missing) != 0 {
		t.Fatalf("unimplemented official routes (%d): %v", len(missing), missing)
	}
	if implemented != total {
		t.Fatalf("coverage = %d/%d", implemented, total)
	}
}

func TestProtocolHandshakeAndRoleBootstrap(t *testing.T) {
	h := newHarness(t)

	status, body := h.plainCall(http.MethodGet, "/api/service/get_game_config", nil)
	if status != http.StatusOK {
		t.Fatalf("get_game_config status = %d", status)
	}
	plain, err := h.decryptBootstrap(body)
	if err != nil {
		t.Fatalf("decrypt bootstrap: %v", err)
	}
	if !bytes.Contains(plain, []byte("serverList")) || !bytes.Contains(plain, []byte("_common")) {
		t.Fatalf("bootstrap payload = %s", plain)
	}

	timeResp := h.call(http.MethodGet, "/api/v5/get_time", nil)
	if num(timeResp["errcode"]) != 0 {
		t.Fatalf("get_time = %v", timeResp)
	}

	info := h.call(http.MethodPost, "/api/v5/get_game_user_info_2", map[string]any{})
	if num(info["errcode"]) != 0 {
		t.Fatalf("get_game_user_info_2 = %v", info)
	}
	data := dataMap(t, info)
	if len(data) == 0 {
		t.Fatalf("get_game_user_info_2 data is empty: %v", info)
	}
	// Official UserController::getGameUserInfo2 contract. The client indexes
	// account.guanqialimit and the role fields without nil checks.
	account := data["account"].(map[string]any)
	if _, ok := account["guanqialimit"].(map[string]any); !ok {
		t.Fatalf("account.guanqialimit must be a map: %v", account)
	}
	if num(account["cid"]) <= 0 || num(account["createTime"]) <= 0 {
		t.Fatalf("account identity missing: %v", account)
	}
	role := data["role"].(map[string]any)
	for _, key := range []string{"yueka", "yueka_reward", "yashi", "baoyuefengshenfu", "inheritCount", "originalCreateTime"} {
		if _, ok := role[key]; !ok {
			t.Fatalf("role.%s missing: %v", key, role)
		}
	}
	if _, ok := data["challengeMapCompleted"].([]any); !ok {
		t.Fatalf("challengeMapCompleted must be an array: %v", data["challengeMapCompleted"])
	}
	if idauth, ok := data["idauth"].(map[string]any); !ok || len(idauth) != 0 {
		t.Fatalf("local deployment must skip real-name auth: %v", data["idauth"])
	}

	// 响应签名: 官方客户端会校验 md5(time&nonce&body&token)。
	encrypted, err := protocol.EncryptContainer([]byte(`{}`), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
	if err != nil {
		t.Fatal(err)
	}
	status, header, raw := h.doWithHeaders(http.MethodPost, "/api/v5/get_game_user_info_2", encrypted, map[string]string{
		"uuid": h.accountID, "userid": strconv.FormatInt(h.userID, 10),
	})
	if status != http.StatusOK {
		t.Fatalf("signed response status = %d", status)
	}
	want := protocol.Signature(header.Get("time"), header.Get("nonce"), raw, string(h.token))
	if got := header.Get("signature"); got == "" || got != want {
		t.Fatalf("response signature = %q, want %q (headers=%v)", got, want, header)
	}
}

func TestCrossModuleReadsReachHandlers(t *testing.T) {
	h := newHarness(t)
	paths := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v5/get_hidden_meridian_info"},
		{http.MethodGet, "/api/v5/get_email_info"},
		{http.MethodPost, "/api/v5/get_shop_info"},
	}
	for _, tc := range paths {
		resp := h.call(tc.method, tc.path, map[string]any{})
		if num(resp["errcode"]) != 0 {
			t.Errorf("%s %s = %v", tc.method, tc.path, resp)
		}
	}
}

func TestSaveRoundTripSurvivesRestart(t *testing.T) {
	h := newHarness(t)
	role := []byte(`[{"userid":` + strconv.FormatInt(h.userID, 10) + `,"name":"Integration","money":1234567890123}]`)

	upload := h.callPlain(http.MethodPost, "/api/v5/upload_user_file_3/3/3", role, h.accountID, h.userID)
	if num(upload["errcode"]) != 0 {
		t.Fatalf("upload = %v", upload)
	}
	before := h.downloadRole()
	if before.Name != "Integration" {
		t.Fatalf("uploaded name = %q", before.Name)
	}

	h.restart()
	after := h.downloadRole()
	if after.Name != before.Name || after.Money != before.Money {
		t.Fatalf("after restart = %+v, before = %+v", after, before)
	}
}

func (h *harness) downloadRole() struct {
	Name  string `json:"name"`
	Money int64  `json:"money"`
} {
	h.t.Helper()
	download := h.callPlain(http.MethodGet, "/api/v5/download_user_file_2", nil, h.accountID, h.userID)
	if num(download["errcode"]) != 0 {
		h.t.Fatalf("download = %v", download)
	}
	inner, ok := download["data"].(string)
	if !ok || inner == "" {
		h.t.Fatalf("download data = %v", download["data"])
	}
	plain, err := protocol.DecryptContainer([]byte(inner), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
	if err != nil {
		h.t.Fatalf("decrypt inner save: %v", err)
	}
	var rows []struct {
		Name  string `json:"name"`
		Money int64  `json:"money"`
	}
	if err := json.Unmarshal(plain, &rows); err != nil {
		h.t.Fatalf("decode save: %v; body = %s", err, plain)
	}
	if len(rows) != 1 {
		h.t.Fatalf("save rows = %d", len(rows))
	}
	return rows[0]
}

// TestAllOfficialRoutesTakeOver 逐条调用官方 method+pattern, 确认没有请求落到
// "接口尚未实现" fallback, 且没有 5xx/panic。
func TestAllOfficialRoutesTakeOver(t *testing.T) {
	h := newHarness(t)
	accountHeaders := map[string]string{
		"uuid": h.accountID, "userid": strconv.FormatInt(h.userID, 10),
		"ver": "1.0.0", "platform": "android", "channel": "test",
		"device": "integration", "package": "com.test", "applib_id": "1", "app_id": "1",
	}
	var checked, failures int
	statusCounts := map[int]int{}
	for _, route := range officialapi.Routes {
		for _, pattern := range route.Patterns {
			path := routeParam.ReplaceAllString(pattern, "1")
			var body []byte
			if route.Method != http.MethodGet {
				body = []byte(`{}`)
				encrypted, err := protocol.EncryptContainer(body, protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
				if err != nil {
					t.Fatalf("encrypt %s: %v", pattern, err)
				}
				body = encrypted
			}
			status, raw := h.do(route.Method, path, body, accountHeaders)
			checked++
			statusCounts[status]++
			if status != http.StatusOK {
				t.Errorf("%s %s: status %d (want 200)", route.Method, pattern, status)
				failures++
				continue
			}
			if len(raw) == 0 {
				t.Errorf("%s %s: empty response", route.Method, pattern)
				failures++
			}
			if isUnimplemented(h, raw) {
				t.Errorf("%s %s: reached unimplemented fallback", route.Method, pattern)
				failures++
			}
		}
	}
	if checked == 0 {
		t.Fatal("no official routes checked")
	}
	t.Logf("checked %d official method+pattern requests, failures=%d, statuses=%v", checked, failures, statusCounts)
}

func isUnimplemented(h *harness, raw []byte) bool {
	if bytes.Contains(raw, []byte("接口尚未实现")) || bytes.Contains(raw, []byte(`"implemented":false`)) {
		return true
	}
	for _, container := range []struct {
		magic string
		key   []byte
	}{
		{protocol.DefaultSessionMagic, h.sessionKey},
		{protocol.DefaultBootstrapMagic, h.bootstrapKey},
	} {
		plain, err := protocol.DecryptContainer(raw, container.magic, container.key, h.bootstrapIV)
		if err == nil && (bytes.Contains(plain, []byte("接口尚未实现")) || bytes.Contains(plain, []byte(`"implemented":false`))) {
			return true
		}
	}
	return false
}

func TestConcurrentEncryptedRequests(t *testing.T) {
	h := newHarness(t)
	headers := map[string]string{
		"uuid": h.accountID, "userid": strconv.FormatInt(h.userID, 10),
	}
	const workers = 24
	errs := make(chan string, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			path := "/api/v5/get_hidden_meridian_info"
			status, raw := h.do(http.MethodGet, path, nil, headers)
			if status != http.StatusOK {
				errs <- path + ": status " + strconv.Itoa(status)
				return
			}
			if isUnimplemented(h, raw) {
				errs <- path + ": fallback"
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestProductionCriticalPaths(t *testing.T) {
	h := newHarnessEnv(t, config.EnvProd)

	status, body := h.plainCall(http.MethodGet, "/api/service/get_game_config", nil)
	if status != http.StatusOK {
		t.Fatalf("production get_game_config status = %d", status)
	}
	if plain, err := h.decryptBootstrap(body); err != nil || !bytes.Contains(plain, []byte("serverList")) {
		t.Fatalf("production bootstrap = %s, err = %v", plain, err)
	}
	info := h.call(http.MethodPost, "/api/v5/get_game_user_info_2", map[string]any{})
	if num(info["errcode"]) != 0 {
		t.Fatalf("production get_game_user_info_2 = %v", info)
	}
	// GM/test routes must stay unregistered in production.
	status, _ = h.do(http.MethodPost, "/api/v5/test_currency", []byte(`{}`), map[string]string{
		"uuid": h.accountID, "userid": strconv.FormatInt(h.userID, 10),
	})
	if status != http.StatusNotFound {
		t.Fatalf("production GM status = %d, want 404", status)
	}
	// Internal maintenance routes stay closed without FF_COMMON_INTERNAL.
	status, _ = h.do(http.MethodGet, "/api/service/redis_mysql_cache", nil, map[string]string{
		"uuid": h.accountID, "userid": strconv.FormatInt(h.userID, 10),
	})
	if status != http.StatusNotFound {
		t.Fatalf("production internal route status = %d, want 404", status)
	}
}

func TestRegistryBaseline(t *testing.T) {
	h := newHarness(t)
	implemented, total := h.app.OfficialCoverage()
	if total != 769 || implemented != 769 {
		t.Fatalf("official coverage = %d/%d, want 769/769", implemented, total)
	}
	patterns := 0
	for _, route := range officialapi.Routes {
		patterns += len(route.Patterns)
	}
	if patterns != 778 {
		t.Fatalf("official patterns = %d, want 778", patterns)
	}
}

func TestMalformedEncryptedRequests(t *testing.T) {
	h := newHarness(t)
	headers := map[string]string{
		"uuid": h.accountID, "userid": strconv.FormatInt(h.userID, 10),
	}
	wrongMagic, err := protocol.EncryptContainer([]byte(`{}`), "BADMAG", h.sessionKey, h.bootstrapIV)
	if err != nil {
		t.Fatalf("encrypt wrong magic: %v", err)
	}
	for name, body := range map[string][]byte{
		"not-hex":       []byte("not-a-container"),
		"wrong-magic":   wrongMagic,
		"truncated-hex": []byte("fzjhs03"),
	} {
		t.Run(name, func(t *testing.T) {
			status, raw := h.do(http.MethodPost, "/api/v5/get_game_user_info_2", body, headers)
			if status >= http.StatusInternalServerError {
				t.Fatalf("malformed body caused %d: %.120s", status, raw)
			}
			if len(raw) == 0 {
				t.Fatal("empty response")
			}
			if isUnimplemented(h, raw) {
				t.Fatal("reached unimplemented fallback")
			}
		})
	}
}

func TestConcurrentCrossAccountWrites(t *testing.T) {
	h := newHarness(t)
	const accounts = 8
	users := make([]int64, 0, accounts)
	accountIDs := make([]string, 0, accounts)
	for i := range accounts {
		account := strings.Repeat(string(rune('a'+i)), 32)
		accountIDs = append(accountIDs, account)
		if got := h.callPlain(http.MethodPost, "/api/v5/create_account", nil, account, -1); num(got["errcode"]) != 0 {
			t.Fatalf("create_account %d = %v", i, got)
		}
		role := h.callPlain(http.MethodPost, "/api/v5/create_role", nil, account, 0)
		data, _ := role["data"].(map[string]any)
		userID := int64(num(data["userid"]))
		if userID <= 0 {
			t.Fatalf("create_role %d = %v", i, role)
		}
		users = append(users, userID)
	}

	var wg sync.WaitGroup
	errs := make(chan string, accounts)
	for i := range accounts {
		wg.Go(func() {
			plain := []byte(`[{"userid":` + strconv.FormatInt(users[i], 10) + `,"name":"Concurrent"}]`)
			encrypted, err := protocol.EncryptContainer(plain, protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
			if err != nil {
				errs <- err.Error()
				return
			}
			status, raw := h.do(http.MethodPost, "/api/v5/upload_user_file_3/3/3", encrypted, map[string]string{
				"uuid": strings.Repeat(string(rune('a'+i)), 32), "userid": strconv.FormatInt(users[i], 10),
			})
			if status != http.StatusOK {
				errs <- "status " + strconv.Itoa(status) + ": " + string(raw)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	for i, account := range accountIDs {
		download := h.callPlain(http.MethodGet, "/api/v5/download_user_file_2", nil, account, users[i])
		if num(download["errcode"]) != 0 {
			t.Fatalf("concurrent download %d = %v", i, download)
		}
		inner, _ := download["data"].(string)
		plain, err := protocol.DecryptContainer([]byte(inner), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
		if err != nil || !bytes.Contains(plain, []byte("Concurrent")) {
			t.Fatalf("concurrent save %d not persisted: %s, err=%v", i, plain, err)
		}
	}
}

func TestSameAccountMultiRoleSaves(t *testing.T) {
	h := newHarness(t)
	role := h.callPlain(http.MethodPost, "/api/v5/create_role", nil, h.accountID, 0)
	data, _ := role["data"].(map[string]any)
	secondUser := int64(num(data["userid"]))
	if secondUser <= 0 || secondUser == h.userID {
		t.Fatalf("second role = %v", role)
	}
	saveName := func(userID int64, name string) {
		doc := []byte(`[{"userid":` + strconv.FormatInt(userID, 10) + `,"name":"` + name + `"}]`)
		if got := h.callPlain(http.MethodPost, "/api/v5/upload_user_file_3/3/3", doc, h.accountID, userID); num(got["errcode"]) != 0 {
			t.Fatalf("upload %s = %v", name, got)
		}
	}
	downloadName := func(userID int64) string {
		got := h.callPlain(http.MethodGet, "/api/v5/download_user_file_2", nil, h.accountID, userID)
		if num(got["errcode"]) != 0 {
			t.Fatalf("download %d = %v", userID, got)
		}
		inner, _ := got["data"].(string)
		plain, err := protocol.DecryptContainer([]byte(inner), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
		if err != nil {
			t.Fatalf("decrypt %d: %v", userID, err)
		}
		var rows []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(plain, &rows); err != nil || len(rows) != 1 {
			t.Fatalf("decode %d: %v, body=%s", userID, err, plain)
		}
		return rows[0].Name
	}
	saveName(h.userID, "FirstRole")
	saveName(secondUser, "SecondRole")
	if got := downloadName(h.userID); got != "FirstRole" {
		t.Fatalf("first role save = %q", got)
	}
	if got := downloadName(secondUser); got != "SecondRole" {
		t.Fatalf("second role save = %q", got)
	}
	if got := downloadName(h.userID); got != "FirstRole" {
		t.Fatalf("first role save after second = %q", got)
	}
}

func TestAccountIsolation(t *testing.T) {
	h := newHarness(t)
	second := strings.Repeat("b", 32)
	if got := h.callPlain(http.MethodPost, "/api/v5/create_account", nil, second, -1); num(got["errcode"]) != 0 {
		t.Fatalf("second create_account = %v", got)
	}
	role := h.callPlain(http.MethodPost, "/api/v5/create_role", nil, second, 0)
	data, _ := role["data"].(map[string]any)
	secondUser := int64(num(data["userid"]))
	if secondUser <= 0 {
		t.Fatalf("second create_role = %v", role)
	}
	doc := []byte(`[{"userid":` + strconv.FormatInt(secondUser, 10) + `,"name":"Second"}]`)
	if got := h.callPlain(http.MethodPost, "/api/v5/upload_user_file_3/3/3", doc, second, secondUser); num(got["errcode"]) != 0 {
		t.Fatalf("second save upload = %v", got)
	}

	// 第二账号不能借用第一账号的 userid 读取存档。
	cross := h.callPlain(http.MethodGet, "/api/v5/download_user_file_2", nil, second, h.userID)
	if num(cross["errcode"]) == 0 {
		t.Fatalf("cross-account download accepted: %v", cross)
	}
	// 自己的存档仍可读。
	own := h.callPlain(http.MethodGet, "/api/v5/download_user_file_2", nil, second, secondUser)
	if num(own["errcode"]) != 0 {
		t.Fatalf("second own download = %v", own)
	}
}

func TestSameRoleConcurrentWrites(t *testing.T) {
	h := newHarness(t)
	const attempts = 16
	var wg sync.WaitGroup
	errs := make(chan string, attempts)
	for range attempts {
		wg.Go(func() {
			payload, err := json.Marshal(map[string]any{"shop_id": "concurrency_points", "number": 1})
			if err != nil {
				errs <- err.Error()
				return
			}
			encrypted, err := protocol.EncryptContainer(payload, protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
			if err != nil {
				errs <- err.Error()
				return
			}
			status, raw := h.do(http.MethodPost, "/api/v5/add_currency", encrypted, map[string]string{
				"uuid":   h.accountID,
				"userid": strconv.FormatInt(h.userID, 10),
			})
			if status != http.StatusOK || isUnimplemented(h, raw) {
				errs <- "concurrent add_currency failed"
			}
		})
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatal(msg)
	}
	doc := h.downloadDoc(t)
	shop, _ := doc["_shop"].(map[string]any)
	add, _ := shop["add"].(map[string]any)
	if got := num(add["concurrency_points"]); got != attempts {
		t.Fatalf("concurrent points = %v, want %d; doc=%v", got, attempts, doc)
	}
}

func (h *harness) downloadDoc(t *testing.T) map[string]any {
	t.Helper()
	res := h.callPlain(http.MethodGet, "/api/v5/download_user_file_2", nil, h.accountID, h.userID)
	data, _ := res["data"].(string)
	plain, err := protocol.DecryptContainer([]byte(data), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
	if err != nil {
		t.Fatalf("decrypt save: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(plain, &rows); err != nil || len(rows) == 0 {
		t.Fatalf("parse save: %v %s", err, plain)
	}
	return rows[0]
}

func TestMalformedJSONAcrossOfficialWrites(t *testing.T) {
	h := newHarness(t)
	encrypted, err := protocol.EncryptContainer([]byte(`{"broken":`), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
	if err != nil {
		t.Fatalf("encrypt malformed body: %v", err)
	}
	var checked int
	for _, route := range officialapi.Routes {
		switch route.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
		default:
			continue
		}
		for _, pattern := range route.Patterns {
			path := routeParam.ReplaceAllString(pattern, "1")
			status, raw := h.do(route.Method, path, encrypted, map[string]string{
				"uuid":   h.accountID,
				"userid": strconv.FormatInt(h.userID, 10),
			})
			checked++
			if status >= http.StatusInternalServerError {
				t.Errorf("malformed body %s %s -> %d", route.Method, pattern, status)
			}
			if isUnimplemented(h, raw) {
				t.Errorf("malformed body hit fallback: %s %s", route.Method, pattern)
			}
		}
	}
	t.Logf("checked %d write routes with malformed JSON", checked)
}

func TestMissingRoleAcrossOfficialRoutes(t *testing.T) {
	h := newHarness(t)
	var checked int
	for _, route := range officialapi.Routes {
		for _, pattern := range route.Patterns {
			path := routeParam.ReplaceAllString(pattern, "1")
			var body []byte
			if route.Method != http.MethodGet {
				encrypted, err := protocol.EncryptContainer([]byte(`{}`), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
				if err != nil {
					t.Fatalf("encrypt body: %v", err)
				}
				body = encrypted
			}
			status, raw := h.do(route.Method, path, body, map[string]string{
				"uuid":   h.accountID,
				"userid": "999999",
			})
			checked++
			if status >= http.StatusInternalServerError {
				t.Errorf("missing role %s %s -> %d", route.Method, pattern, status)
			}
			if isUnimplemented(h, raw) {
				t.Errorf("missing role hit fallback: %s %s", route.Method, pattern)
			}
		}
	}
	t.Logf("checked %d routes with missing role", checked)
}
