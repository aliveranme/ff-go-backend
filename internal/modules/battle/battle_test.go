package battle

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
)

func validUpload(env *testEnv) map[string]any {
	return map[string]any{
		"roleId":         env.userID,
		"targetId":       5001,
		"roleName":       "tester",
		"targetName":     "rival",
		"roleChanel":     testChannel,
		"targetChanel":   testChannel,
		"randomSeed":     "seed-1",
		"fightKey":       "fight-1",
		"result":         "win",
		"totalFightTime": "120",
		"filePath":       "pvp/2026/12/fight-1.txt",
		"version":        1,
	}
}

func TestVerifyUserExistingAndAbsent(t *testing.T) {
	env := newTestEnv(t)
	body := map[string]any{
		"platform": "android",
		"channel":  testChannel,
		"userid":   env.userID,
		"uuid":     env.account,
	}
	response := mustOK(t, env.call(http.MethodPost, pathVerifyUser, body))
	data := dataOf(t, response)
	if got := intAt(data, "userid"); got != env.userID {
		t.Fatalf("userid = %d, want %d", got, env.userID)
	}
	if got := textAt(data, "name"); got != "tester" {
		t.Fatalf("name = %q, want tester", got)
	}
	if got := textAt(data, "uuid"); got != env.account {
		t.Fatalf("uuid = %q, want %q", got, env.account)
	}
	if got := textAt(data, "isChangeName"); got != "N" {
		t.Fatalf("isChangeName = %q, want N", got)
	}
	if got := intAt(data, "lv"); got != 30 {
		t.Fatalf("lv = %d, want 30", got)
	}
	if got := intAt(data, "familyLevel"); got != 2 {
		t.Fatalf("familyLevel = %d, want 2", got)
	}
	if got := intAt(data, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want > 0", got)
	}

	// 不存在的 userid: 官方 errcode 2。
	body["userid"] = 999999
	failOf(t, env.call(http.MethodPost, pathVerifyUser, body), 2, "user not exists")

	// 缺字段: 官方 errcode 3。
	delete(body, "uuid")
	failOf(t, env.call(http.MethodPost, pathVerifyUser, body), 3, "parameter error")

	// 未知平台: 官方 errcode 1。
	body = map[string]any{
		"platform": "symbian",
		"channel":  testChannel,
		"userid":   env.userID,
		"uuid":     env.account,
	}
	failOf(t, env.call(http.MethodPost, pathVerifyUser, body), 1, "platform not exists")
}

func TestVerifyDoesNotBorrowAnotherAccountsName(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)
	const otherAccount = "imported-battle-role"
	if err := env.saves.PutRoleSave(t.Context(), saves.RoleSave{
		AccountID: otherAccount,
		UserID:    env.userID,
		SlotIndex: 1,
		Document:  []byte(fmt.Sprintf(`{"userid":%d}`, env.userID)),
	}); err != nil {
		t.Fatal(err)
	}
	response := mustOK(t, env.call(http.MethodPost, pathVerifyUser, map[string]any{
		"uuid": otherAccount, "userid": env.userID, "platform": "android", "channel": testChannel,
	}))
	data := dataOf(t, response)
	if textAt(data, "uuid") != otherAccount || textAt(data, "name") != "" {
		t.Fatalf("verification crossed account boundaries: %v", data)
	}
}

func TestVerifyUser2HeadersAndNameFlag(t *testing.T) {
	env := newTestEnv(t)
	response := mustOK(t, env.call(http.MethodPost, pathVerifyUser2, nil))
	if got := intAt(dataOf(t, response), "userid"); got != env.userID {
		t.Fatalf("userid = %d, want %d", got, env.userID)
	}

	// 缺 platform/channel 头。
	failOf(t, env.callHeaders(http.MethodPost, pathVerifyUser2, nil, map[string]string{
		"uuid":   env.account,
		"userid": fmt.Sprint(env.userID),
	}), 3, "parameter error")

	// 不存在用户: verify_user_2 专用 errcode 4。
	failOf(t, env.callHeaders(http.MethodPost, pathVerifyUser2, nil, map[string]string{
		"uuid":     env.account,
		"userid":   "999999",
		"platform": "android",
		"channel":  testChannel,
	}), 4, "user not exists")

	env.update(t, func(role *roledata.Role) error {
		role.SetString("isChangeName", "D")
		return nil
	})
	failOf(t, env.call(http.MethodPost, pathVerifyUser2, nil), 2, "目前少侠名字异常，无法偶遇其他玩家")
}

