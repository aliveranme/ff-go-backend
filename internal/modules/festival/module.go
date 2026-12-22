package festival

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Module 实现活动/节日域的官方 HTTP 契约。
type Module struct {
	service    *Service
	resp       officialapi.Responder
	proto      *protocol.Store
	log        *slog.Logger
	production bool
}

// Option 调整模块行为。
type Option func(*options)

type options struct {
	production bool
}

// WithProduction 注入官方 is_production() 标志: 为 true 时 del_activity_cache
// 只对 uuid 头包含 "fzjhtest" 的请求开放, 其余按未注册路由 404。
func WithProduction(production bool) Option {
	return func(o *options) {
		o.production = production
	}
}

// productionDefault 在组合根未注入开关时退回环境变量, 避免测试后门在生产环境裸奔。
func productionDefault() bool { return os.Getenv("FF_ENV") == "prod" }

// New 构造活动模块; proto 为空时只保留服务, 不挂路由。
func New(
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	counter *dataver.Counter,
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
		panic("festival: " + err.Error())
	}
	service, err := NewService(roles, economySvc, ledger, content, counter)
	if err != nil {
		panic("festival: " + err.Error())
	}
	cfg := options{production: productionDefault()}
	for _, opt := range opts {
		opt(&cfg)
	}
	return &Module{
		service:    service,
		resp:       officialapi.NewResponder(proto, log),
		proto:      proto,
		log:        log,
		production: cfg.production,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "festival" }

// Migrations 实现 module.Module: 状态在角色档内, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务供组合根注入钩子与测试使用。
func (m *Module) Service() *Service { return m.service }

type endpoint struct {
	pattern string
	handler http.HandlerFunc
}

