package selfskill

import (
	"errors"
	"fmt"
)

var (
	// ErrCorruptState 表示角色档里的 _selfskill 结构损坏或版本过高。
	ErrCorruptState = errors.New("selfskill: corrupt role state")
	// ErrClosed 表示模块缺少钱包/角色档依赖。
	ErrClosed = errors.New("selfskill: module not configured")
)

// fault 是带官方 errcode/errmsg/data 的业务错误。
// 官方控制器把失败写成 {"errcode":N,"errmsg":...}(errcode 9 另带 data.times),
// 客户端按 errcode 分支处理, 因此错误码本身就是契约。
type fault struct {
	Code int
	Msg  string
	Data map[string]any
}

func (f *fault) Error() string {
	if f.Msg != "" {
		return f.Msg
	}
	return fmt.Sprintf("selfskill: errcode %d", f.Code)
}

func failf(code int, message string) error {
	return &fault{Code: code, Msg: message}
}

func failData(code int, message string, data map[string]any) error {
	return &fault{Code: code, Msg: message, Data: data}
}

func isFault(err error) bool {
	var target *fault
	return errors.As(err, &target)
}

// 官方 get_fail_info 的默认错误码是 1。
func fail(message string) error { return failf(1, message) }
