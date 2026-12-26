package shop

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
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (docs/compat/official-routes.json): 方法与路径逐条照抄路由表。
const (
	pathStoreList2      = "/api/v5/get_store_list_2"
	pathStoreList3      = "/api/v5/get_store_list_3"
	pathStoreList4      = "/api/v5/get_store_list_4"
	pathGetGoods        = "/api/v5/get_goods/{item_id}"
	pathGetGoods2       = "/api/v5/get_goods_2/{item_id}"
	pathBuyGoods2       = "/api/v5/buy_goods_2"
	pathBuyGoods2Item   = "/api/v5/buy_goods_2/{itemId}"
	pathBuyGoods3       = "/api/v5/buy_goods_3"
	pathBuyGoods3Item   = "/api/v5/buy_goods_3/{itemId}"
	pathLimitPackage    = "/api/v5/get_limit_package/{itemId}"
	pathAppStoreList    = "/api/v5/get_applestore_list"
	pathJhmsDesc        = "/api/v5/get_jhms_desc"
	pathJhmsReward      = "/api/v5/get_jhms_reward"
	pathReward2         = "/api/v5/get_reward_2/{event_type}"
	pathCheckFailTrans2 = "/api/v5/check_fail_transaction_2/{event_type}"
	pathBuyOrderID      = "/api/v5/get_buy_order_id"
	pathOrderID         = "/api/v5/get_order_id/{type_id}"
	pathRollbackOrder   = "/api/v5/rollback_order_status/{type_id}"

	pathBlackMarket      = "/api/v5/black_market_store"
	pathBuyBlack         = "/api/v5/buy_black_goods"
	pathMingbiList       = "/api/v5/get_mingbi_list"
	pathBuyMingbi        = "/api/v5/buy_mingbi_goods"
	pathTraderStore      = "/api/v5/trader_store/{npc_id}"
	pathBuyTrader        = "/api/v5/buy_trader_goods"
	pathDelBuyNPCTime    = "/api/v5/del_buy_npc_time"
	pathBuyNPCGoods      = "/api/v5/buy_npc_goods"
	pathNPCStoreList     = "/api/v5/get_npc_store_list/{npc_id}"
	pathMerchantList     = "/api/v5/get_merchant_store_list"
	pathBuyMerchant      = "/api/v5/buy_merchant_goods"
	pathPrestigeGoods    = "/api/v5/get_prestige_goods"
	pathBuyPrestige      = "/api/v5/buy_prestige_goods"
	pathMattersInfo      = "/api/v5/matters_shop_info"
	pathBuyMatters       = "/api/v5/buy_matters"
	pathDevoteList       = "/api/v5/get_devote_list"
	pathDevoteRefresh    = "/api/v5/get_devote_list_by_yuanbao"
	pathDevotePoint      = "/api/v5/get_devote_point"
	pathAddDevote        = "/api/v5/add_devote_point"
	pathSettleDevote     = "/api/v5/update_menpai_gongxiangdian"
	pathChuanchengDevote = "/api/v5/chuancheng_devote"
	pathClearCanben      = "/api/v5/clear_canben_list"
	pathClearDevote      = "/api/v5/clear_devote_point"

	pathSectMeritStore = "/api/v5/get_sect_merit_store"
	pathBuyMeritGoods  = "/api/v5/buy_merit_goods"
	pathMeritClaim     = "/api/v5/get_merit_goods"
	pathSectExchange   = "/api/v5/get_sect_exchangeStore"
	pathBuySectGoods   = "/api/v5/buy_sect_exchangeGoods"

	pathStorageBox    = "/api/v5/get_storage_box/{npc_id}"
	pathBuyStorage    = "/api/v5/buy_storage_box"
	pathCkitems       = "/api/v5/get_ckitems_list"
	pathMaskList      = "/api/v5/get_mask_list"
	pathMaskRefresh   = "/api/v5/refresh_mask_list"
	pathBuyMaskPiece  = "/api/v5/buy_mask_piece_2"
	pathBuyMaskPiece1 = "/api/v5/buy_mask_piece"
	pathNPCList       = "/api/v5/get_npc_list"
	pathAddNPCRecord  = "/api/v5/add_npc_record/{npc_id}"
	pathHistoryWeap   = "/api/v5/get_history_weapon"
	pathThrowWeapon   = "/api/v5/throw_weapon/{type}"
	pathThrowWeaponI  = "/api/v5/throw_weapon/{type}/{index}"
	pathAddCurrency   = "/api/v5/add_currency"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 实现商店域的官方 HTTP 契约。
type Module struct {
	service         *Service
	resp            officialapi.Responder
	proto           *protocol.Store
	log             *slog.Logger
	production      bool
	rechargeCatalog []map[string]any
}

// New 构造商店模块。依赖由组合根注入; proto 为空时只保留服务, 不挂路由。
func New(
	db *sql.DB,
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) *Module {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		// 内嵌资产是编译期产物, 加载失败是构建缺陷, 不是运行时业务错误。
		panic("shop: loading embedded content: " + err.Error())
	}
	service, err := NewService(roles, economySvc, ledger, NewStore(db), content, log)
	if err != nil {
		panic("shop: constructing service: " + err.Error())
	}
	m := &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Option 调整模块的可选运行参数。
type Option func(*Module)

// WithProduction 注入运行环境判定; 生产环境只放行 uuid 含 fzjhtest 的测试账号。
func WithProduction(production bool) Option {
	return func(m *Module) { m.production = production }
}

// WithLocalRechargeCatalog exposes the catalog for the loopback single-player profile.
func WithLocalRechargeCatalog(catalog []map[string]any) Option {
	return func(m *Module) { m.rechargeCatalog = catalog }
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "shop" }

// Migrations 实现 module.Module; 业务状态在角色档, 这里只有购买审计表。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("shop: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Service 返回商店领域服务, 供活动/邮箱等后续模块复用。
func (m *Module) Service() *Service { return m.service }

// Register 注册官方路由; 协议或依赖未配置时不暴露接口 (不伪造成功)。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil {
		return
	}
	mux.HandleFunc("GET "+pathStoreList2, m.handleStoreList(2))
	mux.HandleFunc("GET "+pathStoreList3, m.handleStoreList(3))
	mux.HandleFunc("GET "+pathStoreList4, m.handleStoreList(4))
	mux.HandleFunc("GET "+pathGetGoods, m.handleGetGoods(false))
	mux.HandleFunc("POST "+pathGetGoods2, m.handleGetGoods(true))
	mux.HandleFunc("POST "+pathBuyGoods2, m.handleBuyGoods("buy_goods_2"))
	mux.HandleFunc("POST "+pathBuyGoods2Item, m.handleBuyGoods("buy_goods_2"))
	mux.HandleFunc("POST "+pathBuyGoods3, m.handleBuyGoods("buy_goods_3"))
	mux.HandleFunc("POST "+pathBuyGoods3Item, m.handleBuyGoods("buy_goods_3"))
	mux.HandleFunc("GET "+pathLimitPackage, m.handleLimitPackage)
	mux.HandleFunc("GET "+pathAppStoreList, m.handleAppStoreList)
	mux.HandleFunc("GET "+pathJhmsDesc, m.handleJhmsDesc)
	mux.HandleFunc("POST "+pathJhmsReward, m.handleJhmsReward)
	mux.HandleFunc("POST "+pathReward2, m.handleReward2)
	mux.HandleFunc("POST "+pathCheckFailTrans2, m.handleCheckFailTransaction)
	mux.HandleFunc("GET "+pathBuyOrderID, m.handleBuyOrderID)
	mux.HandleFunc("POST "+pathOrderID, m.handleOrderID)
	mux.HandleFunc("POST "+pathRollbackOrder, m.handleRollbackOrder)

	mux.HandleFunc("GET "+pathBlackMarket, m.handleBlackMarket)
	mux.HandleFunc("POST "+pathBuyBlack, m.handleBuyBlack)
	mux.HandleFunc("POST "+pathMingbiList, m.handleMingbiList)
	mux.HandleFunc("POST "+pathBuyMingbi, m.handleBuyMingbi)
	mux.HandleFunc("GET "+pathTraderStore, m.handleTraderStore)
	mux.HandleFunc("POST "+pathBuyTrader, m.handleBuyTrader)
	mux.HandleFunc("POST "+pathDelBuyNPCTime, m.handleDelBuyNPCTime)
	mux.HandleFunc("POST "+pathBuyNPCGoods, m.handleBuyNPCGoods)
	mux.HandleFunc("GET "+pathNPCStoreList, m.handleNPCStoreList)
	mux.HandleFunc("POST "+pathMerchantList, m.handleNewMerchantStoreList)
	mux.HandleFunc("POST "+pathBuyMerchant, m.handleBuyMerchantGoods)
	mux.HandleFunc("POST "+pathPrestigeGoods, m.handleNewPrestigeGoods)
	mux.HandleFunc("POST "+pathBuyPrestige, m.handleNewBuyPrestige)
	mux.HandleFunc("POST "+pathMattersInfo, m.handleMattersInfo)
	mux.HandleFunc("POST "+pathBuyMatters, m.handleBuyMatters)
	mux.HandleFunc("POST "+pathDevoteList, m.handleDevoteList(false))
	mux.HandleFunc("POST "+pathDevoteRefresh, m.handleDevoteList(true))
	mux.HandleFunc("GET "+pathDevotePoint, m.handleDevotePoint)
	mux.HandleFunc("POST "+pathAddDevote, m.handleAddDevotePoint)
	mux.HandleFunc("POST "+pathSettleDevote, m.handleSettleDevote)
	mux.HandleFunc("GET "+pathChuanchengDevote, m.handleChuanchengDevote)
	mux.HandleFunc("GET "+pathClearCanben, m.handleClearCanben)
	mux.HandleFunc("GET "+pathClearDevote, m.handleClearDevotePoint)
	mux.HandleFunc("POST "+pathChuanchengDevote, m.handleChuanchengDevote)
	mux.HandleFunc("POST "+pathClearCanben, m.handleClearCanben)
	mux.HandleFunc("POST "+pathClearDevote, m.handleClearDevotePoint)

	mux.HandleFunc("POST "+pathSectMeritStore, m.handleSectMeritStore)
	mux.HandleFunc("POST "+pathBuyMeritGoods, m.handleBuyMeritGoods)
	mux.HandleFunc("POST "+pathMeritClaim, m.handleMeritClaim)
	mux.HandleFunc("POST "+pathSectExchange, m.handleSectExchange)
	mux.HandleFunc("POST "+pathBuySectGoods, m.handleBuySectGoods)

	mux.HandleFunc("GET "+pathStorageBox, m.handleStorageBox)
	mux.HandleFunc("POST "+pathBuyStorage, m.handleBuyStorageBox)
	mux.HandleFunc("POST "+pathCkitems, m.handleCkitems)
	mux.HandleFunc("GET "+pathMaskList, m.handleMaskList)
	mux.HandleFunc("POST "+pathMaskRefresh, m.handleMaskRefresh)
	mux.HandleFunc("POST "+pathBuyMaskPiece, m.handleBuyMaskPiece)
	mux.HandleFunc("POST "+pathBuyMaskPiece1, m.handleBuyMaskPieceLegacy)
	mux.HandleFunc("GET "+pathNPCList, m.handleNPCList)
	mux.HandleFunc("GET "+pathAddNPCRecord, m.handleAddNPCRecord)
	mux.HandleFunc("GET "+pathHistoryWeap, m.handleHistoryWeapon)
	mux.HandleFunc("POST "+pathThrowWeapon, m.handleThrowWeapon)
	mux.HandleFunc("POST "+pathThrowWeaponI, m.handleThrowWeapon)
	mux.HandleFunc("POST "+pathAddCurrency, m.handleAddCurrency)
}

