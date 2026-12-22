package players

import (
	"database/sql"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 是 players 模块, 自带表结构与迁移。
type Module struct {
	service *Service
	log     *slog.Logger
}

// New 构造 players 模块。
func New(db *sql.DB, log *slog.Logger) *Module {
	return &Module{
		service: NewService(NewStore(db)),
		log:     log,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "players" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		// embed 路径写死在编译期, 失败只可能是代码被改错。
		panic("players: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Register 实现 module.Module。
func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/players", m.handleCreate)
	mux.HandleFunc("GET /api/v1/players", m.handleList)
	mux.HandleFunc("GET /api/v1/players/{id}", m.handleGet)
}
