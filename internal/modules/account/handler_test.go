package account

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

	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/platform/database"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func newAccountServer(t *testing.T) (*protocol.Store, *httptest.Server, *saves.Store) {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "account.db"))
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
	return proto, server, savesMod.Store()
}

func encryptedCall(t *testing.T, proto *protocol.Store, server *httptest.Server, method, path, uuid string, userID int64, body []byte) map[string]any {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encrypted, err := proto.BusinessBytes(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encrypted)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("uuid", uuid)
	req.Header.Set("userid", strconv.FormatInt(userID, 10))
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			t.Errorf("closing response: %v", err)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := proto.DecryptBusiness(raw)
	if err != nil {
		t.Fatalf("decrypting response: %v (%s)", err, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		t.Fatalf("decoding response: %v (%s)", err, plain)
	}
	return out
}

func TestCreateAccountAndRoleFlow(t *testing.T) {
	proto, server, savesStore := newAccountServer(t)
	const accountID = "uuid-test-account"

	first := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_account", accountID, -1, nil)
	if first["errcode"].(float64) != 0 {
		t.Fatalf("create_account errcode = %v", first["errcode"])
	}

	role := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_role", accountID, 0, nil)
	if role["errcode"].(float64) != 0 {
		t.Fatalf("create_role errcode = %v", role["errcode"])
	}
	userID := int64(role["data"].(map[string]any)["userid"].(float64))
	if userID <= 0 {
		t.Fatalf("create_role userid = %d", userID)
	}

	doc := []byte(`[{"userid":0,"name":"Alice","money":100}]`)
	restored := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_account", accountID, -3, doc)
	if restored["errcode"].(float64) != 0 {
		t.Fatalf("create_account(-3) errcode = %v", restored["errcode"])
	}
	newID := int64(restored["data"].(map[string]any)["userid"].(float64))
	save, err := savesStore.GetRoleSave(t.Context(), accountID, newID)
	if err != nil {
		t.Fatalf("role save not stored: %v", err)
	}
	if !bytes.Contains(save.Document, []byte(`"Alice"`)) {
		t.Fatalf("stored document = %s", save.Document)
	}

	info := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/get_game_user_info_2", accountID, newID, nil)
	if info["errcode"].(float64) != 0 {
		t.Fatalf("get_game_user_info_2 errcode = %v", info["errcode"])
	}
	data := info["data"].(map[string]any)
	if len(data["account"].(map[string]any)) != 0 || len(data["role"].(map[string]any)) != 0 {
		t.Fatalf("get_game_user_info_2 account/role must be empty: %v", data)
	}
	for _, key := range []string{"bag_level", "warehouse_level", "arsenal_level", "weaponhold_level"} {
		if _, exists := data[key]; exists {
			t.Errorf("%s must be omitted while the role has no upgrade level, got %v", key, data[key])
		}
	}
}

func TestWebConfigPackageCheck(t *testing.T) {
	proto, server, _ := newAccountServer(t)
	resp := encryptedCall(t, proto, server, http.MethodGet, "/api/v5/getWebConfig", "uuid-web", 0, nil)
	if resp["errcode"].(float64) != 0 {
		t.Fatalf("getWebConfig errcode = %v", resp["errcode"])
	}
	data := resp["data"].(map[string]any)
	checklist := data["PackageChecklist"].(map[string]any)
	official, ok := checklist["guanfang"].(map[string]any)
	if !ok || official["2.1.02"] != true {
		t.Fatalf("PackageChecklist.guanfang = %v", checklist["guanfang"])
	}
}