func TestUploadValidAndReplay(t *testing.T) {
	env := newTestEnv(t)
	body := validUpload(env)
	response := mustOK(t, env.call(http.MethodPost, pathUpload, body))
	data, ok := response["data"].([]any)
	if !ok || len(data) != 0 {
		t.Fatalf("data = %#v, want empty array", response["data"])
	}
	if got := intAt(response, "dataVer"); got <= 0 {
		t.Fatalf("dataVer = %d, want > 0", got)
	}

	st := env.freshState(t)
	if len(st.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(st.Results))
	}
	row := st.Results[0]
	if row.RoleID != env.userID || row.TargetID != 5001 {
		t.Fatalf("row ids = %d/%d, want %d/5001", row.RoleID, row.TargetID, env.userID)
	}
	if row.Result != "win" || row.FightKey != "fight-1" || row.FilePath != "pvp/2026/12/fight-1.txt" {
		t.Fatalf("row = %+v, want stored upload", row)
	}
	if row.CreatedAt <= 0 || row.ID != 1 {
		t.Fatalf("row id/created_at = %d/%d, want 1/>0", row.ID, row.CreatedAt)
	}

	// 完全相同的内容重放: 成功且不重复写档。
	mustOK(t, env.call(http.MethodPost, pathUpload, body))
	if st := env.freshState(t); len(st.Results) != 1 {
		t.Fatalf("results after replay = %d, want 1", len(st.Results))
	}

	// 同 fightKey 但结果不同: 拒绝覆盖。
	conflict := validUpload(env)
	conflict["result"] = "lose"
	failOf(t, env.call(http.MethodPost, pathUpload, conflict), 3, "战斗结果重复且内容不一致")
	if st := env.freshState(t); len(st.Results) != 1 || st.Results[0].Result != "win" {
		t.Fatalf("state changed by conflicting replay: %+v", st.Results)
	}

	// 同 filePath 但新 fightKey: 同样视为冲突。
	conflict = validUpload(env)
	conflict["fightKey"] = "fight-1b"
	failOf(t, env.call(http.MethodPost, pathUpload, conflict), 3, "战斗结果重复且内容不一致")

	// 新战斗正常追加。
	next := validUpload(env)
	next["fightKey"] = "fight-2"
	next["filePath"] = "pvp/2026/12/fight-2.txt"
	mustOK(t, env.call(http.MethodPost, pathUpload, next))
	if st := env.freshState(t); len(st.Results) != 2 || st.Results[1].ID != 2 {
		t.Fatalf("results after second upload = %+v", st.Results)
	}

	// 上传只留痕, 不改角色货币/属性。
	role, err := env.roles.Load(t.Context(), env.account, env.userID)
	if err != nil {
		t.Fatalf("loading role: %v", err)
	}
	if got := role.Int("money"); got != 1200 {
		t.Fatalf("money = %d, want unchanged 1200", got)
	}
	if got := role.Int("lv"); got != 30 {
		t.Fatalf("lv = %d, want unchanged 30", got)
	}
}

