// Package diagnostics 实现官方散落的健康检查、测试与错误上报道具路由。
//
// 这些接口不参与游戏经济; 有真实数据源的查询 (商品/订单/书集积分) 在
// 本服没有对应表时返回官方失败, 不会编造数据。
package diagnostics

import (
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	pathTestAes      = "POST /api/service/testAes"
	pathTestCoupon   = "POST /api/v5/test_inter_coupon"
	pathProductInfo  = "POST /api/service_android/get_game_product_info"
	pathPayResult    = "POST /api/service_android/get_pay_result"
	pathServerCheck  = "GET /server_check"
	pathTestAPI      = "POST /api/v5/test_api"
	pathTestHealth   = "GET /api/test_health"
	pathTestResponse = "GET /api/v5/test_response"
	pathShujiPoints  = "GET /api/v5/test_shuji_points/{userid}"
	pathUploadError  = "POST /api/v5/upload_error_msg_2"
	pathInitFestival = "POST /api/v5/init_production_festival_data"
)

// Module 提供诊断/测试端点。
type Module struct{ log *slog.Logger }

// New 构造诊断模块。
func New(log *slog.Logger) *Module {
	if log == nil {
		log = slog.Default()
	}
	return &Module{log: log}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "diagnostics" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS { return nil }

// Register 实现 module.Module。
func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc(pathTestAes, m.handleOK("testAes"))
	mux.HandleFunc(pathTestCoupon, m.handleCoupon)
	mux.HandleFunc(pathProductInfo, m.handleProductInfo)
	mux.HandleFunc(pathPayResult, m.handlePayResult)
	mux.HandleFunc(pathServerCheck, m.handleServerCheck)
	mux.HandleFunc(pathTestAPI, m.handleOK("test_api"))
	mux.HandleFunc(pathTestHealth, m.handleHealth)
	mux.HandleFunc(pathTestResponse, m.handleOK("test_response"))
	mux.HandleFunc(pathShujiPoints, m.handleShujiPoints)
	mux.HandleFunc(pathUploadError, m.handleUploadError)
	mux.HandleFunc(pathInitFestival, m.handleInitFestival)
}

// OfficialPatterns 实现 module.Module。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathTestAes, pathTestCoupon, pathProductInfo, pathPayResult, pathServerCheck,
		pathTestAPI, pathTestHealth, pathTestResponse, pathShujiPoints, pathUploadError, pathInitFestival,
	}
}

func (m *Module) handleOK(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
		m.log.Info("diagnostic test endpoint", "endpoint", name)
		writeJSON(w, map[string]any{"errcode": 0})
	}
}

func (m *Module) handleCoupon(w http.ResponseWriter, r *http.Request) {
	// 官方把代金券档转给硬编码测试账号; 本服没有代金券表, 返回失败。
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "目标角色不存在"})
}

func (m *Module) handleProductInfo(w http.ResponseWriter, r *http.Request) {
	body, _ := decode(r)
	if strings.TrimSpace(text(body["key"])) == "" {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "商品不存在"})
		return
	}
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "商品不存在"})
}

func (m *Module) handlePayResult(w http.ResponseWriter, r *http.Request) {
	// 没有本地支付订单表。
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "订单不存在"})
}

func (m *Module) handleServerCheck(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"env": "local", "platform": "android"})
}

func (m *Module) handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(strconv.FormatInt(time.Now().Unix(), 10)))
}

func (m *Module) handleShujiPoints(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.PathValue("userid")) == "" {
		writeJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	// 官方读书集排行榜; 本服没有全局榜。
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "暂无数据"})
}

func (m *Module) handleUploadError(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	m.log.Warn("client error report", "bytes", len(raw), "uuid", r.Header.Get("uuid"))
	writeJSON(w, map[string]any{"errcode": 0})
}

func (m *Module) handleInitFestival(w http.ResponseWriter, r *http.Request) {
	// 官方测试初始化生产节日数据; 本服不做生产数据重置。
	writeJSON(w, map[string]any{"errcode": 1, "errmsg": "测试接口已禁用"})
}

func decode(r *http.Request) (map[string]any, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func text(value any) string {
	if typed, ok := value.(string); ok {
		return typed
	}
	return ""
}

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(payload)
}
