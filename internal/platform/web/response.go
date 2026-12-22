// Package web 提供 JSON 响应、请求解码与通用 HTTP 中间件。
package web

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
)

// 单个请求体的上限, 单机游戏服务器的存档请求远小于此。
const maxRequestBodyBytes = 1 << 20

type errorEnvelope struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Respond 以 JSON 写出响应并追加换行。
func Respond(w http.ResponseWriter, status int, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("web: marshaling response: %w", err)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("web: writing response: %w", err)
	}
	return nil
}

// RespondError 写出统一错误结构 {"error":{"code":"...","message":"..."}}。
func RespondError(w http.ResponseWriter, status int, code, message string) error {
	return Respond(w, status, errorEnvelope{Error: errorDetail{Code: code, Message: message}})
}

// DecodeJSON 解析请求体: 限制大小并拒绝未知字段。
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	if err := json.UnmarshalRead(r.Body, dst, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("web: decoding request body: %w", err)
	}
	return nil
}
