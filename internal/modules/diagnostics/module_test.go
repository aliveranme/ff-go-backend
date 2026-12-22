package diagnostics

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestSafeDiagnostics(t *testing.T) {
	server := newTestServer(t)
	cases := []struct{ method, path string }{
		{"GET", "/server_check"},
		{"GET", "/api/test_health"},
		{"POST", "/api/service/testAes"},
		{"POST", "/api/v5/test_api"},
		{"GET", "/api/v5/test_response"},
		{"POST", "/api/v5/upload_error_msg_2"},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(tc.method, server.URL+tc.path, strings.NewReader(`{}`))
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", tc.method, tc.path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(raw)) == "" {
			t.Fatalf("%s = %d %q", tc.path, resp.StatusCode, raw)
		}
	}
}

func TestFailClosedDiagnostics(t *testing.T) {
	server := newTestServer(t)
	cases := []struct{ method, path, body string }{
		{"POST", "/api/service_android/get_game_product_info", `{"key":"x"}`},
		{"POST", "/api/service_android/get_pay_result", `{"order_id":"x"}`},
		{"POST", "/api/v5/test_inter_coupon", `{}`},
		{"GET", "/api/v5/test_shuji_points/1001", ``},
		{"POST", "/api/v5/init_production_festival_data", `{}`},
	}
	for _, tc := range cases {
		req, _ := http.NewRequest(tc.method, server.URL+tc.path, strings.NewReader(tc.body))
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s = %q: %v", tc.path, raw, err)
		}
		if code, _ := out["errcode"].(float64); int(code) == 0 {
			t.Fatalf("%s unexpectedly succeeded: %v", tc.path, out)
		}
	}
}
