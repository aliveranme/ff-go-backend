// Package system 提供健康检查与构建信息等基础设施接口。
package system

import (
	"context"
	"database/sql"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/aliveranme/ff-go-backend/internal/platform/web"
	"github.com/aliveranme/ff-go-backend/internal/version"
)

const readyTimeout = 2 * time.Second

// Module 是 system 模块。
type Module struct {
	db  *sql.DB
	log *slog.Logger
}

// New 构造 system 模块。
func New(db *sql.DB, log *slog.Logger) *Module {
	return &Module{db: db, log: log}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "system" }

// Migrations 实现 module.Module: system 没有自己的表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 实现 module.Module。
func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", m.handleHealth)
	mux.HandleFunc("GET /readyz", m.handleReady)
	mux.HandleFunc("GET /version", m.handleVersion)
}

type statusResponse struct {
	Status string `json:"status"`
}

func (m *Module) handleHealth(w http.ResponseWriter, _ *http.Request) {
	m.writeJSON(w, http.StatusOK, statusResponse{Status: "ok"})
}

func (m *Module) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()

	if err := m.db.PingContext(ctx); err != nil {
		m.log.Warn("database readiness check failed", "err", err)
		m.writeError(w, http.StatusServiceUnavailable, "database_unavailable", "database is not ready")
		return
	}
	m.writeJSON(w, http.StatusOK, statusResponse{Status: "ok"})
}

func (m *Module) handleVersion(w http.ResponseWriter, _ *http.Request) {
	m.writeJSON(w, http.StatusOK, version.Get())
}

func (m *Module) writeJSON(w http.ResponseWriter, status int, payload any) {
	if err := web.Respond(w, status, payload); err != nil {
		m.log.Debug("writing response", "err", err)
	}
}

func (m *Module) writeError(w http.ResponseWriter, status int, code, message string) {
	if err := web.RespondError(w, status, code, message); err != nil {
		m.log.Debug("writing error response", "err", err)
	}
}
