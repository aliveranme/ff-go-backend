package account

import (
	"database/sql"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 负责官方账号/角色元数据与登录数据总契约。
type Module struct {
	store  *Store
	saves  *saves.Store
	wallet *wallet.Ledger
	resp   officialapi.Responder
	proto  *protocol.Store
	log    *slog.Logger
}

// New 构造账号模块。
func New(db *sql.DB, savesStore *saves.Store, ledger *wallet.Ledger, proto *protocol.Store, log *slog.Logger) *Module {
	return &Module{
		store:  NewStore(db),
		saves:  savesStore,
		wallet: ledger,
		resp:   officialapi.NewResponder(proto, log),
		proto:  proto,
		log:    log,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "account" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("account: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Register 注册官方账号路由；未配置协议密钥时不暴露。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil {
		return
	}
	mux.HandleFunc("POST /api/v5/create_account", m.handleCreateAccount)
	mux.HandleFunc("POST /api/v5/create_role", m.handleCreateRole)
	mux.HandleFunc("POST /api/v5/get_game_user_info_2", m.handleGameUserInfo)
	mux.HandleFunc("GET /api/v5/getWebConfig", m.handleWebConfig)
	mux.HandleFunc("POST /api/v5/report_cheat", m.handleReportCheat)
}

// OfficialPatterns 告知官方路由 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST /api/v5/create_account",
		"POST /api/v5/create_role",
		"POST /api/v5/get_game_user_info_2",
		"GET /api/v5/getWebConfig",
		"POST /api/v5/report_cheat",
	}
}
