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

func TestCreateAccountMismatchedDocumentRollsBackActiveRole(t *testing.T) {
	proto, server, _ := newAccountServer(t)
	const accountID = "uuid-atomic-rollback"

	if resp := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_account", accountID, -1, nil); resp["errcode"].(float64) != 0 {
		t.Fatalf("create_account errcode = %v", resp["errcode"])
	}
	role := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_role", accountID, 0, nil)
	if role["errcode"].(float64) != 0 {
		t.Fatalf("create_role errcode = %v", role["errcode"])
	}
	userID := int64(role["data"].(map[string]any)["userid"].(float64))
	if userID <= 0 {
		t.Fatalf("create_role userid = %d", userID)
	}

	bad := []byte(`[{"userid":999999,"name":"Mismatch"}]`)
	resp := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_account", accountID, -3, bad)
	if resp["errcode"].(float64) != 2 {
		t.Fatalf("create_account(-3) errcode = %v, want 2", resp["errcode"])
	}

	info := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/view_account_info", accountID, userID, nil)
	if info["errcode"].(float64) != 0 {
		t.Fatalf("view_account_info errcode = %v", info["errcode"])
	}
	data := info["data"].(map[string]any)
	if got := int64(num(data["active_userid"])); got != userID {
		t.Fatalf("active_userid = %d, want %d", got, userID)
	}
	roles, ok := data["roles"].([]any)
	if !ok || len(roles) != 1 {
		t.Fatalf("roles = %v, want one existing role", data["roles"])
	}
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
	if !bytes.Contains(save.Document, []byte(`"userid":`+strconv.FormatInt(newID, 10))) {
		t.Fatalf("stored document missing assigned userid %d: %s", newID, save.Document)
	}

	info := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/get_game_user_info_2", accountID, newID, nil)
	if info["errcode"].(float64) != 0 {
		t.Fatalf("get_game_user_info_2 errcode = %v", info["errcode"])
	}
	data := info["data"].(map[string]any)
	account := data["account"].(map[string]any)
	if _, ok := account["guanqialimit"].(map[string]any); !ok {
		t.Fatalf("account.guanqialimit must be a map: %v", account)
	}
	if int64(num(account["cid"])) <= 0 || int64(num(account["createTime"])) <= 0 {
		t.Fatalf("account identity missing: %v", account)
	}
	rolePayload := data["role"].(map[string]any)
	for _, key := range []string{"yueka", "yueka_reward", "yashi", "yashiWelfarePoint", "baoyuefengshenfu", "inheritCount", "originalCreateTime"} {
		if _, ok := rolePayload[key]; !ok {
			t.Fatalf("role.%s missing: %v", key, rolePayload)
		}
	}
	if value, ok := data["challengeMapCompleted"]; ok {
		if _, isArray := value.([]any); !isArray {
			t.Fatalf("challengeMapCompleted must be an array when present: %v", value)
		}
	}
	if idauth, ok := data["idauth"].(map[string]any); !ok || len(idauth) != 0 {
		t.Fatalf("local deployment must skip real-name auth: %v", data["idauth"])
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

func TestLoginPayloadIsStableAcrossAccounts(t *testing.T) {
	proto, server, savesStore := newAccountServer(t)
	create := func(account string) (int64, map[string]any) {
		t.Helper()
		if resp := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_account", account, -1, nil); num(resp["errcode"]) != 0 {
			t.Fatalf("create_account(%s) = %v", account, resp)
		}
		resp := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_role", account, 0, nil)
		if num(resp["errcode"]) != 0 {
			t.Fatalf("create_role(%s) = %v", account, resp)
		}
		userID := int64(num(resp["data"].(map[string]any)["userid"]))
		doc := []byte(`[{"userid":` + strconv.FormatInt(userID, 10) + `,"name":"` + account + `"}]`)
		if err := savesStore.PutRoleSave(t.Context(), saves.RoleSave{AccountID: account, UserID: userID, SlotIndex: 1, Document: doc}); err != nil {
			t.Fatalf("put initial save(%s): %v", account, err)
		}
		info := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/get_game_user_info_2", account, userID, nil)
		if num(info["errcode"]) != 0 {
			t.Fatalf("get_game_user_info_2(%s) = %v", account, info)
		}
		return userID, dataOf(t, info)
	}
	userA, infoA := create("uuid-multi-a")
	userB, infoB := create("uuid-multi-b")

	accountA := infoA["account"].(map[string]any)
	accountB := infoB["account"].(map[string]any)
	cidA, cidB := int64(num(accountA["cid"])), int64(num(accountB["cid"]))
	if cidA <= 0 || cidB <= 0 || cidA == cidB {
		t.Fatalf("cid must be positive and unique: A=%d B=%d", cidA, cidB)
	}
	if int64(num(accountA["createTime"])) <= 0 || int64(num(accountB["createTime"])) <= 0 {
		t.Fatalf("account.createTime missing: A=%v B=%v", accountA, accountB)
	}
	if _, ok := accountA["guanqialimit"].(map[string]any); !ok {
		t.Fatalf("guanqialimit must be a map: %v", accountA)
	}
	roleA := infoA["role"].(map[string]any)
	if int64(num(roleA["originalCreateTime"])) <= 0 {
		t.Fatalf("role.originalCreateTime missing: %v", roleA)
	}

	cross := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/get_game_user_info_2", "uuid-multi-a", userB, nil)
	if got := int64(num(cross["errcode"])); got != 552 {
		t.Fatalf("cross-account info errcode = %d, want 552 (%v)", got, cross)
	}
	if userA == userB {
		t.Fatalf("userids must differ: %d", userA)
	}
}

func TestCreateRoleAllocatesRandomUserID(t *testing.T) {
	proto, server, _ := newAccountServer(t)
	const accountID = "uuid-random-role"
	createAccount := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_account", accountID, -1, []byte(`{}`))
	if errcode := num(createAccount["errcode"]); errcode != 0 {
		t.Fatalf("create_account errcode = %v", errcode)
	}
	firstResp := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_role", accountID, -1, nil)
	data1, ok := firstResp["data"].(map[string]any)
	if !ok {
		t.Fatalf("create_role response missing data: %v", firstResp)
	}
	first := int64(num(data1["userid"]))
	if first < publicIDMin || first > publicIDMax {
		t.Fatalf("first role userid = %d, want random 9-digit id", first)
	}
	secondResp := encryptedCall(t, proto, server, http.MethodPost, "/api/v5/create_role", accountID, first, nil)
	data2, ok := secondResp["data"].(map[string]any)
	if !ok {
		t.Fatalf("second create_role response missing data: %v", secondResp)
	}
	second := int64(num(data2["userid"]))
	if second < publicIDMin || second > publicIDMax || second == first {
		t.Fatalf("second role userid = %d, first = %d", second, first)
	}
}
