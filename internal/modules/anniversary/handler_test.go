package anniversary

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func TestAnniversaryInfoAndClaim(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "anniversary.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing db: %v", err)
		}
	})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	savesMod := saves.New(db, nil, log)
	if err := database.Migrate(t.Context(), db, database.Source{Name: savesMod.Name(), FS: savesMod.Migrations()}); err != nil {
		t.Fatal(err)
	}
	roles := roledata.New(savesMod.Store())
	doc := []byte(`[{"lv":600,"name":"Tester"}]`)
	if err := savesMod.Store().PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: "acc", UserID: 1, SlotIndex: 1, Document: doc,
	}); err != nil {
		t.Fatal(err)
	}
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(roles, nil, proto, log).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	call := func(path string, body any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(body)
		encrypted, err := proto.BusinessBytes(raw)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, bytes.NewReader(encrypted))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("uuid", "acc")
		req.Header.Set("userid", "1")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		out, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := proto.DecryptBusiness(out)
		if err != nil {
			t.Fatalf("decrypt: %v (%s)", err, out)
		}
		var decoded map[string]any
		if err := json.Unmarshal(plain, &decoded); err != nil {
			t.Fatalf("decode: %v (%s)", err, plain)
		}
		return decoded
	}

	info := call("/api/v5/get_new_login_reward_Info", map[string]any{})
	if info["errcode"].(float64) != 0 {
		t.Fatalf("info errcode = %v", info["errcode"])
	}
	data := info["data"].(map[string]any)
	if data["loginDayCount"].(float64) != 1 {
		t.Fatalf("loginDayCount = %v", data["loginDayCount"])
	}
	cyclic := data["cyclic_pools"].(map[string]any)
	if cyclic["availableCount"].(float64) != 1 {
		t.Fatalf("availableCount = %v", cyclic["availableCount"])
	}

	claim := call("/api/v5/claim_single_new_login_reward", map[string]any{"poolId": 2, "day": 1, "isEmail": 0})
	if claim["errcode"].(float64) != 0 {
		t.Fatalf("claim errcode = %v msg=%v", claim["errcode"], claim["errmsg"])
	}
	role, err := roles.Load(t.Context(), "acc", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := role.ItemCount("qiannengdan"); got != 1 {
		t.Fatalf("qiannengdan item count = %d, want 1", got)
	}
	info = call("/api/v5/get_new_login_reward_Info", map[string]any{})
	cumulative := info["data"].(map[string]any)["cumulative_pools"].([]any)
	firstPool := cumulative[0].(map[string]any)
	firstReward := firstPool["rewards"].([]any)[0].(map[string]any)
	if firstReward["state"].(float64) != 2 {
		t.Fatalf("reward state = %v, want 2", firstReward["state"])
	}
	if !strings.Contains(string(mustJSON(t, info)), "cumulative_pools") {
		t.Fatal("missing cumulative_pools")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
