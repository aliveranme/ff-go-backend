package worldmap

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Official routes (docs/compat/official-routes.json), verbatim from
// routes.php's MapController block plus the test block.
const (
	pathAllRooms        = "/api/v5/get_all_rooms"
	pathCommonFuben     = "/api/v5/get_common_fuben"
	pathHomeSwitch      = "/api/v5/get_home_switch"
	pathHouseInfo       = "/api/v5/get_house_info"
	pathLandInfo        = "/api/v5/get_land_info"
	pathUserMap         = "/api/v5/get_user_map"
	pathQueryHomeSwitch = "/api/v5/query_home_switch"
	pathTestRemoveJiaju = "/api/v5/test_remove_jiaju"
	pathUpgradeUserMap  = "/api/v5/upgrande_user_map"
)

// Module implements the world map / user map HTTP contract.
type Module struct {
	service    *Service
	resp       officialapi.Responder
	proto      *protocol.Store
	log        *slog.Logger
	production bool
}

var _ module.Module = (*Module)(nil)

// Option adjusts module behaviour.
type Option func(*options)

type options struct {
	production bool
	now        func() int64
}

// WithProduction injects the environment gate of the official test block:
// when true, only requests whose uuid header contains "fzjhtest" reach
// test_remove_jiaju. The composition root should pass cfg.IsProduction();
// the zero value behaves like the official non-production default.
func WithProduction(production bool) Option {
	return func(o *options) { o.production = production }
}

// WithClock injects the second clock used for timestamps and the 3-day land
// window.
func WithClock(now func() int64) Option {
	return func(o *options) {
		if now != nil {
			o.now = now
		}
	}
}

// New builds the module. All state lives in the role document, so no SQL handle
// is needed. A nil proto keeps the service alive without mounting routes.
func New(
	roles *roledata.Service,
	counter *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) *Module {
	if log == nil {
		log = slog.Default()
	}
	cfg := options{now: func() int64 { return time.Now().Unix() }}
	for _, opt := range opts {
		opt(&cfg)
	}
	content, err := loadContent()
	if err != nil {
		// Embedded assets are a build artifact; a failure is a build defect.
		panic("worldmap: loading embedded content: " + err.Error())
	}
	service, err := NewService(roles, content, counter, log)
	if err != nil {
		panic("worldmap: constructing service: " + err.Error())
	}
	service.now = func() time.Time { return time.Unix(cfg.now(), 0) }
	return &Module{
		service:    service,
		resp:       officialapi.NewResponder(proto, log),
		proto:      proto,
		log:        log,
		production: cfg.production,
	}
}

// Name implements module.Module.
func (m *Module) Name() string { return "worldmap" }

// Migrations implements module.Module; state is in the role document.
func (m *Module) Migrations() fs.FS { return nil }

// Service returns the domain service for composition/tests.
func (m *Module) Service() *Service { return m.service }

// Register mounts the nine routes. Without protocol keys nothing is exposed.
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc("POST "+pathAllRooms, m.handleAllRooms)
	mux.HandleFunc("POST "+pathCommonFuben, m.handleCommonFuben)
	mux.HandleFunc("POST "+pathHomeSwitch, m.handleHomeSwitch)
	mux.HandleFunc("POST "+pathHouseInfo, m.handleHouseInfo)
	mux.HandleFunc("POST "+pathLandInfo, m.handleLandInfo)
	mux.HandleFunc("POST "+pathUserMap, m.handleUserMap)
	mux.HandleFunc("POST "+pathQueryHomeSwitch, m.handleQueryHomeSwitch)
	mux.HandleFunc("POST "+pathTestRemoveJiaju, m.guard(m.handleTestRemoveJiaju))
	mux.HandleFunc("POST "+pathUpgradeUserMap, m.handleUpgradeUserMap)
}

// OfficialPatterns returns the mounted routes so officialapi.InstallAll skips
// its fallback handler for them.
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathAllRooms,
		"POST " + pathCommonFuben,
		"POST " + pathHomeSwitch,
		"POST " + pathHouseInfo,
		"POST " + pathLandInfo,
		"POST " + pathUserMap,
		"POST " + pathQueryHomeSwitch,
		"POST " + pathTestRemoveJiaju,
		"POST " + pathUpgradeUserMap,
	}
}

// guard reproduces the routes.php test block:
//
//	if (!is_production() || strpos($req->getHeaderLine('uuid'), "fzjhtest") !== false)
//
// Non-production always passes; production only passes a uuid containing
// "fzjhtest". The official server does not register the route at all in
// production, so this returns a plain 404 instead of an encrypted error.
func (m *Module) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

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

// ok writes a success response. Object payloads carry data.dataVer; arrays
// carry a sibling dataVer because the client iterates data directly.
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any) {
	m.okMessage(w, r, "", data)
}

func (m *Module) okMessage(w http.ResponseWriter, r *http.Request, message string, data any) {
	payload := map[string]any{
		"errcode": 0,
		"errmsg":  message,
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

// fail maps domain faults to the official {errcode,errmsg} body. Unexpected
// errors are logged and returned as errcode 3, never as a fake success.
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	var problem *fault
	if errors.As(err, &problem) {
		m.resp.Error(w, r, problem.Code, problem.Message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, 1, "角色存档不存在")
		return
	}
	m.log.Error("worldmap request failed", "path", r.URL.Path, "err", err)
	m.resp.Error(w, r, 3, "服务器内部错误")
}

// ---------------------------------------------------------------- handlers

func (m *Module) handleAllRooms(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.AllRooms(r.Context(), account, user,
		paramString(body, "mid"), paramString(body, "room_type"))
	m.respond(w, r, data, err)
}

func (m *Module) handleCommonFuben(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.CommonFuben(r.Context(), account, user, paramString(body, "fbId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleHomeSwitch(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.HomeSwitch(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleQueryHomeSwitch(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	raw, ok := body["istch"]
	if !ok || raw == nil {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	account, user := m.account(r)
	if _, err := m.service.QueryHomeSwitch(r.Context(), account, user, stringValue(raw)); err != nil {
		m.fail(w, r, err)
		return
	}
	m.okMessage(w, r, "操作成功", map[string]any{})
}

func (m *Module) handleHouseInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.HouseInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleLandInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.LandInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleUserMap(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.UserMap(r.Context(), account, user,
		paramString(body, "userid"), paramString(body, "mid"), paramString(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleUpgradeUserMap(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	mid := paramString(body, "mid")
	newFQID := paramString(body, "new_fqId")
	amount, present, err := paramInt(body, "yinpiao_num")
	if err != nil {
		m.fail(w, r, err)
		return
	}
	if mid == "" || newFQID == "" || !present || amount <= 0 {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.UpgradeUserMap(r.Context(), account, user, mid, newFQID, amount)
	m.respond(w, r, data, err)
}

func (m *Module) handleTestRemoveJiaju(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.TestRemoveJiaju(r.Context(), account, user,
		paramString(body, "action"), paramString(body, "dpId"), paramString(body, "mid"))
	m.respond(w, r, data, err)
}
