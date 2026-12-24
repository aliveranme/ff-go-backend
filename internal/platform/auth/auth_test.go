package auth

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"aliveranme.io/ff-go-backend/internal/platform/database"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("database.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	store := NewStore(db)
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return store
}

func TestStoreProvisionLookupRevoke(t *testing.T) {
	store := newStore(t)
	token, err := store.Provision(context.Background(), "tenant-a", RolePlayer)
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if len(token) < 32 {
		t.Fatalf("token too short: %q", token)
	}
	tenant, ok, err := store.Lookup(context.Background(), token)
	if err != nil || !ok {
		t.Fatalf("Lookup = %+v, %v, %v", tenant, ok, err)
	}
	if tenant.AccountID != "tenant-a" || tenant.Role != RolePlayer {
		t.Fatalf("tenant = %+v", tenant)
	}
	if _, ok, _ := store.Lookup(context.Background(), "invalid"); ok {
		t.Fatal("invalid token was accepted")
	}
	if ok, err := store.Revoke(context.Background(), "tenant-a"); err != nil || !ok {
		t.Fatalf("Revoke = %v, %v", ok, err)
	}
	if _, ok, _ := store.Lookup(context.Background(), token); ok {
		t.Fatal("revoked token was accepted")
	}
}

func TestMiddlewareTokenScope(t *testing.T) {
	store := newStore(t)
	token, err := store.Provision(context.Background(), "tenant-a", RolePlayer)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mw := New(Config{
		Mode:       "token",
		HeaderName: "X-FF-Token",
		AdminToken: "admin-secret",
		Store:      store,
		Log:        log,
		ActiveUser: func(context.Context, string) (int64, error) { return 7, nil },
		Validator: func(_ context.Context, account string, userID int64) bool {
			return account == "tenant-a" && userID == 7
		},
	})

	var (
		seen     Identity
		seenUUID string
	)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen, _ = FromContext(r.Context())
		seenUUID = r.Header.Get("uuid")
		w.WriteHeader(http.StatusOK)
	})
	handler := mw.Wrap(next)

	// Bootstrap stays public.
	req := httptest.NewRequest(http.MethodGet, "/api/service/get_game_config", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap status = %d", rec.Code)
	}

	// Missing token.
	req = httptest.NewRequest(http.MethodPost, "/api/v5/get_task_list", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d", rec.Code)
	}

	// Valid token; active role fills userid.
	req = httptest.NewRequest(http.MethodPost, "/api/v5/get_task_list", nil)
	req.Header.Set("X-FF-Token", token)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid token status = %d", rec.Code)
	}
	if seen.AccountID != "tenant-a" || seen.UserID != 7 || seen.Role != RolePlayer {
		t.Fatalf("identity = %+v", seen)
	}
	if seenUUID != "tenant-a" {
		t.Fatalf("uuid header = %q", seenUUID)
	}

	// Wrong user id is rejected.
	req = httptest.NewRequest(http.MethodPost, "/api/v5/get_task_list", nil)
	req.Header.Set("X-FF-Token", token)
	req.Header.Set("userid", "9")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong user status = %d", rec.Code)
	}

	// Admin token can manage tenants.
	req = httptest.NewRequest(http.MethodGet, "/admin/auth/tenants", nil)
	req.Header.Set("Authorization", "Bearer admin-secret")
	rec = httptest.NewRecorder()
	mw.Wrap(mw.AdminHandler()).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
