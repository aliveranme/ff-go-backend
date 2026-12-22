// Package channels 实现第三方渠道登录/支付通知与客户端数据查询。
//
// 这些渠道需要外部商户密钥或签名证书。本服没有这些材料, 因此只做参数
// 校验并返回官方的失败码, 从不伪造充值到账或渠道登录成功。
package channels

import (
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
)

const (
	pathDLNotify       = "GET /api/service_android/dl_notify"
	pathDLNotifyArgs   = "GET /api/service_android/dl_notify/{args...}"
	path4399Notify     = "GET /api/service_android/open4399_notify"
	path4399NotifyArgs = "GET /api/service_android/open4399_notify/{args...}"
	pathYYHNotify      = "POST /api/service_android/yyh_notify"
	pathXSLogin        = "POST /api/service_android/xs_check_login"
	pathXSLoginV5      = "POST /api/v5/xs_check_login"
	pathMD5List        = "GET /api/service/get_md5_list"
	pathClientDataID   = "POST /api/v5/get_client_data_by_id"
)

// Module 处理渠道回调与客户端静态数据查询。
type Module struct{ log *slog.Logger }

// New 构造渠道模块。
func New(log *slog.Logger) *Module {
	if log == nil {
		log = slog.Default()
	}
	return &Module{log: log}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "channels" }

// Migrations 实现 module.Module: 无本地表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 实现 module.Module。
func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc(pathDLNotify, m.handleNotify("dl"))
	mux.HandleFunc(pathDLNotifyArgs, m.handleNotify("dl"))
	mux.HandleFunc(path4399Notify, m.handleNotify("4399"))
	mux.HandleFunc(path4399NotifyArgs, m.handleNotify("4399"))
	mux.HandleFunc(pathYYHNotify, m.handleNotify("yyh"))
	mux.HandleFunc(pathXSLogin, m.handleXSLogin)
	mux.HandleFunc(pathXSLoginV5, m.handleXSLogin)
	mux.HandleFunc(pathMD5List, m.handleMD5List)
	mux.HandleFunc(pathClientDataID, m.handleClientDataByID)
}

// OfficialPatterns 实现 module.Module。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathDLNotify, path4399Notify, pathYYHNotify, pathXSLogin,
		pathMD5List, pathClientDataID,
	}
}

func (m *Module) handleNotify(channel string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		m.log.Info("channel notify ignored", "channel", channel,
			"query", r.URL.RawQuery, "bytes", len(raw),
			"uuid", r.Header.Get("uuid"), "userid", r.Header.Get("userid"))
		// 官方失败码: 1=参数/签名失败。没有商户密钥不能验签, 也不能发货。
		writeText(w, "1")
	}
}

func (m *Module) handleXSLogin(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err := json.Unmarshal(raw, &body); err != nil || strings.TrimSpace(text(body["tokenkey"])) == "" {
		writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "invalid param"})
		return
	}
	// 官方转发小七平台校验, 本服没有 appkey。
	writeRawJSON(w, map[string]any{"errcode": 2, "errmsg": "用户验证信息不成功"})
}

func (m *Module) handleMD5List(w http.ResponseWriter, r *http.Request) {
	// 官方返回 gzip+AES 的更新文件清单; 没有热更目录时返回空清单的形状,
	// 避免客户端拿到明文 JSON 后解析崩溃。
	writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "无更新文件"})
}

func (m *Module) handleClientDataByID(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err := json.Unmarshal(raw, &body); err != nil {
		writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	if _, ok := body["id"]; !ok {
		writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	// 官方读 tbl_client_data; 本服没有上传数据, 返回官方失败。
	writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "上传失败"})
}

func writeRawJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(payload)
}

func writeText(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(body))
}

func text(value any) string {
	if typed, ok := value.(string); ok {
		return strings.TrimSpace(typed)
	}
	return ""
}
