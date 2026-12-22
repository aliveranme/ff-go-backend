package gameapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// 官方 UpdateController 的客户端诊断上报; 官方写 tbl_client_error_message,
// 本服没有该管理库, 只记录日志并回 errcode 0 (不影响客户端继续启动)。
func (m *Module) handleUpdateReport(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		m.log.Info("client update report", "kind", kind,
			"uuid", r.Header.Get("uuid"), "userid", r.Header.Get("userid"),
			"device", r.Header.Get("device"), "bytes", len(raw))
		writeRawJSON(w, map[string]any{"errcode": 0})
	}
}

// 官方 CheckUpdateController::shouldUpdate1: 缺 ver/platform 回 405,
// 不支持的平台回 406; 本服没有热更包, 一律回 "game is newest version"。
func (m *Module) handleCheckUpdateService(w http.ResponseWriter, r *http.Request) {
	ver := strings.TrimSpace(r.Header.Get("ver"))
	platform := strings.TrimSpace(r.Header.Get("platform"))
	if ver == "" || platform == "" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		writeRawJSON(w, map[string]any{})
		return
	}
	writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "game is newest version"})
}

// generate_update_files 是官方测试路由; 没有热更目录/文件清单, 不做假生成。
func (m *Module) handleGenerateUpdateFiles(w http.ResponseWriter, r *http.Request) {
	if m.production && !strings.Contains(r.Header.Get("uuid"), "fzjhtest") {
		http.NotFound(w, r)
		return
	}
	var body map[string]any
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
		return
	}
	for _, key := range []string{"cli_ver", "ser_ver", "applib_id", "app_id"} {
		if _, ok := body[key]; !ok {
			writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "参数错误"})
			return
		}
	}
	writeRawJSON(w, map[string]any{"errcode": 1, "errmsg": "热更目录未配置"})
}
