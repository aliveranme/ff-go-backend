package officialapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

// InstallAll 把官方 769 条路由全部挂到 mux。
// 已由业务模块实现的 method+pattern 通过 skip 跳过；其余路由返回显式的
// “接口尚未实现”（errcode=1），不会伪装成功。业务实现逐步替换 fallback。
func InstallAll(mux *http.ServeMux, skip map[string]struct{}, proto *protocol.Store, log *slog.Logger) {
	if proto == nil {
		return
	}
	for _, route := range Routes {
		for _, pattern := range route.Patterns {
			key := Key(route.Method, pattern)
			if _, ok := skip[key]; ok {
				continue
			}
			mux.HandleFunc(key, unimplemented(route, proto, log))
		}
	}
}

func unimplemented(route Route, proto *protocol.Store, log *slog.Logger) http.HandlerFunc {
	bootstrap := strings.HasPrefix(route.Path, "/api/service") ||
		strings.HasPrefix(route.Path, "/v1/") ||
		strings.HasPrefix(route.Path, "/api/cron") ||
		strings.HasPrefix(route.Path, "/api/process")
	plain := !strings.HasPrefix(route.Path, "/api/") && route.Path != "/server_check"

	return func(w http.ResponseWriter, r *http.Request) {
		payload := map[string]any{
			"errcode": 1,
			"errmsg":  "接口尚未实现",
			"data": map[string]any{
				"endpoint":    route.Name(),
				"implemented": false,
			},
			"rand_t": float64(time.Now().UnixNano()) / 1e9,
		}

		var body []byte
		var err error
		if plain {
			body, err = jsonPayload(payload)
		} else if bootstrap {
			body, err = proto.BootstrapJSON(payload)
		} else {
			body, err = proto.BusinessJSON(payload)
			for name, value := range proto.Headers(r.URL.Path, body) {
				w.Header().Set(name, value)
			}
		}
		if err != nil {
			log.Error("encoding unimplemented response", "endpoint", route.Name(), "err", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json;charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(body); err != nil {
			log.Debug("writing unimplemented response", "err", err)
		}
	}
}

func jsonPayload(v any) ([]byte, error) { return json.Marshal(v) }