// OfficialPatterns 返回本模块已实现的官方路由, 供 officialapi.InstallAll 跳过 fallback。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET " + pathStoreList2,
		"GET " + pathStoreList3,
		"GET " + pathStoreList4,
		"GET " + pathGetGoods,
		"POST " + pathGetGoods2,
		"POST " + pathBuyGoods2,
		"POST " + pathBuyGoods2Item,
		"POST " + pathBuyGoods3,
		"POST " + pathBuyGoods3Item,
		"GET " + pathLimitPackage,
		"GET " + pathAppStoreList,
		"GET " + pathJhmsDesc,
		"POST " + pathJhmsReward,
		"POST " + pathReward2,
		"POST " + pathCheckFailTrans2,
		"GET " + pathBuyOrderID,
		"POST " + pathOrderID,
		"POST " + pathRollbackOrder,
		"GET " + pathBlackMarket,
		"POST " + pathBuyBlack,
		"POST " + pathMingbiList,
		"POST " + pathBuyMingbi,
		"GET " + pathTraderStore,
		"POST " + pathBuyTrader,
		"POST " + pathDelBuyNPCTime,
		"POST " + pathBuyNPCGoods,
		"GET " + pathNPCStoreList,
		"POST " + pathMerchantList,
		"POST " + pathBuyMerchant,
		"POST " + pathPrestigeGoods,
		"POST " + pathBuyPrestige,
		"POST " + pathMattersInfo,
		"POST " + pathBuyMatters,
		"POST " + pathDevoteList,
		"POST " + pathDevoteRefresh,
		"GET " + pathDevotePoint,
		"POST " + pathAddDevote,
		"POST " + pathSettleDevote,
		"GET " + pathChuanchengDevote,
		"GET " + pathClearCanben,
		"GET " + pathClearDevote,
		"POST " + pathSectMeritStore,
		"POST " + pathBuyMeritGoods,
		"POST " + pathMeritClaim,
		"POST " + pathSectExchange,
		"POST " + pathBuySectGoods,
		"GET " + pathStorageBox,
		"POST " + pathBuyStorage,
		"POST " + pathCkitems,
		"GET " + pathMaskList,
		"POST " + pathMaskRefresh,
		"POST " + pathBuyMaskPiece,
		"POST " + pathBuyMaskPiece1,
		"GET " + pathNPCList,
		"GET " + pathAddNPCRecord,
		"GET " + pathHistoryWeap,
		"POST " + pathThrowWeapon,
		"POST " + pathThrowWeaponI,
		"POST " + pathAddCurrency,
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

