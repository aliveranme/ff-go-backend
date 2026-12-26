package homeland

import (
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// Official routes, verbatim from docs/compat/official-routes.json. The three
// paths marked "extension" are not in the official table; they are the
// server-side helpers the client-facing module exposes (they never collide
// with an official action).
const (
	pathPutinFurniture    = "/api/v5/putin_furniture"
	pathRemoveFurniture   = "/api/v5/remove_furniture"
	pathUploadFurniture   = "/api/v5/upload_furniture_extra"
	pathRevampRoomAttr    = "/api/v5/revamp_room_attr"
	pathTransformRoom     = "/api/v5/transform_room"
	pathExtensionRoom     = "/api/v5/extension_room"
	pathUpdateHomeAttr    = "/api/v5/update_home_attr"
	pathPushAffair        = "/api/v5/push_affair"
	pathProcessAffair     = "/api/v5/process_affair"
	pathProcessPayAffairs = "/api/v5/process_pay_affairs"
	pathAffairList        = "/api/v5/get_affair_list/{limit}"
	pathRestoreUserMap    = "/api/v5/restore_user_map"
	pathUploadMapExtra    = "/api/v5/upload_map_extra"
	pathGetClientData     = "/api/v5/get_client_data"
	pathCKItemsList       = "/api/v5/get_ckitems_list_by_uid"
	pathUploadClientData  = "/api/v5/upload_client_data"

	pathHouseStoreList = "/api/v5/get_house_store_list"
	pathBuyHomeland    = "/api/v5/buy_homeland"
	pathRenameHome     = "/api/v5/rename_home"

	pathLandStoreList      = "/api/v5/get_land_store_list"
	pathBiddingLand        = "/api/v5/bidding_land"
	pathGetBiddingLand     = "/api/v5/get_bidding_land"
	pathQueryBiddingInfo   = "/api/v5/query_bidding_info"
	pathMoveHomeLand       = "/api/v5/move_home_land"
	pathBiddingReturnPoint = "/api/v5/get_bidding_return_point"
	pathManagePayment      = "/api/v5/get_manage_payment/{dpId}"
	pathRecycleLand        = "/api/v5/recycle_land"
	pathLocationMax        = "/api/v5/get_location_max/{itype}"
	pathLocationMap        = "/api/v5/get_location_map"
	pathShenshiReward      = "/api/v5/get_shenshi_reward"
	pathLandInfoByDP       = "/api/v5/get_land_info_by_dp" // extension
	pathHomelandCost       = "/api/v5/get_homeland_cost/{mid}"

	pathTestHomeland     = "/api/v5/test_homeland/{type}"
	pathEmployeeData     = "/api/v5/get_employee_data"
	pathUpdateEmployee   = "/api/v5/update_employee_data"
	pathUpdateEmployeeEx = "/api/v5/update_employee_extra"
	pathEmployeeList     = "/api/v5/get_employee_list/{npcId}/{mid}"
	pathAddEmployee      = "/api/v5/add_employee"
	pathDeleteEmployee   = "/api/v5/delete_employee"
	pathSaveEmployeeList = "/api/v5/save_employee_list"
	pathAllPersons       = "/api/v5/get_all_persons"
	pathUseHomebw        = "/api/v5/use_homebw"
	pathGuaikeReward     = "/api/v5/get_guaike_reward"
	pathGMListEmployees  = "/api/v5/gm_list_employees"   // extension
	pathGMSetTrait       = "/api/v5/gm_set_person_trait" // extension

	pathForgetZhaoPage   = "/api/v5/forget_zhao_page"
	pathAllRoomPerson    = "/api/v5/get_all_numrsper"
	pathZhaoPracticeInfo = "/api/v5/get_zhao_practiceInfo"
	pathGiftZhaoPage     = "/api/v5/gift_zhao_page"
	pathZhaoPractice     = "/api/v5/zhao_practice"
	pathUpdateMapList    = "/api/v5/update_maplist"

	pathTestAddLoyal       = "/api/v5/test_add_loyal"
	pathTestInheritAffair  = "/api/v5/test_inherit_affair"
	pathTestInheritYinpiao = "/api/v5/test_inherit_yinpiao"
)

// Module implements the homeland HTTP contract.
type Module struct {
	service    *Service
	resp       officialapi.Responder
	proto      *protocol.Store
	log        *slog.Logger
	production bool
}

// Option adjusts module behaviour.
type Option func(*options)

type options struct {
	production bool
	landDB     *sql.DB
}

// WithLandDatabase makes the land market visible across roles in this database.
func WithLandDatabase(db *sql.DB) Option {
	return func(o *options) { o.landDB = db }
}

// WithProduction injects the official is_production() flag. When true the
// three test backdoors only answer requests whose uuid header contains
// "fzjhtest"; otherwise they 404 like the unregistered official routes.
func WithProduction(production bool) Option {
	return func(o *options) { o.production = production }
}

// New builds the module. Homestead state lives in the role document.
// A nil proto keeps the service alive without routes.
func New(roles *roledata.Service, economySvc *economy.Service, ledger *wallet.Ledger, counter *dataver.Counter, proto *protocol.Store, log *slog.Logger, opts ...Option) *Module {
	if log == nil {
		log = slog.Default()
	}
	cfg := options{}
	for _, opt := range opts {
		opt(&cfg)
	}
	content, err := loadContent()
	if err != nil {
		panic("homeland: loading embedded content: " + err.Error())
	}
	service, err := NewService(roles, economySvc, ledger, content, counter, log)
	if err != nil {
		panic("homeland: constructing service: " + err.Error())
	}
	service.landDB = cfg.landDB
	return &Module{
		service:    service,
		resp:       officialapi.NewResponder(proto, log),
		proto:      proto,
		log:        log,
		production: cfg.production,
	}
}

// guard repeats the official routes.php test-block condition:
//
//	if (!is_production() || strpos($req->getHeaderLine('uuid'), "fzjhtest") !== false)
//
// Non-production requests pass. In production only accounts whose uuid header
// contains "fzjhtest" pass; everyone else gets the same plain 404 as a route
// the official server never registered.
func (m *Module) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

func (m *Module) Name() string { return "homeland" }

func (m *Module) Migrations() fs.FS { return nil }

func (m *Module) Service() *Service { return m.service }

// Register mounts every route. Without protocol keys nothing is exposed.
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil || m.service == nil {
		return
	}
	for _, route := range m.routes() {
		mux.HandleFunc(route.method+" "+route.path, route.handler)
	}
}