// endpoints 逐条照抄 docs/compat/official-routes.json 的方法与路径。
func (m *Module) endpoints() []endpoint {
	return []endpoint{
		{"GET /api/v5/get_login_reward_list/{activity_id}", m.handleLoginRewardList},
		{"POST /api/v5/get_login_reward", m.handleLoginReward},
		{"GET /api/v5/get_login_yuandan_info", m.handleYuandanInfo},
		{"GET /api/v5/get_spring_festival_list", m.handleSpringFestivalList},
		{"GET /api/v5/get_spring_festival_status/{id}", m.handleSpringFestivalStatus},
		{"POST /api/v5/set_login_yuandan_reward", m.handleYuandanClaim},
		{"GET /api/v5/get_spring_new_reward", m.handleSpringInfo},
		{"GET /api/v5/receive_spring_new_reward/{day}", m.handleSpringClaim},
		{"POST /api/v5/get_lottery_list", m.handleLotteryList},
		{"POST /api/v5/do_lottery", m.handleLotteryDraw},
		{"GET /api/v5/get_yuanbao_lottery_list", m.handleYuanbaoList},
		{"GET /api/v5/do_yuanbao_lottery", m.handleYuanbaoDraw},
		{"GET /api/v5/bfmingtie_exchange_spcl", m.handleMingtieExchange},
		{"POST /api/v5/get_diy_goods", m.handleDIYGoods},
		{"GET /api/v5/get_diy_infos", m.handleDIYInfos},
		{"POST /api/v5/buy_diy_goods", m.handleDIYBuy},
		{"POST /api/v5/get_voucher_prize", m.handleVoucherLegacy},
		{"POST /api/v5/get_voucher_prize_2", m.handleVoucher},
		{"GET /api/v5/clean_voucher_record", m.handleCleanVoucher},
		{"GET /api/v5/clean_voucher_record_2", m.handleCleanVoucher2},
		{"GET /api/v5/get_spend_reward_list/{activity_id}", m.handleSpendList},
		{"POST /api/v5/get_spend_reward", m.handleSpendClaim},
		{"POST /api/v5/buy_spend_reward", m.handleSpendBuy},
		{"GET /api/v5/get_total_spend_detail/{activity_id}", m.handleTotalSpendDetail},
		{"POST /api/v5/get_total_spend_award", m.handleTotalSpendClaim},
		{"GET /api/v5/get_yuanbao_plan_gift_list", m.handlePlanList},
		{"POST /api/v5/receive_yuanbao_plan_gift", m.handlePlanClaim},
		{"GET /api/v5/get_yuanbao_consumption_info", m.handleYBConsumeInfo},
		{"POST /api/v5/get_yuanbao_consumption_reward", m.handleYBConsumeClaim},
		{"GET /api/v5/get_zhaocaijinbao_info/{activity_id}", m.handleZhaocaiInfo},
		{"POST /api/v5/get_zhaocaijinbao_reward", m.handleZhaocaiClaim},
		{"GET /api/v5/get_waking_dream_info", m.handleWakingInfo},
		{"POST /api/v5/get_waking_dream_reward", m.handleWakingClaim},
		{"POST /api/v5/unlock_waking_dream_pay_reward", m.handleWakingUnlock},
		{"POST /api/v5/get_practice_skill_reward_list", m.handlePracticeList},
		{"POST /api/v5/get_practice_skill_reward", m.handlePracticeClaim},
		{"POST /api/v5/unlock_practice_skill_reward", m.handlePracticeUnlock},
		{"POST /api/v5/get_wumen_trial_info", m.handleWumenInfo},
		{"POST /api/v5/get_wumen_trial_reward", m.handleWumenClaim},
		{"GET /api/v5/get_smithy_info", m.handleSmithyInfo},
		{"POST /api/v5/get_smithy_reward", m.handleSmithyClaim},
		{"POST /api/v5/get_lucky_goods", m.handleLuckyGoods},
		{"POST /api/v5/buy_lucky_goods", m.handleLuckyBuy},
		{"POST /api/v5/exchange_lucky_point", m.handleLuckyExchange},
		{"GET /api/v5/get_anniversary_login_list", m.handleAnnivLoginList},
		{"POST /api/v5/get_anniversary_login_reward", m.handleAnnivLoginClaim},
		{"GET /api/v5/get_anniversary_reward_list", m.handleAnnivRewardList},
		{"POST /api/v5/get_anniversary_reward", m.handleAnnivRewardClaim},
		{"POST /api/v5/get_qixi_task_info", m.handleQixiInfo},
		{"POST /api/v5/take_qixi_task", m.handleQixiTake},
		{"POST /api/v5/finish_qixi_task", m.handleQixiFinish},
		{"GET /api/v5/get_qixi_board", m.handleQixiBoard},
		{"POST /api/v5/get_qixi_reward", m.handleQixiReward},
		{"GET /api/v5/get_all_type_point", m.handleAllTypePoint},
		{"POST /api/v5/personal_boat_msg", m.handlePersonalBoat},
		{"GET /api/v5/get_boat_board/{type}", m.handleBoatBoard},
		{"POST /api/v5/get_boat_reward", m.handleBoatReward},
		{"GET /api/v5/get_duanwu_reward_notice/{type}", m.handleDuanwuNotice},
		{"POST /api/v5/expel_nian", m.handleExpelNian},
		{"POST /api/v5/get_expel_reward", m.handleExpelReward},
		{"GET /api/v5/get_egg_challenge_info", m.handleEggInfo},
		{"POST /api/v5/add_egg_challenge_times", m.handleEggAdd},
		{"GET /api/v5/get_activity_calendar", m.handleCalendar},
		{"POST /api/v5/get_game_activity/{id}", m.handleGameActivity},
		{"GET /api/v5/get_xianshilibao_gift_list", m.handleXianshiLegacy},
		{"GET /api/v5/get_xianshilibao_gift_list_2", m.handleXianshiPoints},
		{"POST /api/v5/get_newdaily_lists", m.handleNewDailyList},
		{"POST /api/v5/get_newdaily_award", m.handleNewDailyClaim},
		{"GET /api/v5/get_share_link", m.handleShareLink},
		{"GET /api/v5/do_share", m.handleShare},
		{"POST /api/v5/get_yueka_times", m.handleYuekaTimes},
		{"POST /api/v5/give_yueka_days", m.handleYuekaGive},
		{"POST /api/v5/get_user_info", m.handleUserInfo},
		{"POST /api/v5/save_user_info", m.handleSaveUserInfo},
		{"GET /api/v5/get_user_upload_info", m.handleUserUploadInfo},
		{"POST /api/v5/get_shop_info", m.handleShopInfo},
		{"POST /api/v5/get_answer_status", m.handleAnswerStatus},
		{"POST /api/v5/set_answer_status", m.handleAnswerSet},
		{"POST /api/v5/test_delete_answer_data", m.handleTestDeleteAnswerData},
		{"GET /api/v5/del_activity_cache", m.handleDelActivityCache},
		{"GET /api/v5/get_jhsanyou_list", m.handleJHSanyouList},
		{"POST /api/v5/vote_to_jhsanyou", m.handleJHSanyouVote},
		{"GET /api/v5/test_delete_my_point", m.handleTestDeleteMyPoint},
		{"GET /api/v5/test_gen_all_point", m.handleTestGenAllPoint},
	}
}

