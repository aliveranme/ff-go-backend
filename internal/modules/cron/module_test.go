package cron

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	New(nil).Register(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func get(t *testing.T, server *httptest.Server, path string) map[string]any {
	t.Helper()
	resp, err := server.Client().Get(server.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s = %q: %v", path, raw, err)
	}
	return out
}

func TestCronSafeTasks(t *testing.T) {
	server := newTestServer(t)
	for _, path := range []string{
		"/api/cron/crontab_clear_board",
		"/api/cron/crontab_gen_menpai_reward",
		"/api/cron/crontab_recycle_lands",
		"/api/cron/crontab_refresh_activity",
		"/api/cron/update_voucher/1/code",
	} {
		if out := get(t, server, path); int(out["errcode"].(float64)) != 0 {
			t.Fatalf("%s = %v", path, out)
		}
	}
}

func TestInheritRollbackRequiresUser(t *testing.T) {
	server := newTestServer(t)
	out := get(t, server, "/api/cron/inherit_rollback")
	if int(out["errcode"].(float64)) != 1 {
		t.Fatalf("missing user = %v", out)
	}
	req, _ := http.NewRequest("GET", server.URL+"/api/cron/inherit_rollback", nil)
	req.Header.Set("userid", "1001")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("inherit_rollback: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("response %q: %v", raw, err)
	}
	if int(out["errcode"].(float64)) != 3 {
		t.Fatalf("user rollback = %v", out)
	}
}

func TestCronTokenGate(t *testing.T) {
	t.Setenv("FF_CRON_TOKEN", "secret")
	server := newTestServer(t)
	resp, err := server.Client().Get(server.URL + "/api/cron/crontab_clear_board")
	if err != nil {
		t.Fatalf("cron: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing token status = %d, want 404", resp.StatusCode)
	}
	req, _ := http.NewRequest("GET", server.URL+"/api/cron/crontab_clear_board", nil)
	req.Header.Set("X-Cron-Token", "secret")
	resp, err = server.Client().Do(req)
	if err != nil {
		t.Fatalf("cron with token: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("token status = %d, want 200", resp.StatusCode)
	}
}
