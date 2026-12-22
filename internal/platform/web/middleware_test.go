package web

import (
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestNewHandlerRequestID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		if err := Respond(w, http.StatusOK, map[string]string{"id": RequestID(r.Context())}); err != nil {
			t.Errorf("Respond() error = %v", err)
		}
	})
	h := NewHandler(testLogger(), mux)

	tests := []struct {
		name       string
		header     string
		wantHeader string
	}{
		{name: "reuses incoming id", header: "upstream-1", wantHeader: "upstream-1"},
		{name: "generates missing id", header: "", wantHeader: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/ping", nil)
			if tt.header != "" {
				req.Header.Set("X-Request-Id", tt.header)
			}
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			got := rr.Header().Get("X-Request-Id")
			if got == "" {
				t.Fatal("X-Request-Id 为空")
			}
			if tt.wantHeader != "" && got != tt.wantHeader {
				t.Errorf("X-Request-Id = %q, want %q", got, tt.wantHeader)
			}
		})
	}
}

func TestNewHandlerRecoverPanic(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})

	rr := httptest.NewRecorder()
	NewHandler(testLogger(), mux).ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rr.Code)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	if body.Error.Code != "internal_error" {
		t.Errorf("code = %q, want internal_error", body.Error.Code)
	}
}

func TestNewHandlerMethodNotAllowed(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, _ *http.Request) {
		if err := Respond(w, http.StatusOK, "pong"); err != nil {
			t.Errorf("Respond() error = %v", err)
		}
	})

	rr := httptest.NewRecorder()
	NewHandler(testLogger(), mux).ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/ping", nil))

	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rr.Code)
	}
}
