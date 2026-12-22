package activity

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/mailbox"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (docs/compat/official-routes.json): 方法与路径逐条照抄路由表。
const (
	pathLotteryList    = "GET /api/v5/get_lottery_treasure_list/{activity_id}"
	pathLotteryBuy     = "POST /api/v5/buy_lottery_treasure_currency"
	pathLotteryDraw    = "POST /api/v5/lottery_treasure_result"
	pathLotteryClaim   = "POST /api/v5/lottery_treasure_reward"
	pathMingwuList     = "GET /api/v5/get_mingwu_lottery_list"
	pathMingrenList    = "GET /api/v5/get_mingren_lottery_list"
	pathMingwuDraw     = "GET /api/v5/do_mingwu_lottery/{times}"
	pathMingrenDraw    = "GET /api/v5/do_mingren_lottery/{times}"
	pathDetectGoods    = "POST /api/v5/detection_goods"
	pathEmploy         = "POST /api/v5/employ_materials"
	pathSutraList      = "POST /api/v5/get_sutra_pavilion_list"
	pathSutraGoods     = "POST /api/v5/get_sutra_pavilion_goods"
	pathSutraBuy       = "POST /api/v5/buy_sutra_pavilion_goods"
	pathTreasuryInfo   = "POST /api/v5/get_treasury_info"
	pathTreasuryDraw   = "POST /api/v5/treasury_lottery"
	pathTreasuryClaim  = "POST /api/v5/get_treasury_reward"
	pathTreasuryNext   = "GET /api/v5/enter_next_treasury"
	pathTrainingList   = "POST /api/v5/get_training_task_list"
	pathDanqingInfo    = "POST /api/v5/get_danqing_pavilion_info"
	pathDanqingClaim   = "POST /api/v5/get_danqing_pavilion_reward"
	pathDanqingBuy     = "POST /api/v5/exchange_danqing_pavilion_item"
	pathDailyList      = "GET /api/v5/get_daily_task_list"
	pathDailyClaim     = "POST /api/v5/get_daily_task_reward"
	pathDailyPoint     = "POST /api/v5/add_daily_task_point"
	pathToastList      = "GET /api/v5/get_toast_reward_list"
	pathToastClaim     = "POST /api/v5/get_toast_reward"
	pathToastDrink     = "POST /api/v5/toast_qian"
	pathSachetList     = "GET /api/v5/get_sachet_attic_new_list/{activity_id}"
	pathSachetExchange = "POST /api/v5/exchange_award_to_sachet_new"
	pathCuilianList    = "POST /api/v5/get_cuiLianCaiLiao_store_list"
	pathCuilianBuy     = "POST /api/v5/buy_cuiLianCaiLiao_store_goods"
	pathCuilianRedeem  = "POST /api/v5/exchange_cuiLianCaiLiao_store_integral"
	pathCuilianClaim   = "POST /api/v5/get_cuiLianCaiLiao_store_reward"
	pathFistShopInfo   = "GET /api/v5/get_fistFootShop_info"
	pathFistShopCost   = "POST /api/v5/set_fistFootShop_dailyCost"
	pathFistShopDaily  = "POST /api/v5/buy_fistFootShop_dailyGoods"
	pathFistShopOffer  = "POST /api/v5/buy_fistFootShop_specialOffer"
	pathLuckList       = "POST /api/v5/get_luck_box_list"
	pathNianList       = "GET /api/v5/get_expel_reward_list"
	pathSpendPlanList  = "GET /api/v5/get_spend_plan_gift_list/{action}"
	pathSpendPlanClaim = "POST /api/v5/receive_spend_plan_gift_list/{action}"
)

// Module 实现活动域的官方 HTTP 契约。
type Module struct {
	service  *Service
	resp     officialapi.Responder
	proto    *protocol.Store
	log      *slog.Logger
	versions *dataver.Counter
}

