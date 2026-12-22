package mapshop

import (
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

// Official routes (docs/compat/official-routes.json): methods and paths are
// copied from the routes table. Only routes not already mounted by shop,
// social, activity, festival or homeland live here.
const (
	pathAddLandGift       = "/api/v5/add_land_gift"
	pathCheckCanPlayBoat  = "/api/v5/check_can_play_boat"
	pathEquinoxTimes      = "/api/v5/get_equinox_times"
	pathRemoveEquinox     = "/api/v5/remove_equinox_point"
	pathUploadExamPoint   = "/api/v5/upload_exam_point"
	pathCheckWhetherExam  = "/api/v5/check_whether_exam/{type}"
	pathGetExamPoint      = "/api/v5/get_exam_point/{type}"
	pathDreamRewardSkill  = "/api/v5/get_dream_reward_skill"
	pathSeventhReward     = "/api/v5/get_seventh_reward/{action}"
	pathRemoveConfigPoint = "/api/v5/remove_config_point"
	pathUpdateDailyPoint  = "/api/v5/update_daily_point/{type_id}"
	pathUpdatePrestige    = "/api/v5/update_user_prestige"
	pathExtensionRoom     = "/api/v5/extension_room"
	pathRefreshFuben      = "/api/v5/refresh_fuben_by_yuanbao"
)

// Module implements the official map/merchant misc HTTP contract.
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New builds the module. State lives in the role document, so no SQL handle is
// needed. A nil proto keeps the service alive without mounting routes.
func New(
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
		// Embedded assets are a build artifact; a failure is a build defect.
		panic("mapshop: loading embedded content: " + err.Error())
	}
	service, err := NewService(roles, economySvc, ledger, content, counter, log)
	if err != nil {
		panic("mapshop: constructing service: " + err.Error())
	}
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}
}

// Name implements module.Module.
func (m *Module) Name() string { return "mapshop" }

// Migrations implements module.Module; all state is in the role document.
func (m *Module) Migrations() fs.FS { return nil }

// Service returns the domain service for composition/tests.
func (m *Module) Service() *Service { return m.service }

// Register mounts the fourteen official routes. Without protocol keys nothing
// is exposed (no fake success).
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc("POST "+pathAddLandGift, m.handleAddLandGift)
	mux.HandleFunc("GET "+pathCheckCanPlayBoat, m.handleCheckCanPlayBoat)
	mux.HandleFunc("POST "+pathEquinoxTimes, m.handleEquinoxTimes)
	mux.HandleFunc("POST "+pathRemoveEquinox, m.handleRemoveEquinox)
	mux.HandleFunc("POST "+pathUploadExamPoint, m.handleUploadExamPoint)
	mux.HandleFunc("GET "+pathCheckWhetherExam, m.handleCheckWhetherExam)
	mux.HandleFunc("GET "+pathGetExamPoint, m.handleGetExamPoint)
	mux.HandleFunc("GET "+pathDreamRewardSkill, m.handleDreamRewardSkill)
	mux.HandleFunc("GET "+pathSeventhReward, m.handleSeventhReward)
	mux.HandleFunc("POST "+pathRemoveConfigPoint, m.handleRemoveConfigPoint)
	mux.HandleFunc("POST "+pathUpdateDailyPoint, m.handleUpdateDailyPoint)
	mux.HandleFunc("POST "+pathUpdatePrestige, m.handleUpdatePrestige)
	mux.HandleFunc("POST "+pathExtensionRoom, m.handleExtensionRoom)
	mux.HandleFunc("POST "+pathRefreshFuben, m.handleRefreshFuben)
}

// OfficialPatterns returns the mounted routes so officialapi.InstallAll skips
// its fallback handler for them.
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathAddLandGift,
		"GET " + pathCheckCanPlayBoat,
		"POST " + pathEquinoxTimes,
		"POST " + pathRemoveEquinox,
		"POST " + pathUploadExamPoint,
		"GET " + pathCheckWhetherExam,
		"GET " + pathGetExamPoint,
		"GET " + pathDreamRewardSkill,
		"GET " + pathSeventhReward,
		"POST " + pathRemoveConfigPoint,
		"POST " + pathUpdateDailyPoint,
		"POST " + pathUpdatePrestige,
		"POST " + pathExtensionRoom,
		"POST " + pathRefreshFuben,
	}
}

var _ module.Module = (*Module)(nil)

// account returns the official request identity headers.
func (m *Module) account(r *http.Request) (string, int64) {
	return officialapi.AccountID(r), officialapi.UserID(r)
}

// respond writes data or maps the error to an official errcode.
func (m *Module) respond(w http.ResponseWriter, r *http.Request, data any, err error) {
	if err != nil {
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

// ok writes a success response. Map payloads carry data.dataVer; arrays/scalars
// carry a sibling dataVer (official dream-skill response is an array).
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any) {
	payload := map[string]any{
		"errcode": 0,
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

// business writes an official business response with optional top-level fields.
func (m *Module) business(w http.ResponseWriter, r *http.Request, code int, message string, extra map[string]any) {
	payload := map[string]any{
		"errcode": code,
		"errmsg":  message,
		"data":    map[string]any{},
		"rand_t":  officialapi.RandT(),
	}
	for key, value := range extra {
		payload[key] = value
	}
	m.resp.Business(w, r, payload)
}

// fail maps domain faults to official errcodes. Unexpected errors are logged
// and returned as errcode 3, never as a fake success.
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	var problem *fault
	if errors.As(err, &problem) {
		m.business(w, r, problem.Code, problem.Message, problem.Extra)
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
	m.log.Error("mapshop request failed", "path", r.URL.Path, "err", err)
	m.resp.Error(w, r, 3, "服务器内部错误")
}