// okPayload 用于应答体本身是数组/标量的接口 (如剑冢列表)。
func (m *Module) okPayload(w http.ResponseWriter, r *http.Request, payload any) {
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    payload,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 把领域错误映射成官方 errcode。未预期错误只记日志, 对外回 errcode 3。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrInsufficientCurrency), errors.Is(err, wallet.ErrInsufficientFunds):
		m.resp.Error(w, r, 1, "货币不足")
	case errors.Is(err, ErrOutOfStock):
		m.resp.Error(w, r, 1, "该商品已售罄")
	case errors.Is(err, ErrPurchaseLimit):
		m.resp.Error(w, r, 1, "已达购买上限")
	case errors.Is(err, ErrNotUnlocked):
		m.resp.Error(w, r, 1, "尚未达成兑换条件")
	case errors.Is(err, ErrUnknownItem):
		m.resp.Error(w, r, 1, "商品不存在")
	case errors.Is(err, ErrAlreadyOwned):
		m.resp.Error(w, r, 1, "已经拥有该物品")
	case errors.Is(err, ErrWeaponBuried):
		m.resp.Error(w, r, 1, "当前土堆已埋藏过武器")
	case errors.Is(err, roledata.ErrNotFound):
		m.resp.Error(w, r, 1, "角色存档不存在")
	case errors.Is(err, roledata.ErrInsufficientCurrency), errors.Is(err, roledata.ErrInsufficientItem):
		m.resp.Error(w, r, 1, "货币或物品不足")
	case errors.Is(err, ErrInvalidRequest), errors.Is(err, roledata.ErrInvalidKey):
		m.resp.Error(w, r, 1, "参数错误")
	default:
		m.log.Error("shop request failed", "path", r.URL.Path, "err", err)
		m.resp.Error(w, r, 3, "服务器内部错误")
	}
}
