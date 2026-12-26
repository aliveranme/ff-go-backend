package miscsystems

import (
	"strings"
	"testing"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func creditPrestige(t *testing.T, env *testEnv, amount int64) {
	t.Helper()
	if amount <= 0 {
		return
	}
	_, err := env.ledger.Credit(t.Context(), wallet.Entry{
		IdempotencyKey: "test-prestige-" + time.Now().Format("150405.000000000"),
		AccountID:      testAccount,
		RoleID:         roleBucket(testUserID),
		Currency:       "prestige",
		Amount:         amount,
		Reference:      "test",
	})
	if err != nil {
		t.Fatalf("crediting prestige: %v", err)
	}
}

func TestSendVerifyCodeValidatesEmail(t *testing.T) {
	env := newTestEnv(t, nil)
	response := env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "email", "email": "not-an-email", "event_type": 1,
	})
	code, message := mustFail(t, response)
	if code != 1 || !strings.Contains(message, "邮件格式不正确") {
		t.Fatalf("errcode %d %q", code, message)
	}

	ok := env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "email", "email": "hero@example.com", "event_type": 1,
	})
	data := mustData(t, ok)
	want := env.now.Add(30 * time.Minute).Unix()
	if got := dataInt(t, data, "expired_time"); got != want {
		t.Fatalf("expired_time = %d, want %d", got, want)
	}
	if got, _ := data["code"].(string); len(got) != 6 {
		t.Fatalf("returned code = %q, want visible 6-digit code", got)
	}
}

func TestBindDeviceAcceptsNumericCodeWithoutLeadingZeros(t *testing.T) {
	env := newTestEnv(t, nil)
	const email = "zero@example.com"
	issued := mustData(t, env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "email", "email": email, "event_type": 1,
	}))
	code, _ := issued["code"].(string)
	if len(code) != 6 {
		t.Fatalf("code = %q", code)
	}
	stored, found, err := env.store.Code(t.Context(), "bind", email, env.now)
	if err != nil || !found {
		t.Fatalf("stored code found=%v err=%v", found, err)
	}
	if stored[0] != '0' {
		// 强制存一个前导零码，复现客户端 tonumber 丢零的场景。
		if err := env.store.IssueCode(t.Context(), "bind", email, "012345", env.now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		stored = "012345"
	}
	trimmed := strings.TrimLeft(stored, "0")
	if trimmed == "" {
		trimmed = "0"
	}
	mustData(t, env.call(t, "POST", "/api/v5/bind_device", map[string]any{
		"email": email, "verify_code": trimmed,
	}))
}

func TestBindDeviceEmailFlow(t *testing.T) {
	env := newTestEnv(t, nil)
	const email = "hero@example.com"

	issued := mustData(t, env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "email", "email": email, "event_type": 1,
	}))
	_ = issued
	code, found, err := env.store.Code(t.Context(), "bind", email, env.now)
	if err != nil || !found {
		t.Fatalf("stored code found=%v err=%v", found, err)
	}

	wrong := env.call(t, "POST", "/api/v5/bind_device", map[string]any{
		"email": email, "verify_code": "000000",
	})
	if wrongCode, message := mustFail(t, wrong); wrongCode != 1 || !strings.Contains(message, "验证码输入错误") {
		t.Fatalf("wrong code = %d %q", wrongCode, message)
	}

	bound := env.call(t, "POST", "/api/v5/bind_device", map[string]any{
		"email": email, "verify_code": code,
	})
	mustData(t, bound)

	info := mustData(t, env.call(t, "GET", "/api/v5/get_bind_info", nil))
	if got, _ := info["email"].(string); got != email {
		t.Fatalf("email = %v, want %s", info["email"], email)
	}
	if got := dataInt(t, info, "is_bind"); got != 1 {
		t.Fatalf("is_bind = %d, want 1", got)
	}
	if got := dataInt(t, info, "phone"); got != 0 {
		t.Fatalf("phone = %d, want 0", got)
	}

	emailInfo := mustData(t, env.call(t, "GET", "/api/v5/get_email", nil))
	if got, _ := emailInfo["email"].(string); got != email {
		t.Fatalf("get_email email = %v, want %s", emailInfo["email"], email)
	}

	// 再发一次验证码后重复绑定：官方“一个账户只能绑定一次邮箱”。
	mustData(t, env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "email", "email": email, "event_type": 1,
	}))
	againCode, found, err := env.store.Code(t.Context(), "bind", email, env.now)
	if err != nil || !found {
		t.Fatalf("second code found=%v err=%v", found, err)
	}
	repeat := env.call(t, "POST", "/api/v5/bind_device", map[string]any{
		"email": email, "verify_code": againCode,
	})
	repeatCode, message := mustFail(t, repeat)
	if repeatCode != 1 || !strings.Contains(message, "只能绑定一次") {
		t.Fatalf("repeat = %d %q", repeatCode, message)
	}
}

