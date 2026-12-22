// Package telemetry 接管官方只写日志/统计、无业务状态的上报接口。
// 官方语义是 fire-and-forget：成功即 {"errcode":0}，客户端不读 data。
package telemetry

import (
	"io"
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

var endpoints = []struct {
	method string
	path   string
}{
	{http.MethodPost, "/api/v5/upload_acquisition_log"},
	{http.MethodPost, "/api/v5/upload_client_error_message"},
	{http.MethodPost, "/api/v5/upload_error_msg"},
	{http.MethodPost, "/api/v5/upload_fzjh_stat"},
	{http.MethodPost, "/api/v5/upload_weapon_repair_log"},
	{http.MethodPost, "/api/v5/collect_spring_data"},
}

// Module 是官方上报接口模块。
type Module struct {
	proto *protocol.Store
	resp  officialapi.Responder
	log   *slog.Logger
}

// New 构造上报模块。
func New(proto *protocol.Store, log *slog.Logger) *Module {
	return &Module{proto: proto, resp: officialapi.NewResponder(proto, log), log: log}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "telemetry" }

// Migrations 实现 module.Module：无业务表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 挂载上报端点。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil {
		return
	}
	for _, ep := range endpoints {
		mux.HandleFunc(ep.method+" "+ep.path, m.handle)
	}
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	out := make([]string, 0, len(endpoints))
	for _, ep := range endpoints {
		out = append(out, ep.method+" "+ep.path)
	}
	return out
}

func (m *Module) handle(w http.ResponseWriter, r *http.Request) {
	n, err := io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	if err != nil {
		m.log.Debug("reading telemetry body", "err", err)
	}
	m.log.Debug("official telemetry",
		"path", r.URL.Path,
		"bytes", n,
		"uuid", officialapi.AccountID(r),
		"userid", officialapi.UserID(r),
	)
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"rand_t":  officialapi.RandT(),
	})
}
