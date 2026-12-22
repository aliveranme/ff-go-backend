package battle

import (
	"errors"
	"fmt"
)

// 官方 errcode (BattleController):
//
//	0  成功
//	1  platform/channel 没有对应的分库 (platform not exists)
//	2  verify_user: user not exists / verify_user_2: 名字异常
//	3  参数错误、Forbidden (上传来源 IP 不在白名单)
//	4  verify_user_2: user not exists / 上传落库失败
//
// 这些码是 PVP 服务器直接判断的契约, 不能重排。
const (
	codeBusiness = 1
	codeNotFound = 2
	codeInvalid  = 3
	codeUpload   = 4
)

var (
	// ErrCorruptState 表示角色档里的 _battle 无法解析或是未来版本。
	ErrCorruptState = errors.New("battle: corrupt role state")
)

// fault 是一次可对外说明的业务失败, 带官方 errcode 与原文案。
type fault struct {
	code    int
	message string
}

func (f *fault) Error() string { return f.message }

func fail(code int, message string) error { return &fault{code: code, message: message} }

// faultInfo 拆出官方 errcode 与文案; 不是业务错误时 ok=false。
func faultInfo(err error) (code int, message string, ok bool) {
	var rejection *fault
	if errors.As(err, &rejection) {
		return rejection.code, rejection.message, true
	}
	return 0, "", false
}

// wrapf 给内部错误附加上下文, 保留 underlying (roledata 错误用 errors.Is 匹配)。
func wrapf(prefix string, err error) error {
	return fmt.Errorf("%s: %w", prefix, err)
}
