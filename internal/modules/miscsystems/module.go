// Package miscsystems 移植官方“系统杂项”域：面具制作/升级、账号邮箱与设备绑定、
// 观影堂、官职政绩、周年积分、散人外门武学、南柯梦境兜底、随机玩家与活动兑换。
//
// 官方路由逐条来自 routes.php；已由其它模块接管的路径在这里跳过（见 doc.go）。
package miscsystems

import (
	"database/sql"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由（docs/compat/official-routes.json，方法与路径逐条照抄）。
const (
	pathMakeMaskInfo       = "/api/v5/get_makeMask_info"
	pathMakeRandomMask     = "/api/v5/make_randomMask"
	pathMakePayMask        = "/api/v5/make_payMask"
	pathPayMaskGiftInfo    = "/api/v5/get_payMask_gift_info"
	pathReceivePayMaskGift = "/api/v5/receive_payMask_gift"
	pathMaskUpgrade        = "/api/v5/mask_upgrade"

	pathBindInfo      = "/api/v5/get_bind_info"
	pathGetEmail      = "/api/v5/get_email"
	pathSendEmail     = "/api/v5/send_email"
	pathSendVerify    = "/api/v5/send_verify_code"
	pathBindDevice    = "/api/v5/bind_device"
	pathBindDevice2   = "/api/v5/bind_device_2"
	pathCheckHasYashi = "/api/v5/check_has_yashi"

	pathViewingHall            = "/api/v5/get_viewing_hall"
	pathViewingReward          = "/api/v5/get_viewing_reward"
	pathViewingPrivilegeInfo   = "/api/v5/get_viewing_privilege_info"
	pathViewingPrivilegeReward = "/api/v5/get_viewing_privilege_reward"

	pathUserGuanzhi   = "/api/v5/get_user_guanzhi"
	pathUploadZhengji = "/api/v5/upload_zhengji"
	pathDeleteGuanzhi = "/api/v5/delete_my_guanzhi"
	pathGuanzhiFenlu  = "/api/v5/get_guanzhi_fenlu"

	pathAnniversaryPoints = "/api/v5/add_zhounian_jifen"
	pathMartialCurrency   = "/api/v5/martial_upgrade_add_currency"
	pathYouxiaCondition   = "/api/v5/get_youxia_upgradeCondition"
	pathYouxiaUpgrade     = "/api/v5/youxia_upgrade_condition"
	pathYouxiaDelete      = "/api/v5/delete_youxia_upgradeCondition"
	pathConfigTimes       = "/api/v5/get_config_times"

	pathFondDreamRole  = "/api/v5/get_fond_dream_role"
	pathSettleOverdue  = "/api/v5/settle_overdue_fond_dream"
	pathFailedHistory  = "/api/v5/check_failed_history_sign"
	pathRandomUserData = "/api/v5/get_random_userdata"
	pathDiscountCoupon = "/api/v5/get_discount_coupon"
	pathAddUserMingbi  = "/api/v5/add_user_mingbi"
	pathShopExchange   = "/api/v5/shop_exchange_goods"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 实现 miscsystems 的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New 构造模块。db 为账号绑定表；mailer 可为 nil（背包满转邮箱路径返回明确错误）。
func New(db *sql.DB, roles *roledata.Service, economySvc *economy.Service, ledger *wallet.Ledger,
	counter *dataver.Counter, mailer Mailer, proto *protocol.Store, log *slog.Logger) *Module {
	if log == nil {
		log = slog.Default()
	}
	content, err := LoadContent()
	if err != nil {
		panic("miscsystems: loading embedded content: " + err.Error())
	}
	var store *Store
	if db != nil {
		store = NewStore(db)
	}
	return &Module{
		service: NewService(roles, economySvc, ledger, counter, mailer, store, content, log),
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "miscsystems" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("miscsystems: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Service 暴露领域服务给组合根。
func (m *Module) Service() *Service { return m.service }

// Register 注册官方路由；协议或依赖缺失时不暴露接口（不伪造成功）。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil || !m.service.ready() {
		return
	}
	mux.HandleFunc("GET "+pathMakeMaskInfo, m.handleMakeMaskInfo)
	mux.HandleFunc("POST "+pathMakeRandomMask, m.handleMakeRandomMask)
	mux.HandleFunc("POST "+pathMakePayMask, m.handleMakePayMask)
	mux.HandleFunc("GET "+pathPayMaskGiftInfo, m.handlePayMaskGiftInfo)
	mux.HandleFunc("POST "+pathReceivePayMaskGift, m.handleReceivePayMaskGift)
	mux.HandleFunc("POST "+pathMaskUpgrade, m.handleMaskUpgrade)

	mux.HandleFunc("GET "+pathBindInfo, m.handleBindInfo)
	mux.HandleFunc("GET "+pathGetEmail, m.handleGetEmail)
	mux.HandleFunc("POST "+pathSendEmail, m.handleSendEmail)
	mux.HandleFunc("POST "+pathSendVerify, m.handleSendVerifyCode)
	mux.HandleFunc("POST "+pathBindDevice, m.handleBindDevice(false))
	mux.HandleFunc("POST "+pathBindDevice2, m.handleBindDevice(true))
	mux.HandleFunc("GET "+pathCheckHasYashi, m.handleCheckHasYashi)

	mux.HandleFunc("GET "+pathViewingHall, m.handleViewingHall)
	mux.HandleFunc("POST "+pathViewingReward, m.handleViewingReward)
	mux.HandleFunc("GET "+pathViewingPrivilegeInfo, m.handleViewingPrivilegeInfo)
	mux.HandleFunc("GET "+pathViewingPrivilegeReward, m.handleViewingPrivilegeReward)

	mux.HandleFunc("GET "+pathUserGuanzhi, m.handleUserGuanzhi)
	mux.HandleFunc("POST "+pathUploadZhengji, m.handleUploadZhengji)
	mux.HandleFunc("GET "+pathDeleteGuanzhi, m.handleDeleteGuanzhi)
	mux.HandleFunc("GET "+pathGuanzhiFenlu, m.handleGuanzhiFenlu)

	mux.HandleFunc("POST "+pathAnniversaryPoints, m.handleAnniversaryPoints)
	mux.HandleFunc("POST "+pathMartialCurrency, m.handleMartialCurrency)
	mux.HandleFunc("POST "+pathYouxiaCondition, m.handleYouxiaCondition)
	mux.HandleFunc("POST "+pathYouxiaUpgrade, m.handleYouxiaUpgrade)
	mux.HandleFunc("POST "+pathYouxiaDelete, m.handleYouxiaDelete)
	// 客户端 deleteYouXiaMcmrestrict 实际发 GET（官方路由登记为 POST）；
	// 保留 GET 兼容别名，OfficialPatterns 仍只声明官方 POST。
	mux.HandleFunc("GET "+pathYouxiaDelete, m.handleYouxiaDelete)
	mux.HandleFunc("POST "+pathConfigTimes, m.handleConfigTimes)

	mux.HandleFunc("GET "+pathFondDreamRole, m.handleFondDreamRole)
	mux.HandleFunc("POST "+pathSettleOverdue, m.handleSettleOverdue)
	mux.HandleFunc("POST "+pathFailedHistory, m.handleFailedHistory)
	mux.HandleFunc("GET "+pathRandomUserData, m.handleRandomUserData)
	mux.HandleFunc("POST "+pathDiscountCoupon, m.handleDiscountCoupon)
	mux.HandleFunc("POST "+pathAddUserMingbi, m.handleAddUserMingbi)
	mux.HandleFunc("POST "+pathShopExchange, m.handleShopExchange)
}

// OfficialPatterns 告知 officialapi 的 fallback 这些端点已实现。
//
// login_device / logout_device 未列入：archive 模块已经注册
// （POST /api/v5/login_device、POST /api/v5/logout_device），重复注册会让
// ServeMux panic，因此设备登录/登出仍由 archive 负责（doc.go 记重叠）。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET " + pathMakeMaskInfo,
		"POST " + pathMakeRandomMask,
		"POST " + pathMakePayMask,
		"GET " + pathPayMaskGiftInfo,
		"POST " + pathReceivePayMaskGift,
		"POST " + pathMaskUpgrade,

		"GET " + pathBindInfo,
		"GET " + pathGetEmail,
		"POST " + pathSendEmail,
		"POST " + pathSendVerify,
		"POST " + pathBindDevice,
		"POST " + pathBindDevice2,
		"GET " + pathCheckHasYashi,

		"GET " + pathViewingHall,
		"POST " + pathViewingReward,
		"GET " + pathViewingPrivilegeInfo,
		"GET " + pathViewingPrivilegeReward,

		"GET " + pathUserGuanzhi,
		"POST " + pathUploadZhengji,
		"GET " + pathDeleteGuanzhi,
		"GET " + pathGuanzhiFenlu,

		"POST " + pathAnniversaryPoints,
		"POST " + pathMartialCurrency,
		"POST " + pathYouxiaCondition,
		"POST " + pathYouxiaUpgrade,
		"POST " + pathYouxiaDelete,
		"POST " + pathConfigTimes,

		"GET " + pathFondDreamRole,
		"POST " + pathSettleOverdue,
		"POST " + pathFailedHistory,
		"GET " + pathRandomUserData,
		"POST " + pathDiscountCoupon,
		"POST " + pathAddUserMingbi,
		"POST " + pathShopExchange,
	}
}

var _ module.Module = (*Module)(nil)

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if code, message, ok := businessMessage(err); ok {
		m.resp.Error(w, r, code, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, 1, "获取存档失败")
		return
	}
	m.log.Error("miscsystems request failed", "path", r.URL.Path, "err", err)
	m.resp.Error(w, r, 3, "服务器繁忙，请稍后再试")
}