func TestUploadValidation(t *testing.T) {
	env := newTestEnv(t)

	cases := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"missing target", func(body map[string]any) { delete(body, "targetId") }},
		{"zero target", func(body map[string]any) { body["targetId"] = 0 }},
		{"self target", func(body map[string]any) { body["targetId"] = env.userID }},
		{"missing filePath", func(body map[string]any) { delete(body, "filePath") }},
		{"absolute filePath", func(body map[string]any) { body["filePath"] = "/etc/passwd" }},
		{"traversal filePath", func(body map[string]any) { body["filePath"] = "pvp/../../etc/passwd" }},
		{"url filePath", func(body map[string]any) { body["filePath"] = "http://evil/x.txt" }},
		{"empty result", func(body map[string]any) { body["result"] = "" }},
		{"negative version", func(body map[string]any) { body["version"] = -1 }},
		{"oversized result", func(body map[string]any) { body["result"] = string(make([]byte, maxResultLen+1)) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := validUpload(env)
			tc.mutate(body)
			failOf(t, env.call(http.MethodPost, pathUpload, body), 3, "parameter error")
		})
	}

	// roleId 缺失时回退 userid 头; 头也没有 -> 参数错误。
	body := validUpload(env)
	delete(body, "roleId")
	failOf(t, env.callHeaders(http.MethodPost, pathUpload, body, map[string]string{}), 3, "parameter error")
	mustOK(t, env.call(http.MethodPost, pathUpload, body))

	// 不存在的角色: 不伪造成功。
	body = validUpload(env)
	body["roleId"] = 999999
	failOf(t, env.call(http.MethodPost, pathUpload, body), 2, "user not exists")

	// 非 JSON 对象 / 坏 JSON。
	failOf(t, env.callRaw(http.MethodPost, pathUpload, []byte(`[1,2,3]`), nil), 3, "请求 JSON 无效")
	failOf(t, env.callRaw(http.MethodPost, pathUpload, []byte(`{`), nil), 3, "请求 JSON 无效")

	if st := env.freshState(t); len(st.Results) != 1 {
		t.Fatalf("results = %d, want only the header-role upload", len(st.Results))
	}
}

func TestUploadSourceRestriction(t *testing.T) {
	env := newTestEnv(t, WithUploadSources("10.0.0.1"))
	body := validUpload(env)
	failOf(t, env.call(http.MethodPost, pathUpload, body), 3, "Forbidden")

	// 官方 getClientIp 优先取 X-Forwarded-For。
	headers := map[string]string{
		"uuid":            env.account,
		"userid":          fmt.Sprint(env.userID),
		"platform":        "android",
		"channel":         testChannel,
		"X-Forwarded-For": "10.0.0.1, 192.0.2.1",
	}
	mustOK(t, env.callHeaders(http.MethodPost, pathUpload, body, headers))
}

func TestUploadOptionalSignature(t *testing.T) {
	key := []byte("pvp-shared-secret")
	env := newTestEnv(t, WithResultSignatureKey(key))
	body := validUpload(env)

	failOf(t, env.call(http.MethodPost, pathUpload, body), 3, "parameter error")

	req, err := parseUpload(body, http.Header{})
	if err != nil {
		t.Fatalf("parseUpload() error = %v", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(signaturePayload(req)))
	body["signature"] = hex.EncodeToString(mac.Sum(nil))
	mustOK(t, env.call(http.MethodPost, pathUpload, body))

	body["signature"] = "deadbeef"
	failOf(t, env.call(http.MethodPost, pathUpload, body), 3, "parameter error")
}

func TestUploadConcurrentReplay(t *testing.T) {
	env := newTestEnv(t)
	body := validUpload(env)
	req, err := parseUpload(body, http.Header{})
	if err != nil {
		t.Fatalf("parseUpload() error = %v", err)
	}
	req.SourceIP = "127.0.0.1"

	const workers = 16
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- env.module.Service().Upload(t.Context(), req)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent upload error = %v", err)
		}
	}
	if st := env.freshState(t); len(st.Results) != 1 {
		t.Fatalf("results = %d, want 1 after concurrent replay", len(st.Results))
	}
}

func TestCorruptStateRejected(t *testing.T) {
	env := newTestEnv(t)
	env.update(t, func(role *roledata.Role) error {
		role.SetString(stateKey, "{not-json")
		return nil
	})
	failOf(t, env.call(http.MethodPost, pathUpload, validUpload(env)), 3, "战斗数据读取失败")
}
