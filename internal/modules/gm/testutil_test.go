package gm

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

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const (
	testAccount = "acct-gm"
	testUserID  = int64(42)
	testNow     = int64(1_800_000_000)
)

type testEnv struct {
	module *Module
	proto  *protocol.Store
	server *httptest.Server
	saves  *saves.Store
	roles  *roledata.Service
	ledger *wallet.Ledger
}

func selfSkillStateJSON() string {
	state := map[string]any{
		"qualityMode": "random",
		"books": []any{
			map[string]any{
				"id":         "3",
				"templateId": "100010",
				"thirdType":  "1001",
				"name":       "测试秘籍",
				"zhaos": []any{
					map[string]any{"index": 1, "name": "起手", "quality": 1},
				},
			},
		},
		"creating": nil,
		"learned":  []any{"3"},
	}
	raw, _ := json.Marshal(state)
	return string(raw)
}

func fistStateJSON() string {
	state := map[string]any{
		"unlocked":   true,
		"branchExp":  map[string]any{"10010": int64(1)},
		"techLv":     map[string]any{},
		"talentPage": int64(10),
		"guaji":      map[string]any{"taskId": "t1", "startTime": testNow - 100, "speedUpTime": int64(0)},
	}
	raw, _ := json.Marshal(state)
	return string(raw)
}

func festivalStateJSON() string {
	raw, _ := json.Marshal(map[string]any{
		"total_spend": map[string]any{"spent": int64(20)},
		"boat":        map[string]any{"1": int64(1), "2": int64(1)},
		"ybconsume":   map[string]any{"spent": int64(20)},
	})
	return string(raw)
}

func meridianStateJSON() string {
	raw, _ := json.Marshal(map[string]any{
		"guidanceCount": int64(0),
		"guidanceWeek":  "old",
	})
	return string(raw)
}

func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":  testUserID,
		"dataVer": 3,
		"name":    "测试侠客",
		"lv":      60,
		"money":   int64(100000),
		"items": []any{
			map[string]any{"itemId": "ygpill", "count": 2},
		},
		"family": map[string]any{"name": "old-family", "level": int64(1)},
		"teacherTask": map[string]any{
			"count":               int64(5),
			"isComplete":          int64(1),
			"isAppoint":           int64(1),
			"appointRefreshCount": int64(2),
			"appointCount":        int64(3),
			"ContributionPoint":   int64(77),
			"dCount":              int64(4),
		},
		"selfCreatedSkillData": map[string]any{
			"783_selfCreatedSkill_3": map[string]any{
				"id":    "783_selfCreatedSkill_3",
				"zhaos": []any{},
			},
		},
		"skills": map[string]any{
			"783_selfCreatedSkill_3": map[string]any{"id": "783_selfCreatedSkill_3", "lv": 1},
		},
		"_selfskill":     selfSkillStateJSON(),
		"_fist":          fistStateJSON(),
		"_festivalState": festivalStateJSON(),
		"_meridian":      meridianStateJSON(),
		"_teacherBuild": map[string]any{
			"diligent": int64(3),
			"builds": map[string]any{
				"b1": map[string]any{"exp": int64(10), "lv": int64(1)},
			},
		},
		"_shop": map[string]any{
			"privilege": map[string]any{"yueka_expired_time": int64(0)},
		},
	}
}

func newTestEnv(t *testing.T, production bool) *testEnv {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "gm.db"))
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
	counter := dataver.New(0)
	economySvc := economy.NewService(roles, walletMod.Ledger())
	mod := New(roles, economySvc, walletMod.Ledger(), counter, proto, log,
		WithProduction(production),
		WithClock(func() int64 { return testNow }),
	)

	sources := []database.Source{
		{Name: savesMod.Name(), FS: savesMod.Migrations()},
		{Name: walletMod.Name(), FS: walletMod.Migrations()},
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
		saves: savesMod.Store(), roles: roles, ledger: walletMod.Ledger(),
	}
	env.seed(t)
	return env
}

func (e *testEnv) seed(t *testing.T) {
	t.Helper()
	raw, err := json.Marshal(defaultRoleDoc())
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount, UserID: testUserID, SlotIndex: 1, Document: raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

func (e *testEnv) call(t *testing.T, method, path string, body map[string]any) map[string]any {
	t.Helper()
	response, status := e.callAs(t, method, path, body, testAccount)
	if status != http.StatusOK {
		t.Fatalf("%s %s status = %d, want 200 (response = %v)", method, path, status, response)
	}
	return response
}

func (e *testEnv) callAs(t *testing.T, method, path string, body map[string]any, uuid string) (map[string]any, int) {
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
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode
	}
	decrypted, err := e.proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response (%s): %v", raw, err)
	}
	var out map[string]any
	if err := json.Unmarshal(decrypted, &out); err != nil {
		t.Fatalf("decoding response (%s): %v", decrypted, err)
	}
	return out, resp.StatusCode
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

func (e *testEnv) balance(t *testing.T, currency string) int64 {
	t.Helper()
	balance, err := e.ledger.Balance(t.Context(), testAccount, roleBucket(testUserID), currency)
	if err != nil {
		t.Fatalf("reading balance: %v", err)
	}
	return balance
}

func intAt(object map[string]any, key string) int64 {
	value, _ := toInt64(object[key])
	return value
}

func dataInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	value, ok := toInt64(data[key])
	if !ok {
		t.Fatalf("data.%s is %T, want number (data = %v)", key, data[key], data)
	}
	return value
}

var _ = time.Now
