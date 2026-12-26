package gm

import (
	"context"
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

// 官方路由 (docs/compat/official-routes.json)。方法/路径逐条照表; 两个可选段
// 路由同时登记展开后的两个 pattern。
const (
	methodPost = http.MethodPost
	methodGet  = http.MethodGet

	pathTestCurrency            = "/api/v5/test_currency"
	pathTestCurrencyClear       = "/api/v5/test_currency_clear"
	pathAddMartialCurrency      = "/api/v5/test_add_martial_currency"
	pathAddZhaoCurrency         = "/api/v5/test_add_zhao_currency"
	pathAddZhaoNum              = "/api/v5/test_add_zhaoNum"
	pathChongzhi                = "/api/v5/test_chongzhi/{type}"
	pathChongzhiKey             = "/api/v5/test_chongzhi/{type}/{key}"
	pathUpdateTask              = "/api/v5/test_update_task"
	pathResetTask               = "/api/v5/test_reset_task/{type}"
	pathGetHangTask             = "/api/v5/test_get_hang_task"
	pathUpdateHangTask          = "/api/v5/test_update_hang_task"
	pathUpdateUserFamily        = "/api/v5/test_update_user_family"
	pathRemoveMenpaiTeam        = "/api/v5/test_remove_menpai_team"
	pathSectBuildAction         = "/api/v5/test_sect_build_action"
	pathResetSectGuidance       = "/api/v5/test_reset_sect_guidance"
	pathUpdateBuildingDegree    = "/api/v5/test_update_building_degree"
	pathUpdateYashi             = "/api/v5/test_update_yashi"
	pathRevertAnecdote          = "/api/v5/test_revert_anecdote"
	pathClearBook               = "/api/v5/test_clear_book"
	pathDeleteBook              = "/api/v5/test_delete_book"
	pathDeleteBookDayLimit      = "/api/v5/delete_book_dayLimit"
	pathExchangeGoods           = "/api/v5/test_exchange_goods"
	pathOtherSkill              = "/api/v5/test_other_skill"
	pathReceiveAnniversary      = "/api/v5/test_receive_anniversary_reward/{date}"
	pathResetMyReward           = "/api/v5/test_reset_my_reward"
	pathSetMeridianTalentPage   = "/api/v5/test_set_meridian_talent_page"
	pathSpendPlan               = "/api/v5/test_spend_plan/{action}/{type}"
	pathSpendPlanVal            = "/api/v5/test_spend_plan/{action}/{type}/{val}"
	pathWish                    = "/api/v5/test_wish/{type}"
	pathModifyQixiCtime         = "/api/v5/modify_qixi_ctime/{num}"
	pathDeleteInitialMeirongwan = "/api/v5/test_delete_initial_meirongwan"
	pathDeleteAllUIThemes       = "/api/v5/test_delete_all_ui_themes"
	pathDeleteAllData           = "/api/v5/delete_all_data"
	pathDeleteUserPoint         = "/api/v5/delete_user_point"
	pathDeleteCiguanRedis       = "/api/v5/delete_ciguan_redis"
	pathDeleteFondDreamRole     = "/api/v5/delete_fond_dream_role"
	pathResetDailyRecord        = "/api/v5/resetDailyRecord/{type}"
	pathCrontabCountZhengji     = "/api/v5/crontab_count_zhengji"
	pathCrontabGenExamReward    = "/api/v5/crontab_gen_exam_reward/{type}"

	// 客户端已上线但不在官方 PHP 路由表里的扩展路径。仍按官方风格注册并
	// 在 doc.go 标注 extension; 不进入 OfficialPatterns。
	pathUnlockSelfSkillStyles = "/api/v5/test_unlock_all_selfskill_style"
	pathMaxSelfSkillZhaos     = "/api/v5/test_max_selfskill_zhaos"
	pathFillSelfSkillZhaos    = "/api/v5/test_fill_selfskill_zhaos"
	pathSetSelfSkillQuality   = "/api/v5/test_set_selfskill_quality"
	pathGetFistTask           = "/api/v5/test_get_fist_task"
	pathUpdateFistTask        = "/api/v5/test_update_fist_task"
	pathGMFistAll             = "/api/v5/gm_fist_all"
	pathYueka                 = "/api/v5/test_yueka"
	pathDeleteUserPointRank   = "/api/v5/delete_user_point_rank"
	pathGMXinShenMax          = "/api/v5/gm_xinshen_max"
	pathGMMeridianAll         = "/api/v5/gm_meridian_all"
	pathGMShenbingLimit       = "/api/v5/gm_shenbing_limit"
	pathGMShenbingWeight      = "/api/v5/gm_shenbing_weight"
)

// Module 实现官方 GM/测试接口子集。
type Module struct {
	service    *Service
	resp       officialapi.Responder
	proto      *protocol.Store
	log        *slog.Logger
	production bool
	allowAll   bool
	disabled   bool
}

var _ module.Module = (*Module)(nil)

// Option 调整 GM 模块行为。
type Option func(*options)

type options struct {
	production bool
	allowAll   bool
	disabled   bool
	now        func() int64
	themeReset func(context.Context, string) error
}

// WithProduction 注入运行环境判定: true 时只有 uuid 头含 "fzjhtest" 才放行。
// 官方为 is_production(); 组合根用 cfg.IsProduction() 注入, 缺省按非生产处理。
func WithProduction(production bool) Option {
	return func(o *options) { o.production = production }
}

// WithAllowAll 放行全部 GM 请求（单机/自用部署），仍保留官方路由本身。
func WithAllowAll(allowAll bool) Option {
	return func(o *options) { o.allowAll = allowAll }
}

// WithDisabled 让全部 GM 路由返回 404（生产环境可选择完全关闭）。
func WithDisabled(disabled bool) Option {
	return func(o *options) { o.disabled = disabled }
}

// WithThemeReset 注入账号皮肤账重置回调（GM 清空皮肤时同步删除 inheritskin_theme）。
func WithThemeReset(fn func(context.Context, string) error) Option {
	return func(o *options) { o.themeReset = fn }
}

// WithClock 注入秒级时钟, 供测试固定时间。
func WithClock(now func() int64) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// New 构造 GM 模块。proto 为空时不挂路由。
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
	cfg := options{now: func() int64 { return defaultNow() }}
	for _, opt := range opts {
		opt(&cfg)
	}
	svc := newService(roles, economySvc, ledger, counter, log)
	svc.now = cfg.now
	svc.themeReset = cfg.themeReset
	return &Module{
		service:    svc,
		resp:       officialapi.NewResponder(proto, log),
		proto:      proto,
		log:        log,
		production: cfg.production,
		allowAll:   cfg.allowAll,
		disabled:   cfg.disabled,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "gm" }

// Migrations 实现 module.Module; GM 状态全部写角色档/钱包, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

type route struct {
	method  string
	pattern string
	handler http.HandlerFunc
}

// routes 返回全部挂载点。method 与 pattern 分开保存以兼容 ServeMux "METHOD PATH"。
func (m *Module) routes() []route {
	return []route{
		{methodPost, pathTestCurrency, m.handleTestCurrency},
		{methodPost, pathTestCurrencyClear, m.handleTestCurrencyClear},
		{methodPost, pathAddMartialCurrency, m.handleAddMartialCurrency},
		{methodGet, pathAddZhaoCurrency, m.handleAddZhaoCurrency},
		{methodPost, pathAddZhaoNum, m.handleAddZhaoNum},
		{methodGet, pathChongzhi, m.handleChongzhi},
		{methodGet, pathChongzhiKey, m.handleChongzhi},
		{methodPost, pathUpdateTask, m.handleUpdateTask},
		{methodGet, pathResetTask, m.handleResetTask},
		{methodPost, pathGetHangTask, m.handleGetHangTask},
		{methodPost, pathUpdateHangTask, m.handleUpdateHangTask},
		{methodPost, pathUpdateUserFamily, m.handleUpdateUserFamily},
		{methodGet, pathRemoveMenpaiTeam, m.handleRemoveMenpaiTeam},
		{methodPost, pathSectBuildAction, m.handleSectBuildAction},
		{methodGet, pathResetSectGuidance, m.handleResetSectGuidance},
		{methodPost, pathUpdateBuildingDegree, m.handleUpdateBuildingDegree},
		{methodPost, pathUpdateYashi, m.handleUpdateYashi},
		{methodGet, pathRevertAnecdote, m.handleRevertAnecdote},
		{methodPost, pathClearBook, m.handleClearBook},
		{methodPost, pathDeleteBook, m.handleDeleteBook},
		{methodGet, pathDeleteBookDayLimit, m.handleDeleteBookDayLimit},
		{methodPost, pathExchangeGoods, m.handleExchangeGoods},
		{methodPost, pathOtherSkill, m.handleOtherSkill},
		{methodGet, pathReceiveAnniversary, m.handleReceiveAnniversary},
		{methodGet, pathResetMyReward, m.handleResetMyReward},
		{methodPost, pathSetMeridianTalentPage, m.handleSetMeridianTalentPage},
		{methodGet, pathSpendPlan, m.handleSpendPlan},
		{methodGet, pathSpendPlanVal, m.handleSpendPlan},
		{methodGet, pathWish, m.handleWish},
		{methodGet, pathModifyQixiCtime, m.handleModifyQixiCtime},
		{methodGet, pathDeleteInitialMeirongwan, m.handleDeleteInitialMeirongwan},
		{methodGet, pathDeleteAllUIThemes, m.handleDeleteAllUIThemes},
		{methodGet, pathDeleteAllData, m.handleDeleteAllData},
		{methodGet, pathDeleteUserPoint, m.handleDeleteUserPoint},
		{methodGet, pathDeleteCiguanRedis, m.handleDeleteCiguanRedis},
		{methodGet, pathDeleteFondDreamRole, m.handleDeleteFondDreamRole},
		{methodGet, pathResetDailyRecord, m.handleResetDailyRecord},
		{methodGet, pathCrontabCountZhengji, m.handleCrontabCountZhengji},
		{methodGet, pathCrontabGenExamReward, m.handleCrontabGenExamReward},

		// 扩展路径 (不在官方路由表)。
		{methodPost, pathUnlockSelfSkillStyles, m.handleUnlockSelfSkillStyles},
		{methodPost, pathMaxSelfSkillZhaos, m.handleMaxSelfSkillZhaos},
		{methodPost, pathFillSelfSkillZhaos, m.handleFillSelfSkillZhaos},
		{methodPost, pathSetSelfSkillQuality, m.handleSetSelfSkillQuality},
		{methodPost, pathGetFistTask, m.handleGetFistTask},
		{methodPost, pathUpdateFistTask, m.handleUpdateFistTask},
		{methodPost, pathGMFistAll, m.handleGMFistAll},
		{methodGet, pathYueka, m.handleYueka},
		{methodGet, pathDeleteUserPointRank, m.handleDeleteUserPointRank},
		{methodPost, pathGMXinShenMax, m.handleGMXinShenMax},
		{methodPost, pathGMMeridianAll, m.handleGMMeridianAll},
		{methodPost, pathGMShenbingLimit, m.handleGMShenbingLimit},
		{methodPost, pathGMShenbingWeight, m.handleGMShenbingWeight},
	}
}

// Register 挂载全部 GM 路由; 协议未配置时不暴露接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || !m.service.ready() {
		return
	}
	for _, r := range m.routes() {
		mux.HandleFunc(r.method+" "+r.pattern, m.guard(r.handler))
	}
}

