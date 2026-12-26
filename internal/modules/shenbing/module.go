package shenbing

import (
	"bytes"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由（routes.php:249,251,258,723,762,769,771,1640,1644）与两条
// Python 私服补充端点（官方路由表里没有 make_weapon/remove_yuanbao）。
const (
	pathBlockedWord  = "/api/v5/contains_blocked_word"
	pathRandomDesc   = "/api/v5/get_random_weapon_desc/{type}"
	pathUserShenbing = "/api/v5/get_user_shenbings"
	pathGetCuilian   = "/api/v5/get_weapon_cuilian_num"
	pathIncrCuilian  = "/api/v5/incr_weapon_cuilian_num"
	pathMartial      = "/api/v5/martial_upgrade"
	pathDataState    = "/api/v5/update_data_state"
	pathUpgrade      = "/api/v5/upgrade_weapon"
	pathZhao         = "/api/v5/zhao_upgrade"

	// 以下两条不是官方后台路由，按客户端 HttpManager 的既有 URL 注册。
	pathMakeWeapon = "/api/v5/make_weapon"
	pathRemoveYB   = "/api/v5/remove_yuanbao/{num}/{trans_id}"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module 实现神兵/武器域的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New 构造神兵模块；proto 为空时只保留服务，不挂路由。
func New(db *sql.DB, roles *roledata.Service, economySvc *economy.Service, versions *dataver.Counter, proto *protocol.Store, log *slog.Logger) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	if db == nil {
		return nil, errors.New("shenbing: SQLite database is required")
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	service, err := NewService(roles, economySvc, versions, content, newStore(db), log)
	if err != nil {
		return nil, err
	}
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		proto:   proto,
		log:     log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "shenbing" }

// Migrations 返回账号级账本表（淬炼/数据状态/元宝流水/幂等回执）。
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic("shenbing: embedded migrations missing: " + err.Error())
	}
	return sub
}

// Service 暴露领域服务，供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 11 条端点。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.proto == nil || m.service == nil || mux == nil {
		return
	}
	mux.HandleFunc("POST "+pathBlockedWord, m.wrap(m.handleBlockedWord))
	mux.HandleFunc("GET "+pathRandomDesc, m.wrap(m.handleRandomDesc))
	mux.HandleFunc("GET "+pathUserShenbing, m.wrap(m.handleUserShenbings))
	mux.HandleFunc("POST "+pathGetCuilian, m.wrap(m.handleGetCuilian))
	mux.HandleFunc("POST "+pathIncrCuilian, m.wrap(m.handleIncrCuilian))
	mux.HandleFunc("POST "+pathMakeWeapon, m.wrap(m.handleMakeWeapon))
	mux.HandleFunc("POST "+pathMartial, m.wrap(m.handleMartial))
	mux.HandleFunc("GET "+pathRemoveYB, m.wrap(m.handleRemoveYuanbao))
	mux.HandleFunc("POST "+pathDataState, m.wrap(m.handleDataState))
	mux.HandleFunc("POST "+pathUpgrade, m.wrap(m.handleUpgrade))
	mux.HandleFunc("POST "+pathZhao, m.wrap(m.handleZhao))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现；补充端点不在此列。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"POST " + pathBlockedWord,
		"GET " + pathRandomDesc,
		"GET " + pathUserShenbing,
		"POST " + pathGetCuilian,
		"POST " + pathIncrCuilian,
		"POST " + pathMartial,
		"POST " + pathDataState,
		"POST " + pathUpgrade,
		"POST " + pathZhao,
	}
}

var _ module.Module = (*Module)(nil)

// request 是解析后的请求上下文。
type request struct {
	http    *http.Request
	account string
	userID  int64
	body    map[string]any
}

func (m *Module) wrap(fn func(*request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := officialapi.UserID(r)
		if userID <= 0 {
			m.fail(w, r, 1, "缺少角色标识")
			return
		}
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, 1, "请求解析失败")
			return
		}
		req := &request{
			http: r, account: officialapi.AccountID(r), userID: userID, body: body,
		}
		data, err := fn(req)
		if err != nil {
			code, message := reason(err)
			if code == 3 {
				m.log.Error("shenbing request failed", "path", r.URL.Path, "err", err)
			}
			m.failWithData(w, r, code, message, faultData(err))
			return
		}
		m.ok(w, r, data)
	}
}

func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, err
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any) {
	payload := map[string]any{"errcode": 0, "rand_t": officialapi.RandT()}
	if data != nil {
		payload["data"] = data
	}
	m.resp.Business(w, r, payload)
}

func (m *Module) fail(w http.ResponseWriter, r *http.Request, code int, message string) {
	m.failWithData(w, r, code, message, nil)
}

func (m *Module) failWithData(w http.ResponseWriter, r *http.Request, code int, message string, data map[string]any) {
	payload := map[string]any{"errcode": code, "rand_t": officialapi.RandT()}
	if message != "" {
		payload["errmsg"] = message
	}
	if len(data) > 0 {
		payload["data"] = data
	}
	m.resp.Business(w, r, payload)
}

// value 读正文/query 参数（正文优先）。
func (req *request) value(name string) (any, bool) {
	if value, ok := req.body[name]; ok {
		return value, true
	}
	values := req.http.URL.Query()
	if len(values) > 0 {
		if list, ok := values[name]; ok && len(list) > 0 {
			return list[0], true
		}
	}
	return nil, false
}

func (req *request) text(name string) (string, bool) {
	value, ok := req.value(name)
	if !ok {
		return "", false
	}
	return stringValue(value), true
}

func (req *request) integer(name string) (int64, bool) {
	value, ok := req.value(name)
	if !ok {
		return 0, false
	}
	return asInt64(value)
}

