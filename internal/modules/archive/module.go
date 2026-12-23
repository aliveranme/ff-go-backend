// Package archive implements the official account-archive domain: 5 save slots,
// partition selection, device login binding, login validation, and the
// client-data cleanup endpoints.
//
// Overlapping routes deliberately not registered here:
//   - POST /api/v5/create_role: implemented by the account module.
//   - GET /api/v5/get_partition_list2: implemented by the gameapi module.
//
// Deliberately unimplemented: migrate_to_new_package{,2} (cross-account role/save
// inheritance needs an identity migration flow) and del_activity_cache,
// clean_voucher_record_2, delete_bought_intelligence, delete_day_intelligence,
// delete_login_yuanbao_cache, modify_qixi_ctime (their ledgers live in modules
// that do not exist yet, so registering them would fake success).
// addSingleRecord and del_all_data have no official route-table entries but are
// called by the client (HttpManager) and exist in the Python oracle, so both the
// official count_single_record/{type} path and the client alias are registered.
//
// purchase_slot also has no official route: the client buys "cundangwei" through
// the shop, so the shop module must call Service.Purchase in the same request and
// refund if it reports ErrSlotsFull.
package archive

import (
	"database/sql"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/modules/account"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 负责存档位、分区、设备登录与数据清理契约。
type Module struct {
	store        *Store
	accounts     *account.Store
	service      *Service
	resp         officialapi.Responder
	proto        *protocol.Store
	log          *slog.Logger
	localInfoURL string
}

// Option configures archive web links.
type Option func(*Module)

// WithLocalInfoURL directs the account information link to the local server.
func WithLocalInfoURL(infoURL string) Option {
	return func(m *Module) { m.localInfoURL = infoURL }
}

// New 构造归档模块。存档位/角色档复用 saves.Store，账号元数据复用 account.Store。
func New(db *sql.DB, savesStore *saves.Store, roles *roledata.Service, proto *protocol.Store, log *slog.Logger, opts ...Option) *Module {
	store := NewStore(db)
	if roles == nil && savesStore != nil {
		roles = roledata.New(savesStore)
	}
	m := &Module{
		store:    store,
		accounts: account.NewStore(db),
		service:  NewService(store, roles, log),
		resp:     officialapi.NewResponder(proto, log),
		proto:    proto,
		log:      log,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "archive" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("archive: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Store 返回归档存储，供商店/测试复用。
func (m *Module) Store() *Store { return m.store }

// Service 返回归档领域服务。
func (m *Module) Service() *Service { return m.service }

// Register 注册官方归档路由；未配置协议密钥时不暴露。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil {
		return
	}
	mux.HandleFunc("GET /api/v5/get_archive_list", m.handleArchiveList)
	mux.HandleFunc("GET /api/v5/switch_archive/{switchTo}", m.handleSwitchArchive)
	mux.HandleFunc("GET /api/v5/get_login_reward_info", m.handleLoginRewardInfo)
	mux.HandleFunc("POST /api/v5/login", m.handleLogin)

	mux.HandleFunc("GET /api/v5/get_partition_list", m.handlePartitionList)
	mux.HandleFunc("GET /api/v5/switch_partition/{id}", m.handleSwitchPartition)
	mux.HandleFunc("GET /api/v5/switch_partition2/{id}", m.handleSwitchPartition)
	mux.HandleFunc("GET /api/v5/partition_clear", m.handlePartitionClear)

	mux.HandleFunc("POST /api/v5/login_device", m.handleLoginDevice)
	mux.HandleFunc("POST /api/v5/login_device_2", m.handleLoginDevice)
	mux.HandleFunc("POST /api/v5/logout_device", m.handleLogoutDevice)
	mux.HandleFunc("POST /api/v5/logout_device_2", m.handleLogoutDevice)
	mux.HandleFunc("GET /api/v5/get_logoutAccount_url", m.handleLogoutAccountURL)

	mux.HandleFunc("POST /api/v5/clear_api_data", m.handleClearAPIData)
	mux.HandleFunc("POST /api/v5/del_data_by_type", m.handleDelDataByType)
	mux.HandleFunc("POST /api/v5/clear_my_shop_record", m.handleClearShopRecord)
	mux.HandleFunc("GET /api/v5/count_single_record/{type}", m.handleCountSingleRecord)
	mux.HandleFunc("POST /api/v5/addSingleRecord", m.handleCountSingleRecord)
	mux.HandleFunc("POST /api/v5/del_all_data", m.handleDelAllData)
	mux.HandleFunc("POST /api/v5/up_day_gametime", m.handleUpDayGameTime)
	mux.HandleFunc("POST /api/v5/set_product_mark", m.handleSetProductMark)
}

// OfficialPatterns 告知官方路由 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET /api/v5/get_archive_list",
		"GET /api/v5/switch_archive/{switchTo}",
		"GET /api/v5/get_login_reward_info",
		"POST /api/v5/login",

		"GET /api/v5/get_partition_list",
		"GET /api/v5/switch_partition/{id}",
		"GET /api/v5/switch_partition2/{id}",
		"GET /api/v5/partition_clear",

		"POST /api/v5/login_device",
		"POST /api/v5/login_device_2",
		"POST /api/v5/logout_device",
		"POST /api/v5/logout_device_2",
		"GET /api/v5/get_logoutAccount_url",

		"POST /api/v5/clear_api_data",
		"POST /api/v5/del_data_by_type",
		"POST /api/v5/clear_my_shop_record",
		"GET /api/v5/count_single_record/{type}",
		"POST /api/v5/addSingleRecord",
		"POST /api/v5/del_all_data",
		"POST /api/v5/up_day_gametime",
		"POST /api/v5/set_product_mark",
	}
}
