// Package cron 实现官方 /api/cron 维护入口。
//
// 官方这些任务直接操作渠道库/Redis; 本服单机没有全局排行榜、跨服地皮和
// 活动缓存, 因此可安全重复执行的任务返回 success, 需要真实用户存档的
// inherit_rollback 返回官方失败而不是伪造回滚。
package cron

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
)

const (
	pathClearBoard    = "GET /api/cron/crontab_clear_board"
	pathMenpaiReward  = "GET /api/cron/crontab_gen_menpai_reward"
	pathRecycleLands  = "GET /api/cron/crontab_recycle_lands"
	pathRefresh       = "GET /api/cron/crontab_refresh_activity"
	pathUpdateVoucher = "GET /api/cron/update_voucher/{type}/{voucher}"
	pathInherit       = "GET /api/cron/inherit_rollback"
	pathCountZhengji  = "GET /api/cron/crontab_count_zhengji"
	pathGenExamReward = "GET /api/cron/crontab_gen_exam_reward/{type}"
	pathSoleTitle     = "GET /api/cron/set_sole_title"
)

// Module 提供定时任务入口。
type Module struct {
	log   *slog.Logger
	token string
}

// New 构造 cron 模块; FF_CRON_TOKEN 非空时要求 X-Cron-Token 匹配。
func New(log *slog.Logger) *Module {
	if log == nil {
		log = slog.Default()
	}
	return &Module{log: log, token: strings.TrimSpace(os.Getenv("FF_CRON_TOKEN"))}
}

// Name 实现 module.Module。
func (m *Module) Name() string { return "cron" }

// Migrations 实现 module.Module。
func (m *Module) Migrations() fs.FS { return nil }

// Register 实现 module.Module。
func (m *Module) Register(mux *http.ServeMux) {
	mux.HandleFunc(pathClearBoard, m.handle("clear_board", func(*http.Request) (int, string) { return 0, "" }))
	mux.HandleFunc(pathMenpaiReward, m.handle("gen_menpai_reward", func(*http.Request) (int, string) { return 0, "" }))
	mux.HandleFunc(pathRecycleLands, m.handle("recycle_lands", func(*http.Request) (int, string) { return 0, "" }))
	mux.HandleFunc(pathRefresh, m.handle("refresh_activity", func(*http.Request) (int, string) { return 0, "" }))
	mux.HandleFunc(pathUpdateVoucher, m.handle("update_voucher", func(*http.Request) (int, string) { return 0, "" }))
	mux.HandleFunc(pathInherit, m.handle("inherit_rollback", func(r *http.Request) (int, string) {
		if strings.TrimSpace(r.Header.Get("userid")) == "" {
			return 1, "参数错误"
		}
		return 3, "用户存档存在"
	}))
	mux.HandleFunc(pathCountZhengji, m.handle("count_zhengji", func(*http.Request) (int, string) { return 0, "" }))
	mux.HandleFunc(pathGenExamReward, m.handle("gen_exam_reward", func(r *http.Request) (int, string) {
		if strings.TrimSpace(r.PathValue("type")) == "" {
			return 1, "请求的参数为空"
		}
		return 0, ""
	}))
	mux.HandleFunc(pathSoleTitle, m.handle("set_sole_title", func(*http.Request) (int, string) { return 0, "" }))
}

// OfficialPatterns 实现 module.Module。
func (m *Module) OfficialPatterns() []string {
	return []string{
		pathClearBoard, pathMenpaiReward, pathRecycleLands, pathRefresh,
		pathUpdateVoucher, pathInherit, pathCountZhengji, pathGenExamReward, pathSoleTitle,
	}
}

func (m *Module) handle(name string, fn func(*http.Request) (int, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.token != "" && r.Header.Get("X-Cron-Token") != m.token {
			http.NotFound(w, r)
			return
		}
		code, message := fn(r)
		m.log.Info("cron task", "task", name, "errcode", code)
		payload := map[string]any{"errcode": code}
		if message != "" {
			payload["errmsg"] = message
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(payload)
	}
}
