package meridian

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
	testAccount = "acct-meridian"
	testUserID  = int64(42)
)

// testEnv is a full stack over a temporary SQLite database.
type testEnv struct {
	module  *Module
	proto   *protocol.Store
	server  *httptest.Server
	saves   *saves.Store
	roles   *roledata.Service
	economy *economy.Service
	service *Service
	content *Content
	counter *dataver.Counter
	now     time.Time
}

// defaultRoleDoc is a character that can exercise every endpoint it is seeded
// for: 5 养真丹, enough breakthrough/insight currencies, one residual page.
func defaultRoleDoc() map[string]any {
	return map[string]any{
		"userid":          testUserID,
		"dataVer":         3,
		"currencyVersion": 2,
		"items": []any{
			map[string]any{"itemId": residualItemID, "count": 5},
		},
		"dmartial":       1000,
		"amartial":       5000,
		"bmartial":       2000,
		"meditateenergy": 100,
		"skills":         map[string]any{},
		"zhaoShuXiang": []any{
			map[string]any{"itemId": "AblationMoonbeamcanye", "count": 3},
		},
	}
}

func newTestEnv(t *testing.T, doc map[string]any) *testEnv {
	t.Helper()
	if doc == nil {
		doc = defaultRoleDoc()
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "meridian.db"))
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
	counter := dataver.New(0)
	economySvc := economy.NewService(roles, walletMod.Ledger())

	mod := New(roles, economySvc, counter, proto, log)

	sources := []database.Source{
		{Name: savesMod.Name(), FS: savesMod.Migrations()},
		{Name: walletMod.Name(), FS: walletMod.Migrations()},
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
		module:  mod,
		proto:   proto,
		server:  server,
		saves:   savesMod.Store(),
		roles:   roles,
		economy: economySvc,
		service: mod.Service(),
		content: content,
		counter: counter,
		now:     time.Now(),
	}
	env.service.now = func() time.Time { return env.now }
	env.seed(t, doc)
	return env
}

func (e *testEnv) seed(t *testing.T, doc map[string]any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encoding seed document: %v", err)
	}
	if err := e.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: testAccount,
		UserID:    testUserID,
		SlotIndex: 1,
		Document:  raw,
	}); err != nil {
		t.Fatalf("PutRoleSave() error = %v", err)
	}
}

// call sends one FZJH03-encrypted request and decrypts the response.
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

func mustFail(t *testing.T, response map[string]any) string {
	t.Helper()
	if code := intAt(response, "errcode"); code == 0 {
		t.Fatalf("errcode = 0, want failure (response = %v)", response)
	}
	message, _ := response["errmsg"].(string)
	if message == "" {
		t.Fatalf("errmsg is empty (response = %v)", response)
	}
	return message
}

// role reloads the current role document.
func (e *testEnv) role(t *testing.T) *roledata.Role {
	t.Helper()
	role, err := e.roles.Load(t.Context(), testAccount, testUserID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	return role
}

// hidden reloads the persisted hidden-meridian state.
func (e *testEnv) hidden(t *testing.T) *hiddenState {
	t.Helper()
	return loadHidden(e.content, e.role(t), e.now)
}

// insight reloads the persisted insight state.
func (e *testEnv) insight(t *testing.T) *insightState {
	t.Helper()
	return loadInsight(e.role(t), e.now)
}

func (e *testEnv) currency(t *testing.T, name string) int64 {
	t.Helper()
	return e.role(t).Currency(name)
}

func (e *testEnv) items(t *testing.T, itemID string) int64 {
	t.Helper()
	return e.role(t).ItemCount(itemID)
}

func (e *testEnv) advance(d time.Duration) { e.now = e.now.Add(d) }

// activateChart 把某张玄脉图的所有窍关标记为已激活（测试破境前置）。
func (e *testEnv) activateChart(t *testing.T, chartID string) {
	t.Helper()
	chart, ok := e.content.Chart(chartID)
	if !ok {
		t.Fatalf("unknown chart %q", chartID)
	}
	ids := make([]string, 0, len(chart.Grooves))
	for _, groove := range chart.Grooves {
		ids = append(ids, groove.ID)
	}
	err := e.roles.Update(t.Context(), testAccount, testUserID, func(role *roledata.Role) error {
		state := loadHidden(e.content, role, e.now)
		state.Activated[chartID] = ids
		return saveHidden(role, state)
	})
	if err != nil {
		t.Fatalf("activating chart %s: %v", chartID, err)
	}
}

func dataInt(t *testing.T, data map[string]any, key string) int64 {
	t.Helper()
	value, ok := data[key]
	if !ok {
		t.Fatalf("data[%q] missing (data = %v)", key, data)
	}
	number, ok := numberToInt64(value)
	if !ok {
		t.Fatalf("data[%q] is %T, want number", key, value)
	}
	return number
}