type route struct {
	method  string
	path    string
	handler http.HandlerFunc
}

func (m *Module) routes() []route {
	return []route{
		{http.MethodPost, pathPutinFurniture, m.handlePutinFurniture},
		{http.MethodPost, pathRemoveFurniture, m.handleRemoveFurniture},
		{http.MethodPost, pathUploadFurniture, m.handleUploadFurnitureExtra},
		{http.MethodPost, pathRevampRoomAttr, m.handleRevampRoomAttr},
		{http.MethodPost, pathTransformRoom, m.handleTransformRoom},
		{http.MethodPost, pathExtensionRoom, m.handleExtensionRoom},
		{http.MethodPost, pathUpdateHomeAttr, m.handleUpdateHomeAttr},
		{http.MethodPost, pathPushAffair, m.handlePushAffair},
		{http.MethodPost, pathProcessAffair, m.handleProcessAffair},
		{http.MethodPost, pathProcessPayAffairs, m.handleProcessPayAffairs},
		{http.MethodPost, pathAffairList, m.handleAffairList},
		{http.MethodPost, pathRestoreUserMap, m.handleRestoreUserMap},
		{http.MethodPost, pathUploadMapExtra, m.handleUploadMapExtra},
		{http.MethodPost, pathGetClientData, m.handleGetClientData},
		{http.MethodPost, pathCKItemsList, m.handleCKItemsList},
		{http.MethodPost, pathUploadClientData, m.handleUploadClientData},

		{http.MethodPost, pathHouseStoreList, m.handleHouseStoreList},
		{http.MethodPost, pathBuyHomeland, m.handleBuyHomeland},
		{http.MethodPost, pathRenameHome, m.handleRenameHome},
		{http.MethodPost, pathLandStoreList, m.handleLandStoreList},
		{http.MethodPost, pathBiddingLand, m.handleBiddingLand},
		{http.MethodPost, pathGetBiddingLand, m.handleGetBiddingLand},
		{http.MethodGet, pathQueryBiddingInfo, m.handleQueryBiddingInfo},
		{http.MethodPost, pathMoveHomeLand, m.handleMoveHomeLand},
		{http.MethodPost, pathBiddingReturnPoint, m.handleBiddingReturnPoint},
		{http.MethodGet, pathManagePayment, m.handleManagePayment},
		{http.MethodPost, pathRecycleLand, m.handleRecycleLand},
		{http.MethodGet, pathLocationMax, m.handleLocationMax},
		{http.MethodPost, pathLocationMap, m.handleLocationMap},
		{http.MethodPost, pathShenshiReward, m.handleShenshiReward},
		{http.MethodPost, pathLandInfoByDP, m.handleLandInfoByDP},
		{http.MethodGet, pathHomelandCost, m.handleHomelandCost},

		{http.MethodPost, pathTestHomeland, m.handleTestHomeland},
		{http.MethodPost, pathEmployeeData, m.handleEmployeeData},
		{http.MethodPost, pathUpdateEmployee, m.handleUpdateEmployeeData},
		{http.MethodPost, pathUpdateEmployeeEx, m.handleUpdateEmployeeExtra},
		{http.MethodGet, pathEmployeeList, m.handleEmployeeList},
		{http.MethodPost, pathAddEmployee, m.handleAddEmployee},
		{http.MethodPost, pathDeleteEmployee, m.handleDeleteEmployee},
		{http.MethodPost, pathSaveEmployeeList, m.handleSaveEmployeeList},
		{http.MethodPost, pathAllPersons, m.handleAllPersons},
		{http.MethodPost, pathUseHomebw, m.handleUseHomebw},
		{http.MethodPost, pathGuaikeReward, m.handleGuaikeReward},
		{http.MethodPost, pathGMListEmployees, m.handleGMListEmployees},
		{http.MethodPost, pathGMSetTrait, m.handleGMSetPersonTrait},

		{http.MethodPost, pathForgetZhaoPage, m.handleForgetZhaoPage},
		{http.MethodPost, pathAllRoomPerson, m.handleAllRoomPerson},
		{http.MethodPost, pathZhaoPracticeInfo, m.handleZhaoPracticeInfo},
		{http.MethodPost, pathGiftZhaoPage, m.handleGiftZhaoPage},
		{http.MethodPost, pathZhaoPractice, m.handleZhaoPractice},
		{http.MethodPost, pathUpdateMapList, m.handleUpdateMapList},

		{http.MethodGet, pathTestAddLoyal, m.guard(m.handleTestAddLoyal)},
		{http.MethodGet, pathTestInheritAffair, m.guard(m.handleTestInheritAffair)},
		{http.MethodGet, pathTestInheritYinpiao, m.guard(m.handleTestInheritYinpiao)},
	}
}

