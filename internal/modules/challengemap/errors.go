package challengemap

import "errors"

// ErrCorruptState 表示角色档里的 _challengemap 无法解析或是未来版本。
var ErrCorruptState = errors.New("challengemap: corrupt role state")

// businessError 是官方 get_fail_info 的等价物: errcode=1 + 客户端直接显示的中文。
type businessError struct{ message string }

func (e *businessError) Error() string { return e.message }

func fail(message string) error { return &businessError{message: message} }

func businessMessage(err error) (string, bool) {
	var rejection *businessError
	if errors.As(err, &rejection) {
		return rejection.message, true
	}
	return "", false
}
