package officialapi

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/platform/auth"
	"aliveranme.io/ff-go-backend/internal/platform/protocol"
)

const maxRequestBody = 64 << 20

// Responder 统一官方接口的请求解密、响应加密与签名。
type Responder struct {
	Proto *protocol.Store
	Log   *slog.Logger
}

// NewResponder 构造响应器。
func NewResponder(proto *protocol.Store, log *slog.Logger) Responder {
	return Responder{Proto: proto, Log: log}
}

// Business 写出 FZJH03 加密并签名的业务响应。
func (r Responder) Business(w http.ResponseWriter, req *http.Request, payload any) {
	if r.Proto == nil {
		http.Error(w, "protocol keys not configured", http.StatusServiceUnavailable)
		return
	}
	body, err := r.Proto.BusinessJSON(payload)
	if err != nil {
		r.Log.Error("encoding business response", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	for name, value := range r.Proto.Headers(req.URL.Path, body) {
		w.Header().Set(name, value)
	}
	r.write(w, body)
}

// Bootstrap 写出 JHHU02 加密的引导/更新响应。
func (r Responder) Bootstrap(w http.ResponseWriter, payload any) {
	if r.Proto == nil {
		http.Error(w, "protocol keys not configured", http.StatusServiceUnavailable)
		return
	}
	body, err := r.Proto.BootstrapJSON(payload)
	if err != nil {
		r.Log.Error("encoding bootstrap response", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	r.write(w, body)
}

// Plain 写出不加密的运维响应。
func (r Responder) Plain(w http.ResponseWriter, payload any) {
	body, err := protocol.MarshalJSON(payload)
	if err != nil {
		r.Log.Error("encoding plain response", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	r.write(w, body)
}

// Error 写出业务错误结构。
func (r Responder) Error(w http.ResponseWriter, req *http.Request, code int, message string) {
	r.Business(w, req, map[string]any{
		"errcode": code,
		"errmsg":  message,
		"rand_t":  randT(),
	})
}

// Decode 解密请求体。明文 JSON 回退只在显式开发开关
// （FF_DEV_PLAINTEXT_BODY=1 或 FZ_DEV_TOOLS=1）下开启；发布默认关闭，
// 避免同机任意进程绕过加密直接调用业务写接口。
func (r Responder) Decode(req *http.Request) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(req.Body, maxRequestBody+1))
	if err != nil {
		return nil, fmt.Errorf("reading request body: %w", err)
	}
	if len(raw) > maxRequestBody {
		return nil, errors.New("request body too large")
	}
	if len(raw) == 0 {
		return nil, nil
	}
	if r.Proto == nil {
		return nil, errors.New("protocol keys not configured")
	}
	plain, err := r.Proto.DecryptBusiness(raw)
	if err == nil {
		return plain, nil
	}
	if plaintextFallbackEnabled() {
		var probe any
		if json.Unmarshal(raw, &probe) == nil {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("decrypting request body: %w", err)
}

func plaintextFallbackEnabled() bool {
	for _, key := range []string{"FF_DEV_PLAINTEXT_BODY", "FZ_DEV_TOOLS"} {
		value, ok := os.LookupEnv(key)
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}

// DecodeJSON 解密并解析请求体。
func (r Responder) DecodeJSON(req *http.Request, dst any) error {
	plain, err := r.Decode(req)
	if err != nil {
		return err
	}
	if len(plain) == 0 {
		return errors.New("empty request body")
	}
	if err := json.Unmarshal(plain, dst); err != nil {
		return fmt.Errorf("decoding JSON body: %w", err)
	}
	return nil
}

// RandT 返回官方风格的秒级浮点时间戳。
func RandT() float64 { return randT() }

func randT() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// AccountID 读取鉴权上下文中的账号；没有中间件时回退到 uuid 头。
// 单机部署缺省为 local。
func AccountID(req *http.Request) string {
	if id, ok := auth.FromContext(req.Context()); ok && id.AccountID != "" {
		return id.AccountID
	}
	uuid := strings.TrimSpace(req.Header.Get("uuid"))
	if uuid == "" {
		return "local"
	}
	return uuid
}

// UserID 读取鉴权上下文中的角色；没有中间件时回退到 userid 头/query。
func UserID(req *http.Request) int64 {
	if id, ok := auth.FromContext(req.Context()); ok && id.UserID > 0 {
		return id.UserID
	}
	raw := strings.TrimSpace(req.Header.Get("userid"))
	if raw == "" {
		raw = strings.TrimSpace(req.URL.Query().Get("userid"))
	}
	if raw == "" {
		return 0
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

func (r Responder) write(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json;charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(body); err != nil {
		r.Log.Debug("writing response", "err", err)
	}
}
