package gameapi

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestUpdateReportsAndCheck(t *testing.T) {
	_, server := newTestServer(t)
	for _, path := range []string{"/api/service_ios/check_cdn", "/api/service_ios/check_connect"} {
		resp, err := server.Client().Post(server.URL+path, "text/plain", strings.NewReader("diagnostic"))
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if !strings.Contains(string(raw), `"errcode":0`) {
			t.Fatalf("%s = %q", path, raw)
		}
	}

	resp, err := server.Client().Get(server.URL + "/api/service/check_update")
	if err != nil {
		t.Fatalf("GET check_update: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("missing headers status = %d, want 405", resp.StatusCode)
	}

	req, _ := http.NewRequest("GET", server.URL+"/api/service/check_update", nil)
	req.Header.Set("ver", "1.0.0")
	req.Header.Set("platform", "android")
	resp, err = server.Client().Do(req)
	if err != nil {
		t.Fatalf("GET check_update: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(raw), "newest version") {
		t.Fatalf("check_update = %q", raw)
	}
}

func TestGenerateUpdateFilesTestRoute(t *testing.T) {
	_, server := newTestServer(t)
	resp, err := server.Client().Post(server.URL+"/api/v5/generate_update_files", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("generate_update_files: %v", err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(raw), "参数错误") {
		t.Fatalf("missing fields = %q", raw)
	}

	body := `{"cli_ver":1,"ser_ver":2,"applib_id":"a","app_id":"b"}`
	resp, err = server.Client().Post(server.URL+"/api/v5/generate_update_files", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("generate_update_files: %v", err)
	}
	raw, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(raw), "热更目录未配置") {
		t.Fatalf("valid body = %q", raw)
	}
}
