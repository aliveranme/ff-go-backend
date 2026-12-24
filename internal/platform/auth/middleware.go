package auth

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// Identity is the authenticated principal attached to a request.
type Identity struct {
	AccountID string
	UserID    int64
	Role      string
}

type identityKey struct{}

// FromContext returns the authenticated identity, if auth middleware ran.
func FromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// IsAdmin reports whether the request belongs to an authenticated admin.
func IsAdmin(r *http.Request) bool {
	id, ok := FromContext(r.Context())
	return ok && id.Role == RoleAdmin
}

// Validator verifies that userID belongs to accountID. It is injected by the
// composition root so this package does not depend on the account/save modules.
type Validator func(ctx context.Context, accountID string, userID int64) bool

// ActiveUser resolves the account's active role when the client omits userid.
type ActiveUser func(ctx context.Context, accountID string) (int64, error)

// Config controls the middleware.
type Config struct {
	Mode       string // off|token
	HeaderName string
	AdminToken string
	Store      *Store
	Validator  Validator
	ActiveUser ActiveUser
	Log        *slog.Logger
}

// Middleware authenticates requests and normalizes uuid/userid headers.
type Middleware struct {
	cfg Config
}

// New constructs auth middleware. Mode=off disables all checks.
func New(cfg Config) *Middleware {
	if cfg.HeaderName == "" {
		cfg.HeaderName = "X-FF-Token"
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Middleware{cfg: cfg}
}

// Wrap authenticates the request. Bootstrap/update/health paths stay public so
// the client can reach the login screen, then /api/v5 business calls require a
// tenant token.
func (m *Middleware) Wrap(next http.Handler) http.Handler {
	if m == nil || m.cfg.Mode == "" || m.cfg.Mode == "off" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if publicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		token := tokenFromRequest(r, m.cfg.HeaderName)
		if token == "" {
			writeAuthError(w, http.StatusUnauthorized, "缺少租户令牌")
			return
		}
		if AdminTokenMatches(m.cfg.AdminToken, token) {
			m.serveAdmin(w, r, next)
			return
		}
		if m.cfg.Store == nil {
			writeAuthError(w, http.StatusServiceUnavailable, "鉴权存储未配置")
			return
		}
		tenant, ok, err := m.cfg.Store.Lookup(r.Context(), token)
		if err != nil {
			m.cfg.Log.ErrorContext(r.Context(), "auth: lookup failed", "err", err)
			writeAuthError(w, http.StatusInternalServerError, "鉴权失败")
			return
		}
		if !ok {
			writeAuthError(w, http.StatusUnauthorized, "租户令牌无效")
			return
		}
		if tenant.Role == RoleAdmin {
			m.serveAdmin(w, r, next)
			return
		}
		m.servePlayer(w, r, tenant.AccountID, next)
	})
}

func (m *Middleware) serveAdmin(w http.ResponseWriter, r *http.Request, next http.Handler) {
	id := Identity{AccountID: strings.TrimSpace(r.Header.Get("uuid")), UserID: parseUserID(r), Role: RoleAdmin}
	r = r.WithContext(context.WithValue(r.Context(), identityKey{}, id))
	next.ServeHTTP(w, r)
}

func (m *Middleware) servePlayer(w http.ResponseWriter, r *http.Request, accountID string, next http.Handler) {
	userID := parseUserID(r)
	if userID <= 0 && m.cfg.ActiveUser != nil {
		if resolved, err := m.cfg.ActiveUser(r.Context(), accountID); err == nil {
			userID = resolved
		}
	}
	if userID > 0 && m.cfg.Validator != nil && !m.cfg.Validator(r.Context(), accountID, userID) {
		writeAuthError(w, http.StatusForbidden, "角色不属于该账号")
		return
	}
	r.Header.Set("uuid", accountID)
	if userID > 0 {
		r.Header.Set("userid", strconv.FormatInt(userID, 10))
	} else {
		r.Header.Del("userid")
	}
	id := Identity{AccountID: accountID, UserID: userID, Role: RolePlayer}
	r = r.WithContext(context.WithValue(r.Context(), identityKey{}, id))
	next.ServeHTTP(w, r)
}

func publicPath(path string) bool {
	switch path {
	case "/healthz", "/readyz", "/version", "/metrics", "/fz_license", "/fz_activate":
		return true
	}
	for _, prefix := range []string{
		"/v1/",
		"/local/update/",
		"/api/service/get_game_config",
		"/api/service/exchange_publickey",
		"/api/service_android/get_version_info",
		"/api/service_android/get_uuid",
		"/api/service_android/update_uuid",
		"/api/v5/get_time",
		"/api/v5/get_token",
		"/api/v5/get_partition_list2",
		"/api/v5/getWebConfig",
		"/api/v5/report_cheat",
	} {
		if path == prefix || strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func tokenFromRequest(r *http.Request, headerName string) string {
	for _, name := range []string{headerName, "X-FF-Token", "Authorization"} {
		value := strings.TrimSpace(r.Header.Get(name))
		if value == "" {
			continue
		}
		if strings.EqualFold(name, "Authorization") {
			if after, ok := strings.CutPrefix(value, "Bearer "); ok {
				value = strings.TrimSpace(after)
			} else if after, ok := strings.CutPrefix(value, "bearer "); ok {
				value = strings.TrimSpace(after)
			}
		}
		if value != "" {
			return value
		}
	}
	if value := strings.TrimSpace(r.URL.Query().Get("ff_token")); value != "" {
		return value
	}
	if cookie, err := r.Cookie("ff_token"); err == nil {
		return strings.TrimSpace(cookie.Value)
	}
	return ""
}

func parseUserID(r *http.Request) int64 {
	raw := strings.TrimSpace(r.Header.Get("userid"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("userid"))
	}
	id, _ := strconv.ParseInt(raw, 10, 64)
	return id
}

func writeAuthError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"errcode": status,
		"errmsg":  message,
	})
}