// OfficialPatterns lists the routes implemented here so officialapi's fallback
// does not answer them.
func (m *Module) OfficialPatterns() []string {
	routes := m.routes()
	out := make([]string, 0, len(routes))
	for _, route := range routes {
		out = append(out, route.method+" "+route.path)
	}
	return out
}

var _ module.Module = (*Module)(nil)

// ok writes a success response. Map data always carries dataVer; array data
// keeps dataVer at the envelope level because the client iterates data itself.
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
		if _, ok := typed["dataVer"]; !ok {
			typed["dataVer"] = m.service.nextDataVer()
		}
		payload["data"] = typed
	default:
		payload["data"] = typed
		payload["dataVer"] = m.service.nextDataVer()
	}
	m.resp.Business(w, r, payload)
}

func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if code, message, ok := failMessage(err); ok {
		m.resp.Error(w, r, code, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, 1, "获取存档失败")
		return
	}
	m.log.Error("homeland request failed", "path", r.URL.Path, "err", err)
	m.resp.Error(w, r, 3, "服务器繁忙，请稍后再试")
}

// failWith writes an official error that still carries data (bidding errcode
// 2 is read by the client as data.high_price/high_name).
func (m *Module) failWith(w http.ResponseWriter, r *http.Request, code int, message string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if _, ok := data["dataVer"]; !ok {
		data["dataVer"] = m.service.nextDataVer()
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": code,
		"errmsg":  message,
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

func (m *Module) respond(w http.ResponseWriter, r *http.Request, data any, err error) {
	if err != nil {
		if code, message, ok := failMessage(err); ok {
			if payload, isMap := data.(map[string]any); isMap && len(payload) > 0 {
				m.failWith(w, r, code, message, payload)
				return
			}
		}
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

func (m *Module) account(r *http.Request) (string, int64) {
	return officialapi.AccountID(r), officialapi.UserID(r)
}

// ---------------------------------------------------------------- furniture

func (m *Module) handlePutinFurniture(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.PutinFurniture(r.Context(), account, user,
		stringParam(body, "mid"), stringParam(body, "fjId", "roomId"),
		stringParam(body, "jjId", "furnitureId"), objectParam(body, "extra"),
		stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleRemoveFurniture(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.RemoveFurniture(r.Context(), account, user,
		stringParam(body, "mid"), stringParam(body, "fid"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleUploadFurnitureExtra(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	attrs := objectListParam(body, "attr")
	if attrs == nil {
		attrs = []map[string]any{body}
	}
	data, err := m.service.UploadFurnitureExtra(r.Context(), account, user, stringParam(body, "mid"), attrs, stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleRevampRoomAttr(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	attr := objectParam(body, "attr")
	if len(attr) == 0 && stringParam(body, "desc") != "" {
		attr = map[string]any{"desc": stringParam(body, "desc")}
	}
	data, err := m.service.RevampRoomAttr(r.Context(), account, user,
		stringParam(body, "mid"), stringParam(body, "fjId", "roomId", "id"), attr,
		stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleTransformRoom(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	point, _, _ := intParam(body, "point")
	account, user := m.account(r)
	data, err := m.service.TransformRoom(r.Context(), account, user,
		stringParam(body, "mid"), stringParam(body, "fjId", "roomId"), objectParam(body, "attr"), point, stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleExtensionRoom(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ExtensionRoom(r.Context(), account, user,
		stringParam(body, "mid"), objectListParam(body, "attr"), stringMatrixParam(body, "upload"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleUpdateHomeAttr(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.UpdateHomeAttr(r.Context(), account, user, stringParam(body, "mid"),
		objectParam(body, "fj_update"), objectParam(body, "pr_update"),
		objectParam(body, "jj_update"), objectParam(body, "cost"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handlePushAffair(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.PushAffair(r.Context(), account, user, stringParam(body, "mid"), body)
	m.respond(w, r, data, err)
}

func (m *Module) handleProcessAffair(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	aid, _, err := intParam(body, "aid")
	if err != nil {
		m.fail(w, r, failf(1, "参数异常"))
		return
	}
	var processType *int64
	if value, present, err := intParam(body, "process_type"); err == nil && present {
		processType = &value
	}
	account, user := m.account(r)
	data, err := m.service.ProcessAffair(r.Context(), account, user, stringParam(body, "mid"), aid,
		stringParam(body, "deal_type"), processType)
	m.respond(w, r, data, err)
}

func (m *Module) handleProcessPayAffairs(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ProcessPayAffairs(r.Context(), account, user, stringParam(body, "mid"), intListParam(body, "aids"))
	m.respond(w, r, data, err)
}

func (m *Module) handleAffairList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	limit, _, _ := intParam(body, "limit")
	if value := r.PathValue("limit"); value != "" {
		if parsed, err := parseInt64(value); err == nil {
			limit = parsed
		}
	}
	bizType, present, _ := intParam(body, "biz_type")
	if !present {
		bizType = -1
	}
	account, user := m.account(r)
	rows, err := m.service.AffairList(r.Context(), account, user, stringParam(body, "mid"), limit, bizType)
	m.respond(w, r, rows, err)
}

func (m *Module) handleRestoreUserMap(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.RestoreUserMap(r.Context(), account, user, stringParam(body, "mid"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleUploadMapExtra(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	point, _, _ := intParam(body, "point")
	account, user := m.account(r)
	data, err := m.service.UploadMapExtra(r.Context(), account, user, stringParam(body, "mid"), objectParam(body, "attr"), point, stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleGetClientData(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	offset, _, _ := intParam(body, "offset")
	account, user := m.account(r)
	data, err := m.service.ClientData(r.Context(), account, user, stringParam(body, "type"), offset)
	m.respond(w, r, data, err)
}

func (m *Module) handleCKItemsList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.CKItemsList(r.Context(), account, user, stringParam(body, "uid"), stringParam(body, "ckname"))
	m.respond(w, r, data, err)
}

func (m *Module) handleUploadClientData(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.UploadClientData(r.Context(), account, user, stringParam(body, "type"), objectParam(body, "data"))
	m.respond(w, r, data, err)
}

// ---------------------------------------------------------------- house store

// handleHouseStoreList serves get_house_store_list. The official shop is the
// 房契 (house deed) store, separate from the 地皮 store below.
func (m *Module) handleHouseStoreList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.HouseStoreList(r.Context(), account, user,
		stringParam(body, "npcId"), stringParam(body, "is_refresh"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleBuyHomeland(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.BuyHomeland(r.Context(), account, user,
		stringParam(body, "fqId"), stringParam(body, "npcId"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleRenameHome(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	point, _, err := intParam(body, "point")
	if err != nil {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.RenameHome(r.Context(), account, user,
		stringParam(body, "new_name"), stringParam(body, "mid"), point, stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

// ---------------------------------------------------------------- land

func (m *Module) handleLandStoreList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.LandStoreList(r.Context(), account, user,
		stringParam(body, "fbId", "mapId"), stringParam(body, "npcId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleBiddingLand(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	price, _, err := intParam(body, "price")
	if err != nil {
		m.fail(w, r, failf(1, "参数异常"))
		return
	}
	account, user := m.account(r)
	data, code, err := m.service.BiddingLand(r.Context(), account, user,
		stringParam(body, "dpId"), stringParam(body, "npcId"), price)
	if err != nil {
		if code == 2 {
			m.failWith(w, r, 2, err.Error(), data)
			return
		}
		m.fail(w, r, err)
		return
	}
	m.ok(w, r, data)
}

func (m *Module) handleGetBiddingLand(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.GetBiddingLand(r.Context(), account, user, stringParam(body, "dpId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleQueryBiddingInfo(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.QueryBiddingInfo(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleMoveHomeLand(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.MoveHomeLand(r.Context(), account, user, stringParam(body, "dpId"), stringParam(body, "mid"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleBiddingReturnPoint(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.GetBiddingReturnPoint(r.Context(), account, user, stringParam(body, "dpId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleManagePayment(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.ManagePayment(r.Context(), account, user, r.PathValue("dpId"), "")
	m.respond(w, r, data, err)
}

func (m *Module) handleRecycleLand(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.RecycleLand(r.Context(), account, user, stringParam(body, "dpId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleLocationMax(w http.ResponseWriter, r *http.Request) {
	index := int64(1)
	if parsed, err := parseInt64(r.PathValue("itype")); err == nil {
		index = parsed
	}
	account, user := m.account(r)
	data, err := m.service.LocationMax(r.Context(), account, user, index)
	m.respond(w, r, data, err)
}

func (m *Module) handleLocationMap(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.LocationMap(r.Context(), account, user, locMarkParam(body))
	m.respond(w, r, data, err)
}

func (m *Module) handleShenshiReward(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	rtype, present, err := intParam(body, "type")
	if err != nil || !present {
		m.fail(w, r, failf(1, "invalid param"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.ShenshiReward(r.Context(), account, user, stringParam(body, "mid"), rtype,
		stringParam(body, "objId"), body["up_data"])
	m.respond(w, r, data, err)
}

func (m *Module) handleLandInfoByDP(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.LandInfoByDP(r.Context(), account, user, stringParam(body, "dpId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleHomelandCost(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.HomelandCost(r.Context(), account, user, r.PathValue("mid"))
	m.respond(w, r, data, err)
}

// ---------------------------------------------------------------- life

func (m *Module) handleTestHomeland(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.TestHomeland(r.Context(), account, user, r.PathValue("type"), body)
	m.respond(w, r, data, err)
}

// ---------------------------------------------------------------- person

func (m *Module) handleEmployeeData(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.EmployeeData(r.Context(), account, user, stringParam(body, "mid"), stringParam(body, "objId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleUpdateEmployeeData(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	zcVal, _ := floatParam(body, "zc_val")
	currency, _, _ := intParam(body, "currency")
	account, user := m.account(r)
	data, err := m.service.UpdateEmployeeData(r.Context(), account, user, stringParam(body, "mid"),
		stringParam(body, "objId"), stringParam(body, "zc_type"), zcVal, currency)
	m.respond(w, r, data, err)
}

func (m *Module) handleUpdateEmployeeExtra(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.UpdateEmployeeExtra(r.Context(), account, user, stringParam(body, "mid"), objectListParam(body, "up_data"))
	m.respond(w, r, data, err)
}

func (m *Module) handleEmployeeList(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.EmployeeList(r.Context(), account, user, r.PathValue("npcId"), r.PathValue("mid"))
	m.respond(w, r, data, err)
}

func (m *Module) handleAddEmployee(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.AddEmployee(r.Context(), account, user,
		stringParam(body, "hid"), stringParam(body, "objId"), stringParam(body, "mid"),
		stringParam(body, "npcId"), objectParam(body, "push_data"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleDeleteEmployee(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.DeleteEmployee(r.Context(), account, user, stringParam(body, "mid"), stringParam(body, "objId"))
	m.respond(w, r, data, err)
}

func (m *Module) handleSaveEmployeeList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	typ, _, _ := intParam(body, "type")
	account, user := m.account(r)
	data, err := m.service.SaveEmployeeList(r.Context(), account, user,
		stringParam(body, "npcId"), stringParam(body, "mid"), typ, objectListParam(body, "list"), stringParam(body, "ver"))
	m.respond(w, r, data, err)
}

func (m *Module) handleAllPersons(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.AllPersons(r.Context(), account, user, stringParam(body, "mid"), stringParam(body, "job"))
	m.respond(w, r, data, err)
}

func (m *Module) handleUseHomebw(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	zcVal, _ := floatParam(body, "zc_val")
	account, user := m.account(r)
	data, err := m.service.UseHomebw(r.Context(), account, user, stringParam(body, "mid"),
		stringParam(body, "prId"), stringParam(body, "bwid"), zcVal)
	m.respond(w, r, data, err)
}

func (m *Module) handleGuaikeReward(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	isMenke, present, err := intParam(body, "isMenKe")
	if err != nil || !present {
		isMenke = 0
	}
	guaikeLv, _, _ := intParam(body, "guaikeLv")
	account, user := m.account(r)
	data, err := m.service.GuaikeReward(r.Context(), account, user, isMenke,
		stringParam(body, "menKeId"), stringParam(body, "mid"), guaikeLv)
	m.respond(w, r, data, err)
}

func (m *Module) handleGMListEmployees(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.GMListEmployees(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleGMSetPersonTrait(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	slot, _, _ := intParam(body, "slot")
	account, user := m.account(r)
	data, err := m.service.GMSetPersonTrait(r.Context(), account, user,
		stringParam(body, "mid"), stringParam(body, "objId", "rwId"), slot,
		stringParam(body, "traitId", "trait_id"))
	m.respond(w, r, data, err)
}

func (m *Module) handleForgetZhaoPage(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.ForgetZhaoPage(r.Context(), account, user,
		stringParam(body, "npcId"), stringParam(body, "zhaoId"), stringParam(body, "mid"))
	m.respond(w, r, data, err)
}

func (m *Module) handleAllRoomPerson(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	actionType, present, convErr := intParam(body, "actionType")
	if convErr != nil || !present {
		actionType = 3
	}
	account, user := m.account(r)
	data, err := m.service.GetAllRoomPerson(r.Context(), account, user,
		stringParam(body, "mid"), actionType)
	m.respond(w, r, data, err)
}

func (m *Module) handleZhaoPracticeInfo(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	currencyVersion, _, _ := intParam(body, "currencyVersion")
	account, user := m.account(r)
	data, err := m.service.GetZhaoPracticeInfo(r.Context(), account, user,
		stringParam(body, "npcId"), stringParam(body, "mid"), currencyVersion)
	m.respond(w, r, data, err)
}

func (m *Module) handleGiftZhaoPage(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	account, user := m.account(r)
	data, err := m.service.GiftZhaoPage(r.Context(), account, user,
		stringParam(body, "npcId"), stringParam(body, "zhaoId"), stringParam(body, "mid"))
	m.respond(w, r, data, err)
}

func (m *Module) handleZhaoPractice(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	typ, _, typeErr := intParam(body, "type")
	if typeErr != nil {
		typ = -1
	}
	price, present, priceErr := intParam(body, "price")
	if priceErr != nil || !present {
		price = -1
	}
	currencyVersion, _, _ := intParam(body, "currencyVersion")
	account, user := m.account(r)
	data, err := m.service.ZhaoPractice(r.Context(), account, user,
		stringParam(body, "npcId"), stringParam(body, "mid"), stringParam(body, "zhaoId"),
		typ, price, currencyVersion)
	m.respond(w, r, data, err)
}

func (m *Module) handleUpdateMapList(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	typ, present, convErr := intParam(body, "type")
	if convErr != nil || !present {
		typ = 1
	}
	fbID := stringParam(body, "fbId")
	if fbID == "" {
		fbID = "fb10"
	}
	account, user := m.account(r)
	data, err := m.service.UpdateMapList(r.Context(), account, user, typ, fbID,
		stringParam(body, "new_userid"))
	m.respond(w, r, data, err)
}

func (m *Module) handleTestAddLoyal(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.AddDailyLoyal(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleTestInheritAffair(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.InheritAffair(r.Context(), account, user)
	m.respond(w, r, data, err)
}

func (m *Module) handleTestInheritYinpiao(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	data, err := m.service.InheritYinpiao(r.Context(), account, user)
	m.respond(w, r, data, err)
}
