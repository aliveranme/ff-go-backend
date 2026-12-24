package integration_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/config"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func TestTokenAuthTenantIsolation(t *testing.T) {
	h := newHarness(t)
	h.cfg.Auth = config.AuthConfig{Mode: "token", HeaderName: "X-FF-Token", AdminToken: "admin-secret"}
	h.restart()

	// Provision a player token through the admin API.
	body, err := json.Marshal(map[string]any{"account_id": h.accountID, "role": "player"})
	if err != nil {
		t.Fatal(err)
	}
	status, raw := h.do(http.MethodPost, "/admin/auth/tenants", body, map[string]string{
		"Authorization": "Bearer admin-secret",
	})
	if status != http.StatusOK {
		t.Fatalf("provision status = %d, body = %s", status, raw)
	}
	var provisioned struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &provisioned); err != nil || provisioned.Token == "" {
		t.Fatalf("provision response = %s, err = %v", raw, err)
	}

	encrypted, err := protocol.EncryptContainer([]byte(`{}`), protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
	if err != nil {
		t.Fatal(err)
	}
	// No token: the business route is closed.
	status, _ = h.do(http.MethodPost, "/api/v5/get_task_list", encrypted, map[string]string{
		"uuid": "spoofed", "userid": strconv.FormatInt(h.userID, 10),
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d", status)
	}

	// A valid token normalizes uuid to the authenticated tenant.
	status, raw = h.do(http.MethodPost, "/api/v5/get_task_list", encrypted, map[string]string{
		"uuid": "spoofed", "userid": strconv.FormatInt(h.userID, 10),
		"X-FF-Token": provisioned.Token,
	})
	if status != http.StatusOK {
		t.Fatalf("valid token status = %d, body = %s", status, raw)
	}
	plain, err := protocol.DecryptContainer(raw, protocol.DefaultSessionMagic, h.sessionKey, h.bootstrapIV)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	var response map[string]any
	if err := json.Unmarshal(plain, &response); err != nil {
		t.Fatal(err)
	}
	if code, _ := response["errcode"].(float64); code != 0 {
		t.Fatalf("business response = %s", plain)
	}

	// A userid outside the tenant is rejected.
	status, _ = h.do(http.MethodPost, "/api/v5/get_task_list", encrypted, map[string]string{
		"userid": strconv.FormatInt(h.userID+1, 10), "X-FF-Token": provisioned.Token,
	})
	if status != http.StatusForbidden {
		t.Fatalf("cross-role status = %d", status)
	}
}
