package integration_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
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
	if data := dataMap(t, info); len(data) == 0 {
		t.Fatalf("get_game_user_info_2 data is empty: %v", info)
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
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			path := "/api/v5/get_hidden_meridian_info"
			status, raw := h.do(http.MethodGet, path, nil, headers)
			if status != http.StatusOK {
				errs <- path + ": status " + strconv.Itoa(status)
				return
			}
			if isUnimplemented(h, raw) {
				errs <- path + ": fallback"
			}
		}(i)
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
}