func TestBindDeviceRejectsExpiredCode(t *testing.T) {
	env := newTestEnv(t, nil)
	const email = "late@example.com"
	mustData(t, env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "email", "email": email, "event_type": 1,
	}))
	code, found, err := env.store.Code(t.Context(), "bind", email, env.now)
	if err != nil || !found {
		t.Fatalf("code found=%v err=%v", found, err)
	}
	env.now = env.now.Add(31 * time.Minute)
	response := env.call(t, "POST", "/api/v5/bind_device", map[string]any{
		"email": email, "verify_code": code,
	})
	failCode, message := mustFail(t, response)
	if failCode != 2 || !strings.Contains(message, "验证码失效") {
		t.Fatalf("expired = %d %q", failCode, message)
	}
}

func TestBindDeviceEmailUniquenessAcrossAccounts(t *testing.T) {
	env := newTestEnv(t, nil)
	const email = "shared@example.com"

	// 账号 A 先绑定。
	mustData(t, env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "email", "email": email, "event_type": 1,
	}))
	code, _, err := env.store.Code(t.Context(), "bind", email, env.now)
	if err != nil {
		t.Fatalf("reading code: %v", err)
	}
	mustData(t, env.call(t, "POST", "/api/v5/bind_device", map[string]any{
		"email": email, "verify_code": code,
	}))

	// 账号 B 有角色档，但邮箱已被 A 占用。
	doc := defaultRoleDoc()
	doc["userid"] = int64(77)
	env.seed(t, "acct-other", 77, doc)
	mustData(t, env.callAs(t, "POST", "/api/v5/send_verify_code", "acct-other", 77, map[string]any{
		"send_type": "email", "email": email, "event_type": 1,
	}))
	otherCode, _, err := env.store.Code(t.Context(), "bind", email, env.now)
	if err != nil {
		t.Fatalf("reading other code: %v", err)
	}
	response := env.callAs(t, "POST", "/api/v5/bind_device", "acct-other", 77, map[string]any{
		"email": email, "verify_code": otherCode,
	})
	failCode, message := mustFail(t, response)
	if failCode != 1 || !strings.Contains(message, "已经被绑定") {
		t.Fatalf("other account = %d %q", failCode, message)
	}
}

func TestBindDevice2PhoneFlow(t *testing.T) {
	env := newTestEnv(t, nil)
	const phone = "13800138000"

	bad := env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "phone", "phone": "123", "event_type": 1,
	})
	if code, message := mustFail(t, bad); code != 1 || !strings.Contains(message, "号码格式不正确") {
		t.Fatalf("bad phone = %d %q", code, message)
	}

	mustData(t, env.call(t, "POST", "/api/v5/send_verify_code", map[string]any{
		"send_type": "phone", "phone": phone, "event_type": 1,
	}))
	code, found, err := env.store.Code(t.Context(), "bind", phone, env.now)
	if err != nil || !found {
		t.Fatalf("phone code found=%v err=%v", found, err)
	}
	mustData(t, env.call(t, "POST", "/api/v5/bind_device_2", map[string]any{
		"send_type": "phone", "phone": phone, "verify_code": code,
	}))
	info := mustData(t, env.call(t, "GET", "/api/v5/get_bind_info", nil))
	if got := dataInt(t, info, "auth"); got != 1 {
		t.Fatalf("auth = %d, want 1", got)
	}
	if got := dataInt(t, info, "phone"); got != 13800138000 {
		t.Fatalf("phone = %d", got)
	}
}

func TestGetBindInfoRequiresAccount(t *testing.T) {
	env := newTestEnv(t, nil)
	response := env.callAs(t, "GET", "/api/v5/get_bind_info", "missing-account", 0, nil)
	if code, _ := mustFail(t, response); code != 1 {
		t.Fatalf("errcode = %d, want 1", code)
	}
}
