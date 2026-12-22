package inheritskin

import (
	"errors"
	"fmt"
)

// BusinessError 是一次官方 errcode 应答。
//
// 官方控制器用 get_fail_info($errmsg, $errcode) 表达业务失败, Data 对应
// 少数带数据体的失败(如 createNextRoleTask 的 errcode 3 会回继承人名字)。
type BusinessError struct {
	Code    int
	Message string
	Data    map[string]any
}

// Error 实现 error。
func (e *BusinessError) Error() string {
	return fmt.Sprintf("inheritskin: errcode %d: %s", e.Code, e.Message)
}

// fail 构造一个只有消息的业务失败 (官方缺省 errcode 1)。
func fail(message string) error { return failCode(1, message) }

// failCode 构造带官方 errcode 的业务失败。
func failCode(code int, message string) error {
	return &BusinessError{Code: code, Message: message}
}

// failWith 构造带数据体的官方失败应答 (例如 errcode 3/540)。
func failWith(code int, message string, data map[string]any) error {
	return &BusinessError{Code: code, Message: message, Data: data}
}

// asBusiness 判断 err 是否业务失败。
func asBusiness(err error) (*BusinessError, bool) {
	var business *BusinessError
	if errors.As(err, &business) {
		return business, true
	}
	return nil, false
}