// Register 注册官方路由; 协议未配置时不暴露接口 (不伪造成功)。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil {
		return
	}
	for _, ep := range m.endpoints() {
		mux.HandleFunc(ep.pattern, ep.handler)
	}
	// 任务约定把测试后门登记为 POST; 官方 routes.php 是 GET。两种方法走同一实现,
	// 但 OfficialPatterns 只报告官方方法, 路由清单仍与 official-routes.json 对齐。
	mux.HandleFunc("POST /api/v5/del_activity_cache", m.handleDelActivityCache)
	mux.HandleFunc("POST /api/v5/clean_voucher_record", m.handleCleanVoucher)
	mux.HandleFunc("POST /api/v5/clean_voucher_record_2", m.handleCleanVoucher2)
	// 官方老兑换码路由是 POST, 任务清单写 GET; 两种方法走同一实现。
	mux.HandleFunc("GET /api/v5/get_voucher_prize", m.handleVoucherLegacy)
}

// OfficialPatterns 告知 fallback 这些端点已由本模块实现。
func (m *Module) OfficialPatterns() []string {
	eps := m.endpoints()
	out := make([]string, 0, len(eps))
	for _, ep := range eps {
		out = append(out, ep.pattern)
	}
	return out
}

// call 是一次官方请求的入参视图 (正文 + query + path)。
type call struct {
	account string
	userID  int64
	params  map[string]any
	request *http.Request
}

func (m *Module) newCall(r *http.Request) (*call, error) {
	userID := officialapi.UserID(r)
	if userID <= 0 {
		return nil, fail("缺少角色标识")
	}
	params := map[string]any{}
	if body, err := m.resp.Decode(r); err == nil && len(body) > 0 {
		var decoded map[string]any
		if json.Unmarshal(body, &decoded) == nil {
			for key, value := range decoded {
				params[key] = value
			}
		}
	}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			if _, exists := params[key]; !exists {
				params[key] = values[0]
			}
		}
	}
	return &call{
		account: officialapi.AccountID(r),
		userID:  userID,
		params:  params,
		request: r,
	}, nil
}

// integer 读整数参数: 正文/query 优先, 其次 URL 尾段。
func (c *call) integer(name string, fallback int64) int64 {
	if value, ok := c.params[name]; ok {
		if parsed, ok := toInt64(value); ok {
			return parsed
		}
	}
	if value := c.request.PathValue(name); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

// text 读字符串参数: 正文/query 优先, 其次 URL 尾段。
func (c *call) text(name, fallback string) string {
	if value, ok := c.params[name]; ok {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				return typed
			}
		case json.Number:
			return typed.String()
		case float64:
			return strconv.FormatInt(int64(typed), 10)
		}
	}
	if value := c.request.PathValue(name); value != "" {
		return value
	}
	return fallback
}

func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			asFloat, floatErr := typed.Float64()
			if floatErr != nil {
				return 0, false
			}
			return int64(asFloat), true
		}
		return parsed, true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
			return parsed, true
		}
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return int64(parsed), true
		}
	}
	return 0, false
}

// invoke 统一处理入参解析、业务错误与加密应答。
func (m *Module) invoke(w http.ResponseWriter, r *http.Request, fn func(*call) (any, error)) {
	c, err := m.newCall(r)
	if err != nil {
		code, message := reason(err)
		m.resp.Error(w, r, code, message)
		return
	}
	data, err := fn(c)
	if err != nil {
		code, message := reason(err)
		if code == 1 && message == "活动数据异常" {
			m.log.Error("festival request failed", "path", r.URL.Path, "err", err)
		}
		m.resp.Error(w, r, code, message)
		return
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}