// OfficialPatterns 返回本模块已实现的官方路由 (method+pattern), 供
// officialapi.InstallAll 跳过 fallback。扩展路径不在其中。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathTestCurrency,
		"POST " + pathTestCurrencyClear,
		"POST " + pathAddMartialCurrency,
		"GET " + pathAddZhaoCurrency,
		"POST " + pathAddZhaoNum,
		"GET " + pathChongzhi,
		"GET " + pathChongzhiKey,
		"POST " + pathUpdateTask,
		"GET " + pathResetTask,
		"POST " + pathGetHangTask,
		"POST " + pathUpdateHangTask,
		"POST " + pathUpdateUserFamily,
		"GET " + pathRemoveMenpaiTeam,
		"POST " + pathSectBuildAction,
		"GET " + pathResetSectGuidance,
		"POST " + pathUpdateBuildingDegree,
		"POST " + pathUpdateYashi,
		"GET " + pathRevertAnecdote,
		"POST " + pathClearBook,
		"POST " + pathDeleteBook,
		"GET " + pathDeleteBookDayLimit,
		"POST " + pathExchangeGoods,
		"POST " + pathOtherSkill,
		"GET " + pathReceiveAnniversary,
		"GET " + pathResetMyReward,
		"POST " + pathSetMeridianTalentPage,
		"GET " + pathSpendPlan,
		"GET " + pathSpendPlanVal,
		"GET " + pathWish,
		"GET " + pathModifyQixiCtime,
		"GET " + pathDeleteInitialMeirongwan,
		"GET " + pathDeleteAllUIThemes,
		"GET " + pathDeleteAllData,
		"GET " + pathDeleteUserPoint,
		"GET " + pathDeleteCiguanRedis,
		"GET " + pathDeleteFondDreamRole,
		"GET " + pathResetDailyRecord,
		"GET " + pathCrontabCountZhengji,
		"GET " + pathCrontabGenExamReward,
	}
}

// Service 返回 GM 领域服务。
func (m *Module) Service() *Service { return m.service }
