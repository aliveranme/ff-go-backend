// Package inheritskin implements the official inherit/rebirth, UI skin (苍黄翻复),
// attribute washing, self-created-wuxue props, wuxue recording and 地宫古迹 task
// endpoints.
//
// 官方路由逐条来自 routes.php; 已由其它模块接管的路径在这里跳过 (见 doc.go)。
package inheritskin

import (
	"database/sql"
	"embed"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/saves"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (docs/compat/official-routes.json, 方法与路径逐条照抄)。
const (
	pathCanInherit     = "/api/v5/canInherit"
	pathCreateNextRole = "/api/v5/createNextRoleTask"
	pathFinishNextRole = "/api/v5/finishNextRoleTask"
	pathChuanchenInfo  = "/api/v5/get_chuanchen_user_info"
	pathOtherSkills    = "/api/v5/get_other_skills"
	pathStudySkill     = "/api/v5/study_other_skill"

	pathThemeList  = "/api/v5/get_ui_theme_list"
	pathBuyTheme   = "/api/v5/buy_ui_theme/{uiId}"
	pathUseTheme   = "/api/v5/use_ui_theme/{uiId}"
	pathAttrTimes  = "/api/v5/get_attribute_times"
	pathAttrRemove = "/api/v5/remove_attribute_point"
	pathWashRecord = "/api/v5/upload_wash_attribute_record"

	pathPropList    = "/api/v5/get_propList/{propType}"
	pathCreateProp  = "/api/v5/use_create_prop"
	pathImproveProp = "/api/v5/use_improve_prop"

	pathRecordSkills = "/api/v5/get_record_skills"
	pathRecordSkill  = "/api/v5/record_skill"
	pathLearnSkill   = "/api/v5/learn_skill"

	pathTaskInfo   = "/api/v5/get_task_info"
	pathAcceptTask = "/api/v5/accept_task"
	pathFinishTask = "/api/v5/finish_task"
	pathResetTask  = "/api/v5/reset_task"
	pathSubmitTask = "/api/v5/submit_task"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Option 是模块的可选依赖。
type Option func(*moduleOptions)

type moduleOptions struct {
	clock func() time.Time
	mail  MailRewards
}

// WithClock 替换时钟 (测试用)。
func WithClock(clock func() time.Time) Option {
	return func(options *moduleOptions) {
		if clock != nil {
			options.clock = clock
		}
	}
}

// WithMail 覆盖邮箱依赖 (组合根也可以直接传 New 的 mail 参数)。
func WithMail(mail MailRewards) Option {
	return func(options *moduleOptions) {
		if mail != nil {
			options.mail = mail
		}
	}
}

// Module 实现传承/换皮/洗点/自创武学补充/武学记录/地宫古迹的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New 构造模块。db/saves 缺失时只保留纯逻辑服务, 不挂路由 (不伪造成功)。
func New(db *sql.DB, roles *roledata.Service, ledger *wallet.Ledger, savesStore *saves.Store,
	mail MailRewards, counter *dataver.Counter, proto *protocol.Store, log *slog.Logger,
	opts ...Option) *Module {
	if log == nil {
		log = slog.Default()
	}
	options := moduleOptions{}
	for _, opt := range opts {
		opt(&options)
	}
	content, err := loadContent()
	if err != nil {
		panic("inheritskin: loading embedded content: " + err.Error())
	}
	now := options.clock
	if now == nil {
		now = time.Now
	}
	if options.mail != nil {
		mail = options.mail
	}
	return &Module{
		service: newService(roles, ledger, savesStore, mail, counter, newStore(db), content, log, now),
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "inheritskin" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("inheritskin: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Service 返回领域服务, 供活动/商店等后续模块复用。
func (m *Module) Service() *Service { return m.service }

// Register 注册官方路由; 协议或依赖缺失时不暴露接口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || !m.service.ready() {
		return
	}
	mux.HandleFunc("POST "+pathCanInherit, m.handleCanInherit)
	mux.HandleFunc("POST "+pathCreateNextRole, m.handleCreateNextRoleTask)
	mux.HandleFunc("POST "+pathFinishNextRole, m.handleFinishNextRoleTask)
	mux.HandleFunc("POST "+pathChuanchenInfo, m.handleChuanchenInfo)
	mux.HandleFunc("POST "+pathOtherSkills, m.handleOtherSkills)
	mux.HandleFunc("POST "+pathStudySkill, m.handleStudyOtherSkill)

	mux.HandleFunc("GET "+pathThemeList, m.handleThemeList)
	mux.HandleFunc("GET "+pathBuyTheme, m.handleBuyUITheme)
	mux.HandleFunc("GET "+pathUseTheme, m.handleUseUITheme)

	mux.HandleFunc("POST "+pathAttrTimes, m.handleAttributeTimes)
	mux.HandleFunc("POST "+pathAttrRemove, m.handleRemoveAttributePoint)
	mux.HandleFunc("POST "+pathWashRecord, m.handleUploadWashRecord)

	mux.HandleFunc("GET "+pathPropList, m.handlePropList)
	mux.HandleFunc("POST "+pathCreateProp, m.handleUseCreateProp)
	mux.HandleFunc("POST "+pathImproveProp, m.handleUseImproveProp)

	mux.HandleFunc("GET "+pathRecordSkills, m.handleRecordSkills)
	mux.HandleFunc("POST "+pathRecordSkill, m.handleRecordSkill)
	mux.HandleFunc("POST "+pathLearnSkill, m.handleLearnSkill)

	mux.HandleFunc("POST "+pathTaskInfo, m.handleTaskInfo)
	mux.HandleFunc("POST "+pathAcceptTask, m.handleAcceptTask)
	mux.HandleFunc("POST "+pathFinishTask, m.handleFinishTask)
	mux.HandleFunc("POST "+pathResetTask, m.handleResetTask)
	mux.HandleFunc("POST "+pathSubmitTask, m.handleSubmitTask)
}

// OfficialPatterns 告知 officialapi 的 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathCanInherit,
		"POST " + pathCreateNextRole,
		"POST " + pathFinishNextRole,
		"POST " + pathChuanchenInfo,
		"POST " + pathOtherSkills,
		"POST " + pathStudySkill,
		"GET " + pathThemeList,
		"GET " + pathBuyTheme,
		"GET " + pathUseTheme,
		"POST " + pathAttrTimes,
		"POST " + pathAttrRemove,
		"POST " + pathWashRecord,
		"GET " + pathPropList,
		"POST " + pathCreateProp,
		"POST " + pathImproveProp,
		"GET " + pathRecordSkills,
		"POST " + pathRecordSkill,
		"POST " + pathLearnSkill,
		"POST " + pathTaskInfo,
		"POST " + pathAcceptTask,
		"POST " + pathFinishTask,
		"POST " + pathResetTask,
		"POST " + pathSubmitTask,
	}
}

var _ module.Module = (*Module)(nil)

// ok 写出成功应答, 并给 data 补上本次动作的 dataVer。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any) {
	m.okCode(w, r, 0, data)
}

