package mailbox

import (
	"database/sql"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由（docs/compat/official-routes.json）：方法与路径逐条照抄路由表。
const (
	pathGetEmailInfo        = "/api/v5/get_email_info"
	pathReadEmail           = "/api/v5/read_email"
	pathGetEmailReward      = "/api/v5/get_email_reward"
	pathGetEmailRewardsList = "/api/v5/get_email_rewards_list"
	pathDeleteEmail         = "/api/v5/delete_email"
	pathDeleteProcessed     = "/api/v5/delete_processed_emails"
	pathGetAllEmailRewards  = "/api/v5/get_all_email_rewards"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 实现江湖邮驿（邮箱）的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

var _ module.Module = (*Module)(nil)

// New 构造邮箱模块。db 为邮箱账；roles/ledger 用于附件发放。
// proto 为空时只保留服务，不挂路由。
func New(db *sql.DB, roles *roledata.Service, ledger *wallet.Ledger, proto *protocol.Store, log *slog.Logger) *Module {
	if log == nil {
		log = slog.Default()
	}
	var store *Store
	if db != nil {
		store = NewStore(db)
	}
	return &Module{
		service: NewService(store, roles, ledger, log),
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "mailbox" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("mailbox: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Register 注册官方路由；协议或依赖未配置时不暴露接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || !m.service.ready() {
		return
	}
	mux.HandleFunc("GET "+pathGetEmailInfo, m.handleGetEmailInfo)
	mux.HandleFunc("POST "+pathReadEmail, m.handleReadEmail)
	mux.HandleFunc("POST "+pathGetEmailReward, m.handleGetEmailReward)
	mux.HandleFunc("GET "+pathGetEmailRewardsList, m.handleGetEmailRewardsList)
	mux.HandleFunc("GET "+pathDeleteEmail+"/{id}", m.handleDeleteEmail)
	mux.HandleFunc("GET "+pathDeleteProcessed, m.handleDeleteProcessedEmails)
	mux.HandleFunc("POST "+pathGetAllEmailRewards, m.handleGetAllEmailRewards)
}

// OfficialPatterns 返回本模块已实现的官方路由，供 officialapi.InstallAll 跳过 fallback。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET " + pathGetEmailInfo,
		"POST " + pathReadEmail,
		"POST " + pathGetEmailReward,
		"GET " + pathGetEmailRewardsList,
		"GET " + pathDeleteEmail + "/{id}",
		"GET " + pathDeleteProcessed,
		"POST " + pathGetAllEmailRewards,
	}
}

// Service 返回邮箱领域服务，供背包满转邮箱等后续模块复用。
func (m *Module) Service() *Service { return m.service }
