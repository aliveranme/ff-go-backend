package contentfill

import (
	"database/sql"
	"embed"
	"encoding/json"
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

// 官方路由 (docs/compat/official-routes.json): 方法与路径逐条照抄。
const (
	pathTeacherShop          = "/api/v5/get_teacher_shop"
	pathBuyTeacherGood       = "/api/v5/buy_teacher_good"
	pathAddZhipaiRecord      = "/api/v5/add_zhipai_task_record"
	pathZhipaiRecords        = "/api/v5/get_zhipai_task_record"
	pathActivityList         = "/api/v5/get_activity_list"
	pathFestivalMapInfo      = "/api/v5/get_festivalmap_info"
	pathFirstGiftInfo        = "/api/v5/get_first_festival_gift"
	pathFirstGiftReceive     = "/api/v5/receive_first_festival_gift"
	pathMultiGiftList        = "/api/v5/get_multi_festival_gift_list"
	pathMultiGiftReceive     = "/api/v5/receive_multi_festival_gift"
	pathInitTestFestival     = "/api/v5/init_test_festival_data"
	pathCleanTestFestival    = "/api/v5/clean_test_festival_data"
	pathTeacherBuildItems    = "/api/v5/get_teacherBuild_items"
	pathTeacherFeatInfo      = "/api/v5/get_teacherFeat_info"
	pathTeacherFeatReward    = "/api/v5/get_teacherFeat_reward"
	pathSectRevitalizeInfo   = "/api/v5/get_sectRevitalization_info"
	pathSectRevitalizeReward = "/api/v5/get_sectRevitalization_reward"
	pathFreshTask            = "/api/v5/fresh_task_by_yuanbao"
	// speed_up_teacher_task 是私服扩展端点; 官方 routes.php 没有登记。
	pathSpeedUpTeacherTask = "/api/v5/speed_up_teacher_task"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 实现 contentfill 的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New 构造 contentfill 模块; proto 为空时只保留服务, 不挂路由。
func New(
	db *sql.DB,
	roles *roledata.Service,
	economySvc *economy.Service,
	ledger *wallet.Ledger,
	counter *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
) *Module {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		panic("contentfill: " + err.Error())
	}
	service, err := NewService(roles, economySvc, ledger, NewStore(db), content, counter, log)
	if err != nil {
		panic("contentfill: " + err.Error())
	}
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "contentfill" }

// Migrations 实现 module.Module; 只有门派振兴次数需要独立表。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("contentfill: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Service 暴露领域服务供组合根注入充值账/测试。
func (m *Module) Service() *Service { return m.service }

// Register 注册官方路由; 协议或依赖未配置时不暴露接口 (不伪造成功)。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil {
		return
	}
	mux.HandleFunc("POST "+pathTeacherShop, m.handleTeacherShop)
	mux.HandleFunc("POST "+pathBuyTeacherGood, m.handleBuyTeacherGood)
	mux.HandleFunc("POST "+pathAddZhipaiRecord, m.handleAddZhipaiRecord)
	mux.HandleFunc("GET "+pathZhipaiRecords, m.handleZhipaiRecords)
	mux.HandleFunc("POST "+pathActivityList, m.handleActivityList)
	mux.HandleFunc("POST "+pathFestivalMapInfo, m.handleFestivalMapInfo)
	mux.HandleFunc("GET "+pathFirstGiftInfo, m.handleFirstGiftInfo)
	mux.HandleFunc("POST "+pathFirstGiftReceive, m.handleFirstGiftReceive)
	mux.HandleFunc("GET "+pathMultiGiftList, m.handleMultiGiftList)
	mux.HandleFunc("POST "+pathMultiGiftReceive, m.handleMultiGiftReceive)
	mux.HandleFunc("POST "+pathInitTestFestival, m.handleInitTestFestival)
	mux.HandleFunc("POST "+pathCleanTestFestival, m.handleCleanTestFestival)
	mux.HandleFunc("POST "+pathTeacherBuildItems, m.handleTeacherBuildItems)
	mux.HandleFunc("POST "+pathTeacherFeatInfo, m.handleTeacherFeatInfo)
	mux.HandleFunc("POST "+pathTeacherFeatReward, m.handleTeacherFeatReward)
	mux.HandleFunc("POST "+pathSectRevitalizeInfo, m.handleSectRevitalizeInfo)
	mux.HandleFunc("POST "+pathSectRevitalizeReward, m.handleSectRevitalizeReward)
	mux.HandleFunc("POST "+pathFreshTask, m.handleFreshTask)
	mux.HandleFunc("POST "+pathSpeedUpTeacherTask, m.handleSpeedUpTeacherTask)
}

// OfficialPatterns 返回本模块已实现的官方路由, 供 officialapi.InstallAll 跳过 fallback。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathTeacherShop,
		"POST " + pathBuyTeacherGood,
		"POST " + pathAddZhipaiRecord,
		"GET " + pathZhipaiRecords,
		"POST " + pathActivityList,
		"POST " + pathFestivalMapInfo,
		"GET " + pathFirstGiftInfo,
		"POST " + pathFirstGiftReceive,
		"GET " + pathMultiGiftList,
		"POST " + pathMultiGiftReceive,
		"POST " + pathInitTestFestival,
		"POST " + pathCleanTestFestival,
		"POST " + pathTeacherBuildItems,
		"POST " + pathTeacherFeatInfo,
		"POST " + pathTeacherFeatReward,
		"POST " + pathSectRevitalizeInfo,
		"POST " + pathSectRevitalizeReward,
		"POST " + pathFreshTask,
		"POST " + pathSpeedUpTeacherTask,
	}
}

var _ module.Module = (*Module)(nil)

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
		if code == 1 && message == "服务器内部错误" {
			m.log.Error("contentfill request failed", "path", r.URL.Path, "err", err)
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
		query:   r.URL.Query(),
	}, nil
}