func (m *Module) respond(w http.ResponseWriter, r *http.Request, data map[string]any, err error) {
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

func (m *Module) account(r *http.Request) (string, int64) {
	return officialapi.AccountID(r), officialapi.UserID(r)
}

func (m *Module) handleMakeMaskInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.MaskInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleMakeRandomMask(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.MakeRandomMask(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleMakePayMask(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.MakePayMask(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handlePayMaskGiftInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.PayMaskGiftInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleReceivePayMaskGift(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ReceivePayMaskGift(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleMaskUpgrade(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.MaskUpgrade(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleBindInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.BindInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleGetEmail(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.EmailInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleSendEmail(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.SendEmail(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleSendVerifyCode(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.SendVerifyCode(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleBindDevice(second bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.respond(w, r, nil, err)
			return
		}
		account, user := m.account(r)
		data, err := m.service.BindDevice(r.Context(), account, user, second, body)
		m.respond(w, r, data, err)
	}
}

func (m *Module) handleCheckHasYashi(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.CheckHasYashi(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleViewingHall(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.ViewingHall(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleViewingReward(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ViewingReward(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleViewingPrivilegeInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.ViewingPrivilegeInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleViewingPrivilegeReward(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.ViewingPrivilegeReward(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleUserGuanzhi(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.UserGuanzhi(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleUploadZhengji(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.UploadZhengji(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleDeleteGuanzhi(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.DeleteGuanzhi(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleGuanzhiFenlu(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.GuanzhiFenlu(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleAnniversaryPoints(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.AddAnniversaryPoints(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleMartialCurrency(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.MartialUpgradeAddCurrency(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleYouxiaCondition(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.YouxiaCondition(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleYouxiaUpgrade(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.YouxiaUpgrade(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleYouxiaDelete(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.DeleteYouxia(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleConfigTimes(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ConfigTimes(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleFondDreamRole(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.FondDreamRole(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleSettleOverdue(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.SettleOverdueFondDream(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleFailedHistory(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.CheckFailedHistorySign(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleRandomUserData(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.RandomUserData(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleDiscountCoupon(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.DiscountCoupon(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleAddUserMingbi(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.AddUserMingbi(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}

func (m *Module) handleShopExchange(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.respond(w, r, nil, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ShopExchangeGoods(r.Context(), account, user, body)
	m.respond(w, r, data, err)
}
