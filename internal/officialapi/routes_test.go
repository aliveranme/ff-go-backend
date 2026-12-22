package officialapi

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

func TestRouteTableComplete(t *testing.T) {
	if len(Routes) != ExpectedRouteCount {
		t.Fatalf("Routes = %d, want %d", len(Routes), ExpectedRouteCount)
	}
	if len(Routes) == 0 {
		t.Fatal("empty route table")
	}

	names := map[string]struct{}{}
	seen := map[string]struct{}{}
	for _, route := range Routes {
		if route.Method == "" || route.Path == "" || route.Name() == "" {
			t.Fatalf("invalid route: %+v", route)
		}
		if len(route.Patterns) == 0 {
			t.Fatalf("route %s %s has no patterns", route.Method, route.Path)
		}
		key := route.Method + " " + route.Path
		if _, dup := seen[key]; dup {
			t.Fatalf("duplicate route %s", key)
		}
		seen[key] = struct{}{}
		names[route.Name()] = struct{}{}

		for _, pattern := range route.Patterns {
			if pattern == "" || pattern[0] != '/' {
				t.Fatalf("bad pattern %q for %s", pattern, route.Path)
			}
			if containsOptional(pattern) {
				t.Fatalf("optional segment not expanded: %q", pattern)
			}
		}
	}
	if len(names) != 764 {
		t.Fatalf("endpoint names = %d, want 764 (regenerate table if official source changed)", len(names))
	}
}

func TestInstallAllPatterns(t *testing.T) {
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mux := http.NewServeMux()
	InstallAll(mux, nil, proto, log)

	req := httptest.NewRequest(http.MethodGet, "/server_check", nil)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("server_check status = %d", rr.Code)
	}
}

func TestUnimplementedRoutesAreExplicit(t *testing.T) {
	proto, err := protocol.New(protocol.Config{
		Key: bytes.Repeat([]byte{'k'}, 32),
		IV:  bytes.Repeat([]byte{'i'}, 16),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	InstallAll(mux, nil, proto, slog.New(slog.NewTextHandler(io.Discard, nil)))

	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v5/get_lucky_point", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("business fallback status = %d", rr.Code)
	}
	plain, err := proto.DecryptBusiness(rr.Body.Bytes())
	if err != nil {
		t.Fatalf("decrypting business fallback: %v", err)
	}
	if !bytes.Contains(plain, []byte(`"errcode":1`)) || !bytes.Contains(plain, []byte(`"implemented":false`)) {
		t.Fatalf("business fallback = %s", plain)
	}

	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/service/check_not_finished_message", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("service fallback status = %d", rr.Code)
	}
	plain, err = protocol.DecryptContainer(rr.Body.Bytes(), "JHHU02", bytes.Repeat([]byte{'k'}, 32), bytes.Repeat([]byte{'i'}, 16))
	if err != nil {
		t.Fatalf("decrypting service fallback: %v", err)
	}
	if !bytes.Contains(plain, []byte(`"implemented":false`)) {
		t.Fatalf("service fallback = %s", plain)
	}
}

func TestRegistryCoverage(t *testing.T) {
	reg := NewRegistry()
	if implemented, total := reg.Coverage(); implemented != 0 || total != len(Routes) {
		t.Fatalf("empty coverage = %d/%d", implemented, total)
	}
	route := Routes[0]
	reg.Handle(route.Method, route.Patterns[0], func(http.ResponseWriter, *http.Request) {})
	if implemented, _ := reg.Coverage(); implemented != 1 {
		t.Fatalf("implemented = %d, want 1", implemented)
	}
	if len(reg.Missing()) != len(Routes)-1 {
		t.Fatalf("missing = %d", len(reg.Missing()))
	}
}

func containsOptional(s string) bool {
	for i := range len(s) {
		if s[i] == '[' {
			return true
		}
	}
	return false
}