func (m *Module) handleBlockedWord(req *request) (any, error) {
	text, ok := req.text("s")
	if !ok {
		return nil, failf(2, "参数错误")
	}
	if _, err := m.service.BlockedWord(req.http.Context(), text); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

func (m *Module) handleRandomDesc(req *request) (any, error) {
	return m.service.RandomWeaponDesc(req.http.Context(), req.http.PathValue("type"))
}

func (m *Module) handleUserShenbings(req *request) (any, error) {
	return m.service.UserShenbings(req.http.Context(), req.account, req.userID)
}

func (m *Module) handleGetCuilian(req *request) (any, error) {
	wid, _ := req.text("wid")
	itemID, _ := req.text("itemId")
	return m.service.CuilianNums(req.http.Context(), req.account, req.userID, wid, itemID)
}

func (m *Module) handleIncrCuilian(req *request) (any, error) {
	wid, ok := req.text("wid")
	if !ok || wid == "" {
		return nil, failf(1, "")
	}
	raw, ok := req.value("results")
	if !ok {
		return nil, failf(1, "")
	}
	results, err := parseCuilianResults(raw)
	if err != nil || len(results) == 0 {
		return nil, failf(1, "")
	}
	sum, ok := req.integer("sum")
	if !ok || sum < 0 {
		return nil, failf(1, "")
	}
	if _, err := m.service.IncrCuilian(req.http.Context(), req.account, req.userID, CuilianUpload{
		WeaponID: wid, Results: results, Sum: sum,
	}); err != nil {
		return nil, err
	}
	return nil, nil
}

func parseCuilianResults(raw any) (map[string][2]int64, error) {
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, errors.New("shenbing: results must be an object")
	}
	out := make(map[string][2]int64, len(object))
	for itemID, entry := range object {
		itemID = stringValue(itemID)
		if itemID == "" {
			continue
		}
		node, ok := entry.(map[string]any)
		if !ok {
			return nil, errors.New("shenbing: cuilian entry must be an object")
		}
		success, _ := asInt64(node["sucNum"])
		failure, _ := asInt64(node["defNum"])
		out[itemID] = [2]int64{success, failure}
	}
	return out, nil
}

func (m *Module) handleMakeWeapon(req *request) (any, error) {
	weaponType, _ := req.integer("weapon_type")
	name, _ := req.text("weapon_name")
	color, _ := req.integer("weapon_color")
	return m.service.MakeWeapon(req.http.Context(), req.account, req.userID, weaponType, name, color)
}

func (m *Module) handleMartial(req *request) (any, error) {
	bid, ok := req.text("id")
	if !ok {
		return nil, failf(1, "参数出错")
	}
	martialID, ok := req.text("martial_id")
	if !ok {
		return nil, failf(1, "参数出错")
	}
	version, ok := req.integer("currencyVersion")
	if !ok {
		return nil, failf(1, "参数出错")
	}
	return m.service.MartialUpgrade(req.http.Context(), req.account, req.userID, bid, martialID, version)
}

func (m *Module) handleRemoveYuanbao(req *request) (any, error) {
	num, err := parsePathInt(req.http.PathValue("num"))
	transID := req.http.PathValue("trans_id")
	if err != nil || num <= 0 {
		return nil, failDataf(1, "消耗数量不正确", map[string]any{
			"num": num, "trans_id": transID, "yuanbao": int64(0),
		})
	}
	if transID == "" {
		return nil, failDataf(1, "缺少交易流水号", map[string]any{
			"num": num, "trans_id": transID, "yuanbao": int64(0),
		})
	}
	return m.service.RemoveYuanbao(req.http.Context(), req.account, req.userID, num, transID)
}

func (m *Module) handleDataState(req *request) (any, error) {
	id, ok := req.text("id")
	if !ok {
		return nil, failf(1, "参数错误")
	}
	state, ok := req.integer("state")
	if !ok {
		return nil, failf(1, "参数错误")
	}
	return m.service.UpdateDataState(req.http.Context(), req.account, req.userID, id, state)
}

func (m *Module) handleUpgrade(req *request) (any, error) {
	weaponType, okType := req.integer("weapon_type")
	_, okGold := req.value("weapon_gold_level")
	_, okNeili := req.value("weapon_neili_level")
	if !okType || !okGold || !okNeili {
		return nil, failf(1, "invalid param")
	}
	name, _ := req.text("weapon_name")
	color, _ := req.integer("weapon_color")
	goldLevel, _ := req.integer("weapon_gold_level")
	neiliLevel, _ := req.integer("weapon_neili_level")
	neiliCast, _ := req.integer("weapon_neilicast")
	goldCast, _ := req.integer("weapon_goldcast")
	return m.service.UpgradeWeapon(req.http.Context(), req.account, req.userID,
		weaponType, name, color, goldLevel, neiliLevel, neiliCast, goldCast)
}

func (m *Module) handleZhao(req *request) (any, error) {
	bid, ok := req.text("id")
	if !ok {
		return nil, failf(1, "参数出错")
	}
	zhaoID, ok := req.text("zhao_id")
	if !ok {
		return nil, failf(1, "参数出错")
	}
	version, ok := req.integer("currencyVersion")
	if !ok || version <= 0 {
		return nil, failf(1, "参数出错")
	}
	return m.service.ZhaoUpgrade(req.http.Context(), req.account, req.userID, bid, zhaoID, version)
}

func parsePathInt(raw string) (int64, error) {
	value, ok := asInt64(raw)
	if !ok {
		return 0, errors.New("shenbing: invalid integer")
	}
	return value, nil
}
