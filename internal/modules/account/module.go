package account

import (
	"context"
	"database/sql"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 负责官方账号/角色元数据与登录数据总契约。
type Module struct {
	store    *Store
	saves    *saves.Store
	wallet   *wallet.Ledger
	roles    *roledata.Service
	eco      *economy.Service
	versions *dataver.Counter
	resp     officialapi.Responder
	proto    *protocol.Store
	log      *slog.Logger

	// now 可在测试里固定, 影响实名年龄与状态时间戳。
	now func() time.Time

	// payTestKey 是本地联调用的支付商品键。官方 checkPaySign 只做渠道订单
	// 校验; 本服没有 IAP 通道, 只有显式配置了这个键才回成功 (且不发任何
	// 货币/商品), 其余一律按官方失败信封拒绝。
	payTestKey string

	// realNameRequired controls the login idauth gate. Local/offline defaults
	// false; a cloud deployment can enable it without changing the contract.
	realNameRequired bool
	localInfoURL     string

	localRecharge  LocalRechargeGranter
	paymentRecords PaymentRecorder

	// production 为真时关闭官方测试路由（如 delete_login_yuanbao_cache），
	// 只允许联调测试账号 uuid 含 fzjhtest。
	production bool
}

// LocalRechargeGranter is the business grant behind the payment short-circuit.
// The miscextra local recharge service implements it; account only needs the
// interface so the account package does not depend on the shop feature.
type LocalRechargeGranter interface {
	// GrantLocalRecharge returns handled=false when the product is not in the
	// local catalog; the caller then falls back to the official failure envelope.
	GrantLocalRecharge(ctx context.Context, accountID string, userID int64, orderID, productKey string) (receipt map[string]any, handled bool, err error)
}

// PaymentRecorder persists completed short-circuit payments for audit.
type PaymentRecorder interface {
	RecordShortCircuit(ctx context.Context, accountID string, userID int64, orderID, productKey string, receipt map[string]any) error
}

// payTestKeyEnv 是本地支付联调键的配置入口。
const payTestKeyEnv = "FF_ACCOUNT_PAY_TEST_KEY"

// realNameEnv 控制登录是否下发实名认证状态；默认关闭，云端显式开启。
const realNameEnv = "FF_ACCOUNT_REALNAME_REQUIRED"

// Option 调整账号模块的共享依赖，便于组合根复用同一套角色/经济版本计数器。
type Option func(*Module)

// WithServices injects the composition root's shared role, economy and dataVer
// services; without it the module keeps self-contained test defaults.
func WithServices(roles *roledata.Service, eco *economy.Service, versions *dataver.Counter) Option {
	return func(m *Module) {
		if roles != nil {
			m.roles = roles
		}
		if eco != nil {
			m.eco = eco
		}
		if versions != nil {
			m.versions = versions
		}
	}
}

// WithRealNameRequired enables the official real-name gate. The local
// deployment leaves it off; cloud deployments opt in explicitly.
func WithRealNameRequired(required bool) Option {
	return func(m *Module) {
		m.realNameRequired = required
	}
}

// WithLocalRecharge injects the instant-grant service used by check_pay_sign.
func WithLocalRecharge(granter LocalRechargeGranter) Option {
	return func(m *Module) {
		if granter != nil {
			m.localRecharge = granter
		}
	}
}

// WithPaymentRecorder injects the completed-payment audit sink.
func WithPaymentRecorder(recorder PaymentRecorder) Option {
	return func(m *Module) {
		if recorder != nil {
			m.paymentRecords = recorder
		}
	}
}

// WithProduction enables production-only gates on official test routes.
func WithProduction(production bool) Option {
	return func(m *Module) { m.production = production }
}

// WithLocalFeatures disables channel features that need external services.
func WithLocalFeatures(infoURL string) Option {
	return func(m *Module) {
		m.localInfoURL = infoURL
		m.realNameRequired = false
	}
}

// New 构造账号模块。
func New(db *sql.DB, savesStore *saves.Store, ledger *wallet.Ledger, proto *protocol.Store, log *slog.Logger, opts ...Option) *Module {
	roles := roledata.New(savesStore)
	m := &Module{
		store:            NewStore(db),
		saves:            savesStore,
		wallet:           ledger,
		roles:            roles,
		eco:              economy.NewService(roles, ledger),
		versions:         dataver.New(1),
		resp:             officialapi.NewResponder(proto, log),
		proto:            proto,
		log:              log,
		now:              time.Now,
		payTestKey:       os.Getenv(payTestKeyEnv),
		realNameRequired: os.Getenv(realNameEnv) == "1",
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// SetLocalRecharge wires the instant-grant service after construction; the
// composition root builds the shop/miscextra modules after account.
func (m *Module) SetLocalRecharge(granter LocalRechargeGranter) {
	if granter != nil {
		m.localRecharge = granter
	}
}

// SetPaymentRecorder wires the audit sink after construction.
func (m *Module) SetPaymentRecorder(recorder PaymentRecorder) {
	if recorder != nil {
		m.paymentRecords = recorder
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

	mux.HandleFunc("POST /api/v5/check_pay_sign", m.handleCheckPaySign)
	mux.HandleFunc("GET /api/v5/delete_login_yuanbao_cache", m.handleDeleteLoginYuanbaoCache)
	mux.HandleFunc("POST /api/v5/get_game_user_info", m.handleGameUserInfoLegacy)
	mux.HandleFunc("GET /api/v5/get_yuanbao", m.handleGetYuanbao)
	mux.HandleFunc("GET /api/v5/is_changed_name", m.handleIsChangedName)
	mux.HandleFunc("POST /api/v5/new_real_auth", m.handleNewRealNameAuth)
	mux.HandleFunc("POST /api/v5/new_real_query", m.handleNewQueryRealName)
	mux.HandleFunc("POST /api/v5/report_real_loginout", m.handleReportRealLoginout)
	mux.HandleFunc("POST /api/v5/update_username", m.handleUpdateUsername)
	mux.HandleFunc("POST /api/v5/upload_attr_log", m.handleUploadAttrLog)
	mux.HandleFunc("POST /api/v5/get_account_state", m.handleAccountState)
	mux.HandleFunc("POST /api/v5/view_account_info", m.handleViewAccountInfo)
	mux.HandleFunc("POST /api/v5/migrate_to_new_package", m.handleMigratePackage)
	mux.HandleFunc("POST /api/v5/migrate_to_new_package2", m.handleMigratePackage)
}

// OfficialPatterns 告知官方路由 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST /api/v5/create_account",
		"POST /api/v5/create_role",
		"POST /api/v5/get_game_user_info_2",
		"GET /api/v5/getWebConfig",
		"POST /api/v5/report_cheat",
		"POST /api/v5/check_pay_sign",
		"GET /api/v5/delete_login_yuanbao_cache",
		"POST /api/v5/get_game_user_info",
		"GET /api/v5/get_yuanbao",
		"GET /api/v5/is_changed_name",
		"POST /api/v5/new_real_auth",
		"POST /api/v5/new_real_query",
		"POST /api/v5/report_real_loginout",
		"POST /api/v5/update_username",
		"POST /api/v5/upload_attr_log",
		"POST /api/v5/get_account_state",
		"POST /api/v5/view_account_info",
		"POST /api/v5/migrate_to_new_package",
		"POST /api/v5/migrate_to_new_package2",
	}
}
