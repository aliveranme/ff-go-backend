package economy

import (
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (docs/compat/official-routes.json)。add_currency_by_type 客户端直连
// /api/v5/add_currency_by_type, 但不在官方 PHP 路由表里, 这里照样实现并登记。
const (
	pathGetItemCount        = "/api/v5/getItemCount"
	pathGetItemMap          = "/api/v5/getItemMap"
	pathAddItemCount        = "/api/v5/addItemCount"
	pathRefreshItemMapCache = "/api/v5/refreshItemMapCache"
	pathViewCurrency        = "/api/v5/view_currency_by_type"
	pathUpdateCurrency      = "/api/v5/update_currency_by_type"
	pathAddCurrencyByType   = "/api/v5/add_currency_by_type"
	pathAddCurrencyNumber   = "/api/v5/add_currency_number"

	// 客户端使用/兑换/背包/仓库路由 (官方 routes.php + Python 同名端点)。
	pathUseItem             = "/api/v5/useItem"
	pathUseShopGoods        = "/api/v5/use_shop_goods/{itemId}"
	pathUseShopGoods2       = "/api/v5/use_shop_goods_2/{itemId}"
	pathCheckGoodsValid     = "/api/v5/check_goods_valid"
	pathServerResourceCount = "/api/v5/get_server_resource_count"
	pathSpecialItemExchange = "/api/v5/special_item_exchange"
	pathConsumeSpecialProps = "/api/v5/consume_special_props"
	pathUpgradeUserBag      = "/api/v5/upgrade_user_bag"
	pathBeputCkitems        = "/api/v5/beput_ckitems"
	pathOutgoingCkitems     = "/api/v5/outgoing_ckitems"
	pathDelCkitems          = "/api/v5/del_ckitems"
	pathExchangeYinpiao     = "/api/v5/exchange_yinpiao"
)

// Module 实现物品/货币子集的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

var _ module.Module = (*Module)(nil)

// New 构造经济模块。依赖由组合根注入; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, ledger *wallet.Ledger, proto *protocol.Store, log *slog.Logger) *Module {
	if log == nil {
		log = slog.Default()
	}
	return &Module{
		service: NewService(roles, ledger),
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "economy" }

// Migrations 实现 module.Module; 物品/货币都存角色档, 无需独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 注册官方路由; 协议或账本未配置时不暴露接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || !m.service.ready() {
		return
	}
	mux.HandleFunc("POST "+pathGetItemCount, m.handleGetItemCount)
	mux.HandleFunc("POST "+pathGetItemMap, m.handleGetItemMap)
	mux.HandleFunc("POST "+pathAddItemCount, m.handleAddItemCount)
	mux.HandleFunc("POST "+pathRefreshItemMapCache, m.handleRefreshItemMapCache)
	mux.HandleFunc("POST "+pathViewCurrency, m.handleViewCurrency)
	mux.HandleFunc("POST "+pathUpdateCurrency, m.handleUpdateCurrency)
	mux.HandleFunc("POST "+pathAddCurrencyByType, m.handleAddCurrencyByType)
	mux.HandleFunc("POST "+pathAddCurrencyNumber, m.handleAddCurrencyNumber)
	mux.HandleFunc("POST "+pathUseItem, m.handleUseItem)
	mux.HandleFunc("GET "+pathUseShopGoods, m.handleUseShopGoods)
	mux.HandleFunc("GET "+pathUseShopGoods2, m.handleUseShopGoods)
	mux.HandleFunc("POST "+pathCheckGoodsValid, m.handleCheckGoodsValid)
	mux.HandleFunc("POST "+pathServerResourceCount, m.handleServerResourceCount)
	mux.HandleFunc("POST "+pathSpecialItemExchange, m.handleSpecialItemExchange)
	mux.HandleFunc("POST "+pathConsumeSpecialProps, m.handleConsumeSpecialProps)
	mux.HandleFunc("POST "+pathUpgradeUserBag, m.handleUpgradeUserBag)
	mux.HandleFunc("POST "+pathBeputCkitems, m.handleBeputCkitems)
	mux.HandleFunc("POST "+pathOutgoingCkitems, m.handleOutgoingCkitems)
	mux.HandleFunc("POST "+pathDelCkitems, m.handleDelCkitems)
	mux.HandleFunc("POST "+pathExchangeYinpiao, m.handleExchangeYinpiao)
}

// OfficialPatterns 返回本模块已实现的官方路由, 供 officialapi.InstallAll 跳过 fallback。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathGetItemCount,
		"POST " + pathGetItemMap,
		"POST " + pathAddItemCount,
		"POST " + pathRefreshItemMapCache,
		"POST " + pathViewCurrency,
		"POST " + pathUpdateCurrency,
		"POST " + pathAddCurrencyByType,
		"POST " + pathAddCurrencyNumber,
		"POST " + pathUseItem,
		"GET " + pathUseShopGoods,
		"GET " + pathUseShopGoods2,
		"POST " + pathCheckGoodsValid,
		"POST " + pathServerResourceCount,
		"POST " + pathSpecialItemExchange,
		"POST " + pathConsumeSpecialProps,
		"POST " + pathUpgradeUserBag,
		"POST " + pathBeputCkitems,
		"POST " + pathOutgoingCkitems,
		"POST " + pathDelCkitems,
		"POST " + pathExchangeYinpiao,
	}
}

// Service 返回经济领域服务, 供商店/活动等后续模块复用。
func (m *Module) Service() *Service { return m.service }
