package shenbing

import (
	"errors"
	"fmt"
)

var (
	// ErrConfig 表示内嵌客户端资源表缺失或不可解析。
	ErrConfig = errors.New("shenbing: invalid configuration")
	// ErrInvalidRequest 表示请求参数不合法（官方 errcode 1/2）。
	ErrInvalidRequest = errors.New("shenbing: invalid request")
	// ErrInsufficient 表示货币或道具不足（官方 errcode 1）。
	ErrInsufficient = errors.New("shenbing: insufficient resources")
)

// fault 是带官方 errcode/errmsg 的业务错误。
type fault struct {
	code    int
	message string
}

func (e *fault) Error() string { return e.message }

func failf(code int, message string) error {
	return &fault{code: code, message: message}
}

// reason 把错误映射成官方 errcode/errmsg。
func reason(err error) (int, string) {
	var f *fault
	if errors.As(err, &f) {
		return f.code, f.message
	}
	switch {
	case errors.Is(err, ErrInvalidRequest),
		errors.Is(err, ErrInsufficient),
		errors.Is(err, ErrConfig):
		return 1, "请求处理失败"
	}
	return 3, "服务器内部错误"
}

// describeError 用于把内部错误写进日志，不暴露给客户端。
func describeError(err error) error {
	return fmt.Errorf("shenbing: %w", err)
}
