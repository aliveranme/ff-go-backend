package channels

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

func TestChannelNotificationsFailClosed(t *testing.T) {
	server := newTestServer(t)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/service_android/dl_notify"},
		{http.MethodGet, "/api/service_android/open4399_notify"},
		{http.MethodPost, "/api/service_android/yyh_notify"},
	} {
		resp, err := server.Client().Do(mustRequest(t, tc.method, server.URL+tc.path+"?point=x&sign=y", strings.NewReader(`{}`)))
		if err != nil {
			t.Fatalf("%s %s: %v", tc.method, tc.path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if strings.TrimSpace(string(raw)) != "1" {
			t.Fatalf("%s = %q, want 1", tc.path, raw)
		}
	}
}

func mustRequest(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	return req
}

func TestXSLoginAndClientData(t *testing.T) {
	server := newTestServer(t)
	resp, err := server.Client().Post(server.URL+"/api/service_android/xs_check_login", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("xs_check_login: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("xs response %q: %v", raw, err)
	}
	if int(out["errcode"].(float64)) != 1 {
		t.Fatalf("missing token = %v", out)
	}

	resp, err = server.Client().Post(server.URL+"/api/v5/get_client_data_by_id", "application/json", strings.NewReader(`{"id":1}`))
	if err != nil {
		t.Fatalf("get_client_data_by_id: %v", err)
	}
	raw, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("client data response %q: %v", raw, err)
	}
	if int(out["errcode"].(float64)) == 0 {
		t.Fatalf("missing client data succeeded: %v", out)
	}
}

func TestMD5ListShape(t *testing.T) {
	server := newTestServer(t)
	resp, err := server.Client().Get(server.URL + "/api/service/get_md5_list")
	if err != nil {
		t.Fatalf("get_md5_list: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("md5 response %q: %v", raw, err)
	}
	if int(out["errcode"].(float64)) == 0 {
		t.Fatalf("empty md5 list succeeded: %v", out)
	}
}