// New 构造活动模块。依赖由组合根注入; proto 为空时只保留服务, 不挂路由。
func New(
	roles *roledata.Service,
	ledger *wallet.Ledger,
	mail *mailbox.Service,
	proto *protocol.Store,
	versions *dataver.Counter,
	log *slog.Logger,
) (*Module, error) {
	if roles == nil {
		return nil, errors.New("activity: roledata service is required")
	}
	if ledger == nil {
		return nil, errors.New("activity: wallet ledger is required")
	}
	if log == nil {
		log = slog.Default()
	}
	if versions == nil {
		versions = dataver.New(0)
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	service, err := NewService(roles, ledger, mail, content, log)
	if err != nil {
		return nil, err
	}
	return &Module{
		service:  service,
		resp:     officialapi.NewResponder(proto, log),
		proto:    proto,
		log:      log,
		versions: versions,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "activity" }

// Migrations 实现 module.Module：状态在角色档内，无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 返回领域服务，供 GM/其他模块复用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 40 条官方活动接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathLotteryList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.LotteryList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathLotteryBuy, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.BuyLotteryCurrency(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathLotteryDraw, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.LotteryDraw(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathLotteryClaim, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.LotteryClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathMingwuList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.MingwuList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), false, p)
	}))
	mux.HandleFunc(pathMingrenList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.MingwuList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), true, p)
	}))
	mux.HandleFunc(pathMingwuDraw, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.MingwuDraw(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), false, p)
	}))
	mux.HandleFunc(pathMingrenDraw, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.MingwuDraw(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), true, p)
	}))
	mux.HandleFunc(pathDetectGoods, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DetectGoods(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathEmploy, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.EmployMaterials(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSutraList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SutraList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSutraGoods, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SutraClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSutraBuy, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SutraBuy(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathTreasuryInfo, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.TreasuryInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathTreasuryDraw, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.TreasuryDraw(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathTreasuryClaim, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.TreasuryClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathTreasuryNext, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.TreasuryNext(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathTrainingList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.TrainingList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDanqingInfo, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DanqingInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDanqingClaim, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DanqingClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDanqingBuy, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DanqingExchange(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDailyList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DailyList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDailyClaim, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DailyClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathDailyPoint, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.DailyAddPoint(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathToastList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.ToastList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathToastClaim, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.ToastClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathToastDrink, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.ToastDrink(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSachetList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SachetList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSachetExchange, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SachetExchange(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathCuilianList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.CuilianList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathCuilianBuy, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.CuilianBuy(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathCuilianRedeem, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.CuilianExchange(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathCuilianClaim, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.CuilianClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathFistShopInfo, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.FistShopInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathFistShopCost, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.FistShopSetCost(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathFistShopDaily, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.FistShopBuyDaily(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathFistShopOffer, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.FistShopBuySpecial(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathLuckList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.LuckList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathNianList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.NianList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSpendPlanList, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SpendPlanList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
	mux.HandleFunc(pathSpendPlanClaim, m.endpoint(func(r *http.Request, p map[string]any) (map[string]any, error) {
		return m.service.SpendPlanClaim(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), p)
	}))
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathLotteryList, pathLotteryBuy, pathLotteryDraw, pathLotteryClaim,
		pathMingwuList, pathMingrenList, pathMingwuDraw, pathMingrenDraw,
		pathDetectGoods, pathEmploy,
		pathSutraList, pathSutraGoods, pathSutraBuy,
		pathTreasuryInfo, pathTreasuryDraw, pathTreasuryClaim, pathTreasuryNext,
		pathTrainingList,
		pathDanqingInfo, pathDanqingClaim, pathDanqingBuy,
		pathDailyList, pathDailyClaim, pathDailyPoint,
		pathToastList, pathToastClaim, pathToastDrink,
		pathSachetList,
		pathSachetExchange,
		pathCuilianList, pathCuilianBuy, pathCuilianRedeem, pathCuilianClaim,
		pathFistShopInfo, pathFistShopCost, pathFistShopDaily, pathFistShopOffer,
		pathLuckList, pathNianList, pathSpendPlanList, pathSpendPlanClaim,
	}
}

var _ module.Module = (*Module)(nil)

// endpoint 统一解密请求、合并参数并映射业务错误。
func (m *Module) endpoint(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		data, err := fn(r, m.params(r, body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, data)
	}
}

// decodeBody 解出官方请求体（FZJH03 解密 + 本地探针明文回退）。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, failf(codeBusiness, ErrInvalidRequest, "请求解析失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	var body map[string]any
	if err := json.Unmarshal(plain, &body); err != nil {
		return nil, failf(codeBusiness, ErrInvalidRequest, "请求 JSON 无效")
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// params 合并 query、body 与路径参数（路径参数优先级最高）。
func (m *Module) params(r *http.Request, body map[string]any) map[string]any {
	out := make(map[string]any, len(body)+4)
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	for key, value := range body {
		out[key] = value
	}
	for _, key := range []string{"activity_id", "action", "times"} {
		if value := r.PathValue(key); value != "" {
			out[key] = value
		}
	}
	return out
}

// ok 写出成功应答；缺少 dataVer 时补进程级单调版本号。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if _, exists := data["dataVer"]; !exists {
		data["dataVer"] = m.versions.Next()
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 把领域错误映射成官方 errcode; 未预期错误只记日志, 对外回 errcode 3。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, codeBusiness, "角色存档不存在")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	code, message := faultCode(err)
	if code == codeInternal {
		m.log.Error("activity request failed", "path", r.URL.Path, "err", err)
		message = "服务器内部错误"
	}
	m.resp.Error(w, r, code, message)
}
