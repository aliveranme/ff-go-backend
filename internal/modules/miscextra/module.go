package miscextra

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/module"
	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// 官方路由 (routes.php)。这 20 条接口原先分散在 7 个 controller, 客户端
// HttpManager 里也是逐条散落的 URL; 本模块按 Python fz_api/misc_extra.py
// 的兼容契约把它们收在一个纵切片里。
const (
	pathGetBoard           = "POST /api/v5/get_board/{board_type}"
	pathRankList2          = "GET /api/v5/get_rank_list_2"
	pathRankList3          = "POST /api/v5/get_rank_list_3"
	pathRankList4          = "POST /api/v5/get_rank_list_4"
	pathUserDesignation    = "GET /api/v5/get_user_designation"
	pathMicroAllBoard      = "POST /api/v5/get_micro_all_board"
	pathMicroSingleBoard   = "POST /api/v5/get_micro_single_board/{board_type}"
	pathCheckEmailWhite    = "/api/v5/check_email_white"
	pathExchangeYashi      = "POST /api/v5/exchange_yashi_welfare_reward"
	pathJoinFamily         = "POST /api/v5/join_family"
	pathSectSupportShop    = "POST /api/v5/get_sect_supportShop"
	pathBuySectSupport     = "POST /api/v5/buy_sect_supportGoods"
	pathPVPVerify          = "POST /api/v5/pvp_roleData_verify"
	pathReportGainLog      = "POST /api/v5/report_gain_log"
	pathCheckUserGainLog   = "GET /api/v5/check_user_gain_log"
	pathRechargeInfo       = "GET /api/v5/get_recharge_benefits_info"
	pathRechargeReward     = "POST /api/v5/get_recharge_benefits_reward"
	pathChallengeTaskInfo  = "GET /api/v5/get_challengemap_task_info/{activity_id}"
	pathChallengeTaskClaim = "POST /api/v5/get_challengemap_task_reward"
	pathMerchantEventInfo  = "POST /api/v5/get_merchant_event_info"
)

// Module 实现这批散装官方接口的 HTTP 契约。
type Module struct {
	service *Service
	resp    officialapi.Responder
	log     *slog.Logger
}

// New 构造模块; proto 为空时只保留服务, 不挂路由。
func New(roles *roledata.Service, eco *economy.Service, versions *dataver.Counter, ledger *wallet.Ledger, proto *protocol.Store, log *slog.Logger) (*Module, error) {
	if log == nil {
		log = slog.Default()
	}
	content, err := loadContent()
	if err != nil {
		return nil, err
	}
	service, err := NewService(roles, eco, versions, ledger, content, log)
	if err != nil {
		return nil, err
	}
	return &Module{
		service: service,
		resp:    officialapi.NewResponder(proto, log),
		log:     log,
	}, nil
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "miscextra" }

// Migrations 实现 module.Module: 状态在角色档 _miscextra, 无独立表。
func (m *Module) Migrations() fs.FS { return nil }

// Service 暴露领域服务, 供测试与组合根使用。
func (m *Module) Service() *Service { return m.service }

