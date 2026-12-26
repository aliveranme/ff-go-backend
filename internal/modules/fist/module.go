package fist

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"time"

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
	pathCreateFistInfo = "POST /api/v5/create_fist_info"
	pathFistInfo       = "POST /api/v5/get_fist_info"
	pathFistTasks      = "POST /api/v5/get_fist_tasks"
	pathStartTask      = "POST /api/v5/start_fist_task"
	pathStopTask       = "POST /api/v5/stop_fist_task"
	pathFinishTask     = "POST /api/v5/finish_fist_task"
	pathExpediteTask   = "POST /api/v5/expedite_fist_task"
	pathUpdateFlag     = "POST /api/v5/updata_fist_flag"
	pathResetTechnique = "POST /api/v5/reset_fist_technique"

	pathTalentInfo       = "POST /api/v5/get_talent_info"
	pathTalentPageCount  = "POST /api/v5/get_talent_page_count"
	pathSwitchTalentPage = "POST /api/v5/switch_talent_page"
	pathCharacterPool    = "POST /api/v5/get_characterPool_info"
	pathUpgradeTechnique = "POST /api/v5/upgrade_technique"
	pathGraspFeature     = "POST /api/v5/grasp_technique_feature"
	pathReplaceFeature   = "POST /api/v5/replace_technique_feature"

	pathTestAddFeelPoint      = "POST /api/v5/test_add_fist_feel_point"
	pathTestAddTalentPage     = "POST /api/v5/test_add_talent_page"
	pathTestSetBranchLevel    = "POST /api/v5/test_set_fist_branch_level"
	pathTestSetReflectLevel   = "POST /api/v5/test_set_fist_reflect_level"
	pathTestSetTechniqueLevel = "POST /api/v5/test_set_fist_technique_level"
	pathTestUpdateFeature     = "POST /api/v5/test_update_technique_feature"

	pathLianGongTili = "POST /api/v5/get_liangong_tili"
	pathTestAddTili  = "POST /api/v5/test_add_liangong_tili"

	pathXinShenValue        = "POST /api/v5/getXinShenValue"
	pathXinShenLevel        = "POST /api/v5/getXinShenLevel"
	pathXinShenRecoverStart = "POST /api/v5/getXinShenRecoverStartTime"
	pathRecoverXinShen      = "POST /api/v5/recoverXinShenValue"
	pathUpgradeXinShen      = "POST /api/v5/upgradeXinShenLevel"
)

// officialPatterns 是本模块已实现的路由, 供 officialapi.InstallAll 跳过 fallback。
var officialPatterns = []string{
	pathCreateFistInfo,
	pathFistInfo,
	pathFistTasks,
	pathStartTask,
	pathStopTask,
	pathFinishTask,
	pathExpediteTask,
	pathUpdateFlag,
	pathResetTechnique,
	pathTalentInfo,
	pathTalentPageCount,
	pathSwitchTalentPage,
	pathCharacterPool,
	pathUpgradeTechnique,
	pathGraspFeature,
	pathReplaceFeature,
	pathTestAddFeelPoint,
	pathTestAddTalentPage,
	pathTestSetBranchLevel,
	pathTestSetReflectLevel,
	pathTestSetTechniqueLevel,
	pathTestUpdateFeature,
	pathLianGongTili,
	pathTestAddTili,
	pathXinShenValue,
	pathXinShenLevel,
	pathXinShenRecoverStart,
	pathRecoverXinShen,
	pathUpgradeXinShen,
}

// options 汇总服务与模块的可替换依赖。
type options struct {
	now       func() time.Time
	randFloat func() float64
	versions  *dataver.Counter
	mailer    Mailer
}

// Mailer 是 mailbox.Service 的最小接口：修行任务背包满时投递道具邮件。
type Mailer interface {
	Deliver(ctx context.Context, accountID string, userID int64, title, contents string, items []mailbox.SystemItem) (int64, error)
}

