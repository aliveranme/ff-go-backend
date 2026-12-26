// Package notice 接管官方静态公告/帮助入口（客户端只读 data.url）。
package notice

import (
	"io/fs"
	"log/slog"
	"net/http"

	"aliveranme.io/ff-go-backend/internal/officialapi"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const historyURL = "https://cdn.aliveranme.io/notice/history.html"

// Module 是公告/帮助模块。
type Module struct {
	resp       officialapi.Responder
	proto      *protocol.Store
	historyURL string
}

// Option configures notice publication.
type Option func(*Module)

// WithHistoryURL sets the URL opened by the game's notice history screen.
func WithHistoryURL(url string) Option {
	return func(m *Module) { m.historyURL = url }
}

// New 构造模块。
func New(proto *protocol.Store, log *slog.Logger, opts ...Option) *Module {
	m := &Module{resp: officialapi.NewResponder(proto, log), proto: proto, historyURL: historyURL}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "notice" }

// Migrations 实现 module.Module：无表。
func (m *Module) Migrations() fs.FS { return nil }

// Register 挂载两个官方静态入口。
func (m *Module) Register(mux *http.ServeMux) {
	if m.proto == nil {
		return
	}
	mux.HandleFunc("GET /api/v5/get_history_notice", m.handleHistory)
	mux.HandleFunc("GET /api/v5/get_help_document", m.handleHelp)
}

// OfficialPatterns 告知 fallback 这些端点已实现。
func (m *Module) OfficialPatterns() []string {
	return []string{
		"GET /api/v5/get_history_notice",
		"GET /api/v5/get_help_document",
	}
}

func (m *Module) handleHistory(w http.ResponseWriter, r *http.Request) {
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    map[string]any{"url": m.historyURL, "version": 1},
		"rand_t":  officialapi.RandT(),
	})
}

func (m *Module) handleHelp(w http.ResponseWriter, r *http.Request) {
	// 客户端只判 `data.url ~= nil`：返回 url:"" 会打开空白网页；无帮助文档时
	// 省略 url 键，员工会走“没有攻略”的正常提示分支（G7-459）。
	m.resp.Business(w, r, map[string]any{
		"errcode": 0,
		"data":    map[string]any{},
		"rand_t":  officialapi.RandT(),
	})
}
