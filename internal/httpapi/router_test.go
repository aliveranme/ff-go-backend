package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aliveranme/ff-go-backend/internal/version"
)

func testHandler() http.Handler {
	return NewHandler(slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func doRequest(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	testHandler().ServeHTTP(rr, httptest.NewRequest(method, path, nil))
	return rr
}

func TestHealthz(t *testing.T) {
	rr := doRequest(t, http.MethodGet, "/healthz")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if got := rr.Header().Get("X-Request-Id"); got == "" {
		t.Error("X-Request-Id 为空")
	}

	var body map[string]string
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf(`body["status"] = %q, want "ok"`, body["status"])
	}
}

func TestRequestIDReused(t *testing.T) {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-Id", "upstream-id")
	testHandler().ServeHTTP(rr, req)

	if got := rr.Header().Get("X-Request-Id"); got != "upstream-id" {
		t.Errorf("X-Request-Id = %q, want upstream-id", got)
	}
}

func TestVersion(t *testing.T) {
	rr := doRequest(t, http.MethodGet, "/version")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}

	var info version.Info
	if err := json.Unmarshal(rr.Body.Bytes(), &info); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	if info.Version == "" || info.GoVersion == "" {
		t.Errorf("构建信息不完整: %+v", info)
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	if rr := doRequest(t, http.MethodGet, "/nope"); rr.Code != http.StatusNotFound {
		t.Errorf("GET /nope status = %d, want 404", rr.Code)
	}
	if rr := doRequest(t, http.MethodPost, "/healthz"); rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz status = %d, want 405", rr.Code)
	}
}