// Option 用于替换时钟/随机源/dataVer 计数器 (测试与重放)。
type Option func(*options)

// WithClock 注入时间源; nil 时使用 time.Now。
func WithClock(fn func() time.Time) Option {
	return func(o *options) {
		if fn != nil {
			o.now = fn
		}
	}
}

// WithRand 注入 [0,1) 随机源; nil 时使用 math/rand/v2。
func WithRand(fn func() float64) Option {
	return func(o *options) {
		if fn != nil {
			o.randFloat = fn
		}
	}
}

// WithDataVer 注入 dataVer 计数器; nil 时从 1 开始。
func WithDataVer(counter *dataver.Counter) Option {
	return func(o *options) {
		if counter != nil {
			o.versions = counter
		}
	}
}

// WithMailer 注入系统邮件投递服务（finish_fist_task 背包满时邮寄道具）。
func WithMailer(mailer Mailer) Option {
	return func(o *options) {
		if mailer != nil {
			o.mailer = mailer
		}
	}
}

// Module 实现拳脚/练功/心身域的官方 HTTP 契约。
type Module struct {
	service  *Service
	resp     officialapi.Responder
	proto    *protocol.Store
	log      *slog.Logger
	versions *dataver.Counter
}

// New 构造模块。依赖由组合根注入; proto 为空时只保留服务, 不挂路由。
func New(
	roles *roledata.Service,
	ledger *wallet.Ledger,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) (*Module, error) {
	if roles == nil {
		return nil, errors.New("fist: roledata service is required")
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	cfg := options{now: time.Now, randFloat: rand.Float64, versions: dataver.New(0)}
	for _, opt := range opts {
		opt(&cfg)
	}
	if log == nil {
		log = slog.Default()
	}
	service := NewService(roles, ledger, content, WithClock(cfg.now), WithRand(cfg.randFloat), WithServiceMailer(cfg.mailer))
	return &Module{
		service:  service,
		resp:     officialapi.NewResponder(proto, log),
		proto:    proto,
		log:      log,
		versions: cfg.versions,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "fist" }

// Migrations 实现 module.Module: 状态在角色档内, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 返回领域服务, 供 GM/活动等后续模块复用。
func (m *Module) Service() *Service { return m.service }

// Register 注册官方路由; 协议未配置时不暴露接口 (不伪造成功)。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathCreateFistInfo, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.CreateFistInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathFistInfo, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.FistInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathFistTasks, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.FistTasks(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathStartTask, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		taskID, err := requireStringParam(body, "taskId", "taskid")
		if err != nil {
			return nil, err
		}
		return m.service.StartTask(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), taskID)
	}))
	mux.HandleFunc(pathStopTask, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		return m.service.StopTask(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
			stringParam(body, "taskId", "taskid"))
	}))
	mux.HandleFunc(pathFinishTask, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		taskID, err := requireStringParam(body, "taskId", "taskid")
		if err != nil {
			return nil, err
		}
		bagEnough, _ := intParam(body, "bagEnough")
		return m.service.FinishTask(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), taskID, bagEnough)
	}))
	mux.HandleFunc(pathExpediteTask, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		taskID, err := requireStringParam(body, "taskId", "taskid")
		if err != nil {
			return nil, err
		}
		cost, _ := intParam(body, "cost")
		return m.service.ExpediteTask(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), taskID, cost)
	}))
	mux.HandleFunc(pathUpdateFlag, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		return m.service.UpdateFlags(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
			stringList(body, "addFlags"), stringList(body, "deleteFlags"))
	}))
	mux.HandleFunc(pathResetTechnique, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		page, _ := intParam(body, "techniquePageId", "pageNum")
		return m.service.ResetTechnique(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), page)
	}))

	mux.HandleFunc(pathTalentInfo, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.TalentInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathTalentPageCount, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.TalentPageCount(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathSwitchTalentPage, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		page, _ := intParam(body, "pageIndex", "pageNum")
		return m.service.SwitchTalentPage(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), page)
	}))
	mux.HandleFunc(pathCharacterPool, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		return m.service.CharacterPool(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
			stringParam(body, "papool"))
	}))
	mux.HandleFunc(pathUpgradeTechnique, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		return m.service.UpgradeTechnique(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
			stringParam(body, "techniqueId", "techniqueid"))
	}))
	mux.HandleFunc(pathGraspFeature, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		return m.service.GraspFeature(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
			stringParam(body, "techniqueId", "techniqueid"))
	}))
	mux.HandleFunc(pathReplaceFeature, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		return m.service.ReplaceFeature(r.Context(), officialapi.AccountID(r), officialapi.UserID(r),
			stringParam(body, "techniqueId", "techniqueid"))
	}))

	mux.HandleFunc(pathTestAddFeelPoint, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		delta, _ := intParam(body, "number", "count", "feelPoint")
		return m.service.AddFeelPoint(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), delta)
	}))
	mux.HandleFunc(pathTestAddTalentPage, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		delta, ok := intParam(body, "number", "count")
		if !ok {
			delta = 1
		}
		return m.service.AddTalentPage(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), delta)
	}))
	mux.HandleFunc(pathTestSetBranchLevel, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		branch, err := requireStringParam(body, "branchId")
		if err != nil {
			return nil, err
		}
		exp, err := requireIntParam(body, "branchExp")
		if err != nil {
			return nil, err
		}
		return m.service.SetBranchExp(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), branch, exp)
	}))
	mux.HandleFunc(pathTestSetReflectLevel, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		exp, err := requireIntParam(body, "exp")
		if err != nil {
			return nil, err
		}
		return m.service.SetReflectExp(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), exp)
	}))
	mux.HandleFunc(pathTestSetTechniqueLevel, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		techniqueID, err := requireStringParam(body, "techniqueId", "techniqueid")
		if err != nil {
			return nil, err
		}
		level, err := requireIntParam(body, "level")
		if err != nil {
			return nil, err
		}
		return m.service.SetTechniqueLevel(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), techniqueID, level)
	}))
	mux.HandleFunc(pathTestUpdateFeature, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		techniqueID, err := requireStringParam(body, "techniqueId", "techniqueid")
		if err != nil {
			return nil, err
		}
		characterID, err := requireStringParam(body, "characterId")
		if err != nil {
			return nil, err
		}
		return m.service.AddUnusedFeature(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), techniqueID, characterID)
	}))

	mux.HandleFunc(pathLianGongTili, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.Tili(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathTestAddTili, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		delta, _ := intParam(body, "count")
		return m.service.AddTili(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), delta)
	}))

	mux.HandleFunc(pathXinShenValue, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.XinShenValue(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathXinShenLevel, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.XinShenLevel(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathXinShenRecoverStart, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.XinShenRecoverStart(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathRecoverXinShen, m.endpoint(func(r *http.Request, body map[string]any) (map[string]any, error) {
		value, _ := intParam(body, "value")
		return m.service.RecoverXinShen(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), value)
	}))
	mux.HandleFunc(pathUpgradeXinShen, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.UpgradeXinShenLevel(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
}

// OfficialPatterns 返回本模块已实现的官方路由。
func (m *Module) OfficialPatterns() []string {
	out := make([]string, len(officialPatterns))
	copy(out, officialPatterns)
	return out
}

var _ module.Module = (*Module)(nil)

func (m *Module) endpoint(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		data, err := fn(r, body)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, data)
	}
}

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	// 客户端 ServerActionSystem:__saveAction 要求 data.dataVer 是数字。
	data["dataVer"] = m.versions.Next()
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
		m.log.Error("fist request failed", "path", r.URL.Path, "err", err)
		message = "服务器内部错误"
	}
	m.resp.Error(w, r, code, message)
}
