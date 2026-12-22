package worldmap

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
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-worldmap"
	testUserID  = int64(42)
	testMid     = "1"
)

type testEnv struct {
	module  *Module
	proto   *protocol.Store
	server  *httptest.Server
	saves   *saves.Store
	roles   *roledata.Service
	service *Service
	now     time.Time
}

func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":  testUserID,
		"dataVer": 3,
		"name":    "测试侠客",
		"lv":      60,
		"yinpiao": 50000,
		"Homeland": map[string]any{
			"fq": map[string]any{
				"fqId": "yangzhou001", "mid": testMid, "dpId": "", "location": "",
				"loc_mark": "aaa", "isbind": "N", "name": "普通房屋",
			},
		},
		"_homeland": map[string]any{
			"ver": 7,
			"homes": map[string]any{
				testMid: map[string]any{
					"furniture": []any{
						map[string]any{
							"fid": "1", "jjId": "door001", "fjId": "fb319_03",
							"itype": 12, "extra": map[string]any{}, "builtin": true,
						},
						map[string]any{
							"fid": "2", "jjId": "zhuozi001", "fjId": "fb319_04",
							"itype": 0, "extra": map[string]any{}, "paid": true,
						},
					},
					"rooms":     map[string]any{},
					"asks":      map[string]any{},
					"map_extra": map[string]any{},
				},
			},
			"employees": []any{
				map[string]any{
					"rwId": "guanjia1001", "objId": "guanjia1001", "jobType": "guanjia001",
					"name": "李管家", "sex": "男", "age": 40, "looks": 20,
					"modal": "moban001", "character": "xingge004",
					"defaultZhongCheng": 3000, "speedZhongCheng": 1,
					"price": 1500, "price_unit": "yinpiao", "traitVal": 200,
					"shenShi": "", "trait1": "", "trait2": "", "trait3": "",
					"mobanSkill": map[string]any{}, "extra": map[string]any{},
					"mid": testMid, "fjId": "fb319_03",
				},
			},
			"owned":   []any{},
			"bids":    map[string]any{},
			"on_land": nil,
		},
	}
}

// boundRoleDoc is a role whose home is bound to the yangzhou057 plot.
func boundRoleDoc() map[string]any {
	doc := defaultRoleDoc()
	fq := doc["Homeland"].(map[string]any)["fq"].(map[string]any)
	fq["dpId"] = "yangzhou057"
	fq["location"] = "扬州东大街长平六巷1号"
	fq["isbind"] = "Y"
	return doc
}

func newTestEnv(t *testing.T, doc map[string]any, opts ...Option) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "worldmap.db"))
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
	roles := roledata.New(savesMod.Store())
	counter := dataver.New(0)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	moduleOpts := append([]Option{WithClock(func() int64 { return now.Unix() })}, opts...)
	mod := New(roles, counter, proto, log, moduleOpts...)

	sources := []database.Source{
		{Name: savesMod.Name(), FS: savesMod.Migrations()},
	}
	if migrations := mod.Migrations(); migrations != nil {
		sources = append(sources, database.Source{Name: mod.Name(), FS: migrations})
	}
	if err := database.Migrate(t.Context(), db, sources...); err != nil {
		t.Fatalf("database.Migrate() error = %v", err)
	}

	mux := http.NewServeMux()
	mod.Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	env := &testEnv{
		module: mod, proto: proto, server: server,
		saves: savesMod.Store(), roles: roles, service: mod.Service(), now: now,
	}
	env.service.now = func() time.Time { return env.now }
	env.seed(t, doc)
	return env
}

func (e *testEnv) seed(t *testing.T, doc map[string]any) {
	t.Helper()
	e.seedAs(t, testAccount, doc)
}

func (e *testEnv) seedAs(t *testing.T, accountID string, doc map[string]any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: accountID, UserID: testUserID, SlotIndex: 1, Document: raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func (e *testEnv) stateAs(t *testing.T, accountID string) *state {
	t.Helper()
	role, err := e.roles.Load(t.Context(), accountID, testUserID)
	if err != nil {
		t.Fatalf("loading role %q: %v", accountID, err)
	}
	st, err := loadState(role)
	if err != nil {
		t.Fatalf("loading state %q: %v", accountID, err)
	}
	return st
}

func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	status, response := e.callAs(t, method, testAccount, testUserID, path, body)
	if status != http.StatusOK {
		t.Fatalf("%s %s: status = %d, want 200", method, path, status)
	}
	return response
}

// callAs sends one encrypted request and decodes a business response. A plain
// 404 (the official test-route gate) is returned with status 404 and nil body.
func (e *testEnv) callAs(t *testing.T, method, uuid string, userID int64, path string, body map[string]any) (int, map[string]any) {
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
	req.Header.Set("uuid", uuid)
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
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return resp.StatusCode, out
}

func mustData(t *testing.T, response map[string]any) map[string]any {
	t.Helper()
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		t.Fatalf("data is %T, want object (response = %v)", response["data"], response)
	}
	if _, ok := data["dataVer"]; !ok {
		t.Fatalf("data.dataVer missing (data = %v)", data)
	}
	return data
}

func mustArray(t *testing.T, response map[string]any) []any {
	t.Helper()
	if code := intAt(response, "errcode"); code != 0 {
		t.Fatalf("errcode = %d, response = %v", code, response)
	}
	rows, ok := response["data"].([]any)
	if !ok {
		t.Fatalf("data is %T, want array (response = %v)", response["data"], response)
	}
	if _, ok := response["dataVer"]; !ok {
		t.Fatalf("dataVer missing on array response (response = %v)", response)
	}
	return rows
}

func mustFail(t *testing.T, response map[string]any) (int64, string) {
	t.Helper()
	code := intAt(response, "errcode")
	if code == 0 {
		t.Fatalf("errcode = 0, want failure (response = %v)", response)
	}
	message, _ := response["errmsg"].(string)
	if message == "" {
		t.Fatalf("errmsg is empty (response = %v)", response)
	}
	return code, message
}

func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role
}

func (e *testEnv) state(t *testing.T) *state {
	t.Helper()
	st, err := loadState(e.role(t))
	if err != nil {
		t.Fatalf("loading state: %v", err)
	}
	return st
}

func (e *testEnv) homeland(t *testing.T) *homelandView {
	t.Helper()
	hv, err := loadHomeland(e.role(t))
	if err != nil {
		t.Fatalf("loading homeland state: %v", err)
	}
	return hv
}

func (e *testEnv) yinpiao(t *testing.T) int64 {
	t.Helper()
	return e.role(t).Currency("yinpiao")
}

func (e *testEnv) advance(duration time.Duration) {
	e.now = e.now.Add(duration)
}

func intAt(body map[string]any, key string) int64 {
	n, _ := intValue(body[key])
	return n
}

func dataInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	n, ok := intValue(data[key])
	if !ok {
		t.Fatalf("data.%s is %T, want number (data = %v)", key, data[key], data)
	}
	return n
}

func dataString(t *testing.T, data map[string]any, key string) string {
	t.Helper()
	value := stringValue(data[key])
	if value == "" {
		t.Fatalf("data.%s is %T, want string (data = %v)", key, data[key], data)
	}
	return value
}
