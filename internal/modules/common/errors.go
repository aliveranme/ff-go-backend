package common

import (
	"errors"
	"fmt"
	"strings"
)

// 官方 errcode (CommonController 及客户端统一处理):
//
//	0  成功
//	1  普通业务失败 (参数/余额/状态/活动未开启)
//	2  客户端数据版本不一致 (官方 DATA_VER_ERROR; 本模块只保留常量)
//	3  内部错误 (官方未映射异常; 对外只给通用文案)
const (
	codeBusiness = 1
	codeDataVer  = 2
	codeInternal = 3
)

var (
	// ErrConfig 表示内嵌配表缺失或为空。
	ErrConfig = errors.New("common: invalid content")

	// ErrCorruptState 表示角色档里的 _common 无法解析或是未来版本。
	ErrCorruptState = errors.New("common: corrupt role state")
)

// fault 是一次可对外说明的业务失败, 带官方 errcode 与客户端直接显示的中文。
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

// boundedMessage 把内部错误压到可观测长度, 防止把整段存档/请求写进日志。
func boundedMessage(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	if len(message) > 200 {
		return message[:200] + "…"
	}
	return message
}

func wrapf(prefix string, err error) error {
	return fmt.Errorf("%s: %w", prefix, err)
}