// Register 挂载 20 条官方路由 (check_email_white 同时挂 POST 与 GET;
// get_rank_list_2 / get_user_designation / 微服务榜另挂一个历史方法别名)。
func (m *Module) Register(mux *http.ServeMux) {
	if m == nil || m.service == nil || m.resp.Proto == nil || mux == nil {
		return
	}
	mux.HandleFunc(pathGetBoard, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		raw := strings.TrimSpace(r.PathValue("board_type"))
		boardType := int64(1)
		if raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed <= 0 {
				return nil, fail(codeBusiness, "排行榜不存在或已关闭")
			}
			boardType = parsed
		}
		page := number(params["page"])
		if page <= 0 {
			page = 1
		}
		_, hasPage := params["page"]
		return m.service.GetBoard(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), boardType, page, hasPage)
	}))
	rankList2 := m.endpointValue(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.RankList2(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	})
	mux.HandleFunc(pathRankList2, rankList2)
	// 官方 routes.php 是 GET; 同时挂 POST 供旧调用方复用同一处理函数。
	mux.HandleFunc("POST /api/v5/get_rank_list_2", rankList2)
	mux.HandleFunc(pathRankList3, m.endpointValue(func(r *http.Request, params map[string]any) (any, error) {
		if _, ok := params["page"]; !ok {
			return nil, fail(codeParam, "参数错误")
		}
		page := number(params["page"])
		row := number(params["row"])
		total := number(params["total"])
		return m.service.RankList3(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), page, row, total)
	}))
	mux.HandleFunc(pathRankList4, m.endpointValue(func(r *http.Request, _ map[string]any) (any, error) {
		return m.service.RankList4(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	designation := m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.UserDesignation(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	})
	mux.HandleFunc(pathUserDesignation, designation)
	mux.HandleFunc("POST /api/v5/get_user_designation", designation)
	microAll := m.endpointValue(func(r *http.Request, params map[string]any) (any, error) {
		page := number(params["page"])
		if page <= 0 {
			page = 1
		}
		return m.service.MicroAllBoards(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), page)
	})
	mux.HandleFunc(pathMicroAllBoard, microAll)
	mux.HandleFunc("GET /api/v5/get_micro_all_board", microAll)
	microSingle := m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		raw := strings.TrimSpace(r.PathValue("board_type"))
		boardType := int64(0)
		if raw != "" {
			parsed, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsed <= 0 {
				return nil, fail(codeBusiness, "排行榜不存在或已关闭")
			}
			boardType = parsed
		}
		page := number(params["page"])
		if page <= 0 {
			page = 1
		}
		return m.service.MicroSingleBoard(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), boardType, page)
	})
	mux.HandleFunc(pathMicroSingleBoard, microSingle)
	mux.HandleFunc("GET /api/v5/get_micro_single_board/{board_type}", microSingle)
	mux.HandleFunc(pathCheckEmailWhite, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.CheckEmailWhite(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathExchangeYashi, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.ExchangeYashi(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathJoinFamily, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.JoinFamily(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathSectSupportShop, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.SectSupportShop(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathBuySectSupport, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.BuySectSupportGoods(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathPVPVerify, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.PVPVerify(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathReportGainLog, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.ReportGainLog(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathCheckUserGainLog, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.CheckUserGainLog(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathRechargeInfo, m.endpoint(func(r *http.Request, _ map[string]any) (map[string]any, error) {
		return m.service.RechargeInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r))
	}))
	mux.HandleFunc(pathRechargeReward, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.RechargeReward(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathChallengeTaskInfo, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		activityID := strings.TrimSpace(r.PathValue("activity_id"))
		if activityID == "" {
			activityID = strings.TrimSpace(text(params["activity_id"]))
		}
		return m.service.ChallengeTaskInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), activityID)
	}))
	mux.HandleFunc(pathChallengeTaskClaim, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.ChallengeTaskReward(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
	mux.HandleFunc(pathMerchantEventInfo, m.endpoint(func(r *http.Request, params map[string]any) (map[string]any, error) {
		return m.service.MerchantEventInfo(r.Context(), officialapi.AccountID(r), officialapi.UserID(r), params)
	}))
}

// OfficialPatterns 告知 fallback 这些官方端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathGetBoard,
		pathRankList2,
		pathRankList3,
		pathRankList4,
		pathUserDesignation,
		pathMicroAllBoard,
		pathMicroSingleBoard,
		"POST " + pathCheckEmailWhite,
		"GET " + pathCheckEmailWhite,
		pathExchangeYashi,
		pathJoinFamily,
		pathSectSupportShop,
		pathBuySectSupport,
		pathPVPVerify,
		pathReportGainLog,
		pathCheckUserGainLog,
		pathRechargeInfo,
		pathRechargeReward,
		pathChallengeTaskInfo,
		pathChallengeTaskClaim,
		pathMerchantEventInfo,
	}
}

var _ module.Module = (*Module)(nil)

// endpoint 统一解密请求、合并参数并映射业务错误。
func (m *Module) endpoint(fn func(*http.Request, map[string]any) (map[string]any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		data, err := fn(r, m.params(r, body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.ok(w, r, data)
	}
}

// endpointValue 与 endpoint 相同, 但 data 可以是数组 (get_rank_list_4)。
func (m *Module) endpointValue(fn func(*http.Request, map[string]any) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := m.decodeBody(r)
		if err != nil {
			m.fail(w, r, err)
			return
		}
		data, err := fn(r, m.params(r, body))
		if err != nil {
			m.fail(w, r, err)
			return
		}
		m.okValue(w, r, data)
	}
}

// decodeBody 解出官方请求体 (FZJH03 解密 + 本地探针明文回退)。
func (m *Module) decodeBody(r *http.Request) (map[string]any, error) {
	plain, err := m.resp.Decode(r)
	if err != nil {
		return nil, fail(codeBusiness, "请求解析失败")
	}
	if len(bytes.TrimSpace(plain)) == 0 {
		return map[string]any{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(plain))
	decoder.UseNumber()
	var body map[string]any
	if err := decoder.Decode(&body); err != nil {
		return nil, fail(codeBusiness, "请求 JSON 无效")
	}
	if body == nil {
		body = map[string]any{}
	}
	return body, nil
}

// params 合并 query 与 body; 路径参数由各 handler 单独读取。
func (m *Module) params(r *http.Request, body map[string]any) map[string]any {
	out := make(map[string]any, len(body)+4)
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			out[key] = values[0]
		}
	}
	for key, value := range body {
		out[key] = value
	}
	return out
}

// ok 写出成功应答, 并补进程级单调 dataVer。
func (m *Module) ok(w http.ResponseWriter, r *http.Request, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	if _, exists := data["dataVer"]; !exists {
		data["dataVer"] = m.service.versions.Next()
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    data,
		"rand_t":  officialapi.RandT(),
	})
}

// okValue 写出成功应答; map 会补 dataVer, 数组原样下发。
func (m *Module) okValue(w http.ResponseWriter, r *http.Request, value any) {
	if data, ok := value.(map[string]any); ok {
		m.ok(w, r, data)
		return
	}
	if value == nil {
		value = []any{}
	}
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"errmsg":  "",
		"data":    value,
		"rand_t":  officialapi.RandT(),
	})
}

// fail 映射官方 errcode; 未预期错误只记日志, 对外回 errcode 3。
func (m *Module) fail(w http.ResponseWriter, r *http.Request, err error) {
	if code, message, ok := faultInfo(err); ok {
		m.resp.Error(w, r, code, message)
		return
	}
	if errors.Is(err, roledata.ErrNotFound) {
		m.resp.Error(w, r, codeBusiness, "角色存档不存在")
		return
	}
	if errors.Is(err, ErrCorruptState) {
		m.resp.Error(w, r, codeBusiness, "数据状态读取失败")
		return
	}
	if errors.Is(err, roledata.ErrUnsupportedShape) {
		m.resp.Error(w, r, codeBusiness, "存档格式不支持")
		return
	}
	m.log.Error("miscextra request failed", "path", r.URL.Path, "err", fmt.Sprint(err))
	m.resp.Error(w, r, codeInternal, "服务器内部错误")
}
