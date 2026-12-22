package activity

import (
	"errors"
	"fmt"
)

// 业务错误码与 fz_api 的 ctx.fail 一致:
//
//	1 = 普通业务失败 (参数/资源不足/条件未达成)
//	3 = 服务端异常 (未预期错误; 对外不暴露内部细节)
const (
	codeBusiness = 1
	codeInternal = 3
)

// 领域哨兵错误。fault 通过 errors.Is 暴露 cause, HTTP 层按 code 映射 errcode。
var (
	ErrInvalidRequest      = errors.New("activity: invalid request")
	ErrUnknownGoods        = errors.New("activity: unknown goods")
	ErrUnknownActivity     = errors.New("activity: unknown activity")
	ErrUnknownReward       = errors.New("activity: unknown reward")
	ErrInsufficientItem    = errors.New("activity: insufficient item")
	ErrInsufficientToken   = errors.New("activity: insufficient activity token")
	ErrInsufficientYuanbao = errors.New("activity: insufficient yuanbao")
	ErrLimitReached        = errors.New("activity: purchase limit reached")
	ErrAlreadyClaimed      = errors.New("activity: reward already claimed")
	ErrNotClaimable        = errors.New("activity: reward not claimable")
	ErrSoldOut             = errors.New("activity: sold out")
	ErrPendingClaim        = errors.New("activity: reward awaiting claim")
	ErrNotPurchased        = errors.New("activity: reward not purchased")
	ErrPoolEmpty           = errors.New("activity: prize pool exhausted")
	ErrCorruptState        = errors.New("activity: corrupted role state")
)

// fault 是一次可对外说明的业务失败。
type fault struct {
	code    int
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

// failf 构造业务失败; cause 用于 errors.Is/As 判定。
func failf(code int, cause error, format string, args ...any) error {
	return &fault{code: code, message: fmt.Sprintf(format, args...), cause: cause}
}

// faultCode 返回错误应回给客户端的 errcode 与文案。
func faultCode(err error) (int, string) {
	var f *fault
	if errors.As(err, &f) {
		return f.code, f.message
	}
	return codeInternal, "服务器内部错误"
}
