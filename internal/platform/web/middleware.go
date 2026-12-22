package web

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"uuid"
)

type ctxKey int

const requestIDKey ctxKey = iota

// RequestID 取出当前请求的 ID, 不存在时返回空串。
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// NewHandler 依次挂上 panic 恢复、request-id 与访问日志。
func NewHandler(log *slog.Logger, routes http.Handler) http.Handler {
	var h http.Handler = routes
	h = accessLog(log, h)
	h = requestID(h)
	h = recoverPanic(log, h)
	return h
}

// requestID 复用上游传入的 X-Request-Id, 否则生成新的并回写响应头。
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = uuid.New().String()
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

// recoverPanic 捕获 handler 内的 panic, 记录日志并返回 500。
func recoverPanic(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			log.Error("panic recovered",
				"panic", rec,
				"method", r.Method,
				"path", r.URL.Path,
				"request_id", RequestID(r.Context()),
				"stack", string(debug.Stack()),
			)
			if err := RespondError(w, http.StatusInternalServerError, "internal_error", "internal server error"); err != nil {
				log.Debug("writing panic response", "err", err)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// statusRecorder 记录状态码与响应字节数。
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

// Unwrap 让 http.ResponseController 能取到原始 ResponseWriter。
func (w *statusRecorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusRecorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

// accessLog 输出一条结构化访问日志。
func accessLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		log.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"bytes", rec.bytes,
			"duration_ms", float64(time.Since(start).Microseconds())/1000,
			"remote_addr", r.RemoteAddr,
			"request_id", RequestID(r.Context()),
		)
	})
}
