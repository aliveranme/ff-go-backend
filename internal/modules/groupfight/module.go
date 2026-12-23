package groupfight

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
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

// 官方路由 (routes.php:271-297)。
const (
	pathFightProcess    = "POST /api/v5/fight_process"
	pathJoinRoom        = "GET /api/v5/join_room"
	pathRoomSort        = "GET /api/v5/get_roomsort"
	pathBuyBuff         = "POST /api/v5/buy_buff"
	pathPointExchange   = "POST /api/v5/point_exchange"
	pathExchangeInfo    = "GET /api/v5/get_exshop_info"
	pathRewardList      = "GET /api/v5/get_group_reward_list"
	pathRefreshReward   = "POST /api/v5/refresh_group_reward"
	pathChoosePromotion = "GET /api/v5/choose_promotion"
	pathCronJiuling     = "GET /api/v5/cron_add_jiubuff"
	pathCronSettlement  = "GET /api/v5/cron_gen_group_reward"
)

var officialPatterns = []string{
	pathFightProcess,
	pathJoinRoom,
	pathRoomSort,
	pathBuyBuff,
	pathPointExchange,
	pathExchangeInfo,
	pathRewardList,
	pathRefreshReward,
	pathChoosePromotion,
	pathCronJiuling,
	pathCronSettlement,
}

// Module 实现分组对抗域的官方 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	proto   *protocol.Store
	log     *slog.Logger
}

// New 构造分组对抗模块; proto 为空时只保留服务, 不挂路由。
func New(
	roles *roledata.Service,
	eco *economy.Service,
	ledger *wallet.Ledger,
	versions *dataver.Counter,
	proto *protocol.Store,
	log *slog.Logger,
	opts ...Option,
) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	service, err := NewService(roles, eco, ledger, versions, content, log, opts...)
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
func (m *Module) Name() string { return "groupfight" }

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Migrations returns the SQLite schema for rooms and pending notices.
func (m *Module) Migrations() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic(err)
	}
	return sub
}

// Service 暴露领域服务供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 11 条官方的分组对抗路由。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathJoinRoom, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.JoinRoom(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathRoomSort, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.Board(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathFightProcess, m.endpoint(func(r *http.Request, params map[string]any) (any, error) {
		req, err := parseFightRequest(params)
		if err != nil {
			return nil, err
		}
		return m.service.FightProcess(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), req)
	}))
	mux.HandleFunc(pathBuyBuff, m.endpoint(func(r *http.Request, params map[string]any) (any, error) {
		return m.service.BuyBuff(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), paramString(params, "buff_id"))
	}))
	mux.HandleFunc(pathPointExchange, m.endpoint(func(r *http.Request, params map[string]any) (any, error) {
		return m.service.PointExchange(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), paramString(params, "itemId"))
	}))
	mux.HandleFunc(pathExchangeInfo, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.ExchangeInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathRewardList, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.RewardList(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathRefreshReward, m.endpoint(func(r *http.Request, params map[string]any) (any, error) {
		return m.service.RefreshReward(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), paramString(params, "type"))
	}))
	mux.HandleFunc(pathChoosePromotion, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.ChoosePromotion(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathCronJiuling, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.CronJiuling(r.Context())
	}))
	mux.HandleFunc(pathCronSettlement, m.endpoint(func(r *http.Request, _ map[string]any) (any, error) {
		if m.service.singlePlayer {
			return map[string]any{}, nil // The endpoint already settled expired rooms.
		}
		return m.service.CronSettlement(r.Context())
	}))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	out := make([]string, len(officialPatterns))
	copy(out, officialPatterns)
	return out
}

var _ module.Module = (*Module)(nil)

// endpoint 统一解密请求、合并参数并映射业务错误。
func (m *Module) endpoint(fn func(*http.Request, map[string]any) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		plain, err := m.resp.Decode(r)
		if err != nil {
			m.fail(w, r, failf(err, "请求解析失败"))
			return
		}
		params, err := decodeParams(plain)
		if err != nil {
			m.fail(w, r, failf(err, "请求 JSON 无效"))
			return
		}
		for key, values := range r.URL.Query() {
			if len(values) > 0 {
				if _, exists := params[key]; !exists {
					params[key] = values[0]
				}
			}
		}
		if m.service.singlePlayer {
			if err := m.service.settleExpiredRooms(r.Context()); err != nil {
				m.fail(w, r, err)
				return
			}
		}
		data, err := fn(r, params)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, data)
	}
}

func decodeParams(raw []byte) (map[string]any, error) {
	params := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return params, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, err
	}
	for key, value := range body {
		params[key] = value
	}
	return params, nil
}

// ok 写出官方成功应答; 对象数据补进程级单调 dataVer。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data any) {
	if data == nil {
		data = map[string]any{}
	}
	if object, ok := data.(map[string]any); ok {
		if _, exists := object["dataVer"]; !exists {
			object["dataVer"] = m.service.versions.Next()
		}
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
	if message, ok := businessMessage(err); ok {
		m.resp.Error(w, r, codeBusiness, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, codeBusiness, "角色存档不存在")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	if errors.Is(err, ErrCorruptState) {
		m.resp.Error(w, r, codeBusiness, "分组对抗状态读取失败")
		return
	}
	m.log.Error("groupfight request failed", "path", r.URL.Path, "err", fmt.Sprint(err))
	m.resp.Error(w, r, codeInternal, "服务器内部错误")
}
