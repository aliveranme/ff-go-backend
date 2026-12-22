package miscextra

import (
	"errors"
	"fmt"
)

// 官方 errcode (BoardController / YuekaController / SectBuildController /
// SelfcreatedController / CommonController / ChallengeDungeonController):
//
//	0  成功
//	1  普通业务失败 (参数/商品/状态/余额/活动未开启)
//	2  参数错误 (官方 get_rank_list_3) / 切磋快照不可信 (PopText("请公平公正的参与游戏"))
//	3  内部错误 (官方未映射异常; 对外只给通用文案)
const (
	codeBusiness = 1
	codeParam    = 2
	codeCheat    = 2
	codeInternal = 3
)

var (
	// ErrConfig 表示内嵌配表缺失或为空。
	ErrConfig = errors.New("miscextra: invalid content")

	// ErrCorruptState 表示角色档里的 _miscextra 无法解析或是未来版本。
	ErrCorruptState = errors.New("miscextra: corrupt role state")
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

// wrapf 给内部错误附加上下文, 保留 underlying (roledata/wallet 错误用 errors.Is 匹配)。
func wrapf(prefix string, err error) error {
	return fmt.Errorf("%s: %w", prefix, err)
}
