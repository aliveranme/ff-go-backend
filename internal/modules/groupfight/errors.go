package groupfight

import (
	"errors"
	"fmt"
)

// 官方 errcode: 0 成功; 1 参数/业务失败 (response->fail / get_fail_info);
// 3 未预期错误。官方 GroupFightController 没有其它错误码。
const (
	codeBusiness = 1
	codeInternal = 3
)

// ErrCorruptState 表示角色档里的 _groupfight 无法解析或版本过新。
var ErrCorruptState = errors.New("groupfight: corrupted role state")

// fault 是一条可以原样回给客户端的业务失败。
type fault struct {
	message string
	cause   error
}

func (f *fault) Error() string {
	if f.cause != nil {
		return fmt.Sprintf("%s: %v", f.message, f.cause)
	}
	return f.message
}

func (f *fault) Unwrap() error { return f.cause }

// failf 构造 errcode 1 的业务失败, 文案与官方 PHP 保持一致。
func failf(cause error, format string, args ...any) error {
	return &fault{message: fmt.Sprintf(format, args...), cause: cause}
}

// businessMessage 返回业务失败的对外文案。
func businessMessage(err error) (string, bool) {
	var f *fault
	if errors.As(err, &f) {
		return f.message, true
	}
	return "", false
}
