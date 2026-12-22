package zhenpinge

import (
	"errors"
	"fmt"
	"math"
)

// 官方 errcode:
//
//	1 = 普通业务失败 (参数/库存/配置)
//	2 = 抽奖失败 ("你没有中奖", 官方在奖池为空时回 2)
//	3 = 江湖令不足 (官方 doZhenpingeLottery 的专用码)
//	5 = 活动未开始或已结束
//
// 未预期错误回 3, 与活动域其它模块一致。
const (
	codeBusiness        = 1
	codeDrawFailed      = 2
	codeInsufficientJL  = 3
	codeActivityClosed  = 5
	codeInternal        = 3
	maxDoneRequests     = 64
	maxIdempotencyChars = 200
)

var (
	ErrInvalidRequest   = errors.New("zhenpinge: invalid request")
	ErrUnknownActivity  = errors.New("zhenpinge: unknown activity")
	ErrUnknownGoods     = errors.New("zhenpinge: unknown goods")
	ErrInsufficientCoin = errors.New("zhenpinge: insufficient currency")
	ErrLimitReached     = errors.New("zhenpinge: exchange limit reached")
	ErrConfig           = errors.New("zhenpinge: invalid configuration")
	ErrCorruptState     = errors.New("zhenpinge: corrupted role state")
	ErrIdempotency      = errors.New("zhenpinge: idempotency key conflict")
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

func failf(code int, cause error, format string, args ...any) error {
	return &fault{code: code, message: fmt.Sprintf(format, args...), cause: cause}
}

// faultCode 返回应回给客户端的 errcode 与文案。
func faultCode(err error) (int, string) {
	var f *fault
	if errors.As(err, &f) {
		return f.code, f.message
	}
	return codeInternal, "服务器内部错误"
}

// mulInt64 安全乘法; 溢出时报参数错误, 不生成负数库存。
func mulInt64(a, b int64) (int64, bool) {
	if a == 0 || b == 0 {
		return 0, true
	}
	if a == math.MinInt64 || b == math.MinInt64 {
		return 0, false
	}
	product := a * b
	if product/b != a {
		return 0, false
	}
	return product, true
}

// addInt64 安全加法。
func addInt64(a, b int64) (int64, bool) {
	sum := a + b
	if (b > 0 && sum < a) || (b < 0 && sum > a) {
		return 0, false
	}
	return sum, true
}