// okCode 写出指定 errcode 的成功应答 (官方 task 提交跨周时 errcode 5 也带 data)。
func (m *Module) okCode(w http.ResponseWriter, r *http.Request, code int, data any) {
	payload := map[string]any{
		"errcode": code,
		"errmsg":  "",
		"rand_t":  officialapi.RandT(),
	}
	switch typed := data.(type) {
	case nil:
		payload["data"] = map[string]any{"dataVer": m.service.nextDataVer()}
	case map[string]any:
		if _, exists := typed["dataVer"]; !exists {
			typed["dataVer"] = m.service.nextDataVer()
		}
		payload["data"] = typed
	default:
		payload["data"] = typed
		payload["dataVer"] = m.service.nextDataVer()
	}
	m.resp.Business(w, r, payload)
}

// fail 把领域错误映射成官方 errcode; 未预期错误只记日志, 对外回 errcode 3。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if business, ok := asBusiness(err); ok {
		payload := map[string]any{
			"errcode": business.Code,
			"errmsg":  business.Message,
			"rand_t":  officialapi.RandT(),
		}
		if business.Data != nil {
			payload["data"] = business.Data
		}
		m.resp.Business(w, r, payload)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, 1, "角色存档不存在")
		return
	}
	if errors.Is(err, roledata.ErrInsufficientCurrency) {
		m.resp.Error(w, r, 1, "货币不足")
		return
	}
	if errors.Is(err, wallet.ErrInsufficientFunds) {
		m.resp.Error(w, r, 1, "元宝不足")
		return
	}
	m.log.Error("inheritskin request failed", "path", r.URL.Path, "err", err)
	m.resp.Error(w, r, 3, "服务器内部错误")
}
