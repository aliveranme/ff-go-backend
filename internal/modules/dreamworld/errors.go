package dreamworld

import (
	"errors"
	"fmt"
)

// 官方 errcode (DreamController / DreamRole / DreamShop):
//
//	 0  成功
//	 1  普通业务失败 (参数/商品/货币/状态)
//	 2  get_dream_role 没有进行中的梦境; buy_dream_goods 商品期数已过期;
//	    get_fond_dream_role 让客户端本地生成新局 (该端点由 miscsystems 负责)
//	 3  烂柯棋局本周期已经领过最终奖励 (getFondRoleAttr status 4)
//	-2  结算楼层校验失败 (官方 CheckFloorRole 判定作弊, 客户端直接退出梦境)
const (
	codeBusiness = 1
	codeNoDream  = 2
	codeFondDone = 3
	codeCheat    = -2
	codeInternal = 3
	codeExpired  = 2
)

var (
	// ErrCorruptState 表示角色档里的 _dreamworld 无法解析或是未来版本。
	ErrCorruptState = errors.New("dreamworld: corrupt role state")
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

// wrapf 给内部错误加上上下文, 保留 underlying (roledata 错误用 errors.Is 匹配)。
func wrapf(prefix string, err error) error {
	return fmt.Errorf("%s: %w", prefix, err)
}
