package fight

import (
	"errors"
	"fmt"
)

// 官方 errcode (controller/FightController.class.php):
//
//	0    成功
//	1    invalid param / 普通业务失败 (上台失败、元宝不足、角色不在台上)
//	2    还有未提交的比试, data 带 {fid,id} 供客户端清理
//	3    当场挑战次数达到上限 (1 次上台最多 7 次)
//	4    上一次被挑战的对手不存在, 请重新上台
//	5    本次挑战已超时 (官方 cacheuser 缓存 600 秒)
//	201  需要挑战道具 tiaozhanN (本模块改为直接扣元宝, 见 doc.go)
//	301  开挂检测 (未实现)
//	302  休赛窗口 (未实现)
const (
	codeInvalidParam   = 1
	codeBusiness       = 1
	codePendingFight   = 2
	codeChallengeLimit = 3
	codeNoOpponent     = 4
	codeChallengeLate  = 5
	codeInternal       = 3
)

const (
	// challengeLimit 与官方 FightController::fight 一致: 1 次上台最多挑战 7 次。
	challengeLimit = int64(7)
	// challengeWindowSeconds 对应官方 fzjh:fight:cacheuser:<userid> 的 600 秒 TTL。
	challengeWindowSeconds = int64(600)
	// challengeCost 替代官方的 tiaozhanN 道具价格 (第 1 次挑战免费)。
	challengeCost = int64(10)
	// maxFightPoints 是官方汇报结果时的单场基础人气上限。
	maxFightPoints = int64(166)
)

var (
	ErrInvalidRequest = errors.New("fight: invalid request")
	ErrNotOnStage     = errors.New("fight: role is not on stage")
	ErrInsufficient   = errors.New("fight: insufficient yuanbao")
	ErrNoOpponent     = errors.New("fight: no cached opponent")
	ErrChallengeLate  = errors.New("fight: challenge window expired")
	ErrChallengeLimit = errors.New("fight: challenge limit reached")
	ErrCorruptState   = errors.New("fight: corrupted role state")
)

// fault 是一次可对外说明的业务失败。data 用于 errcode 2 这样
// "失败但客户端需要回传 id/fid" 的应答。
type fault struct {
	code    int
	message string
	cause   error
	data    any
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

func failWithData(code int, data any, cause error, format string, args ...any) error {
	return &fault{code: code, message: fmt.Sprintf(format, args...), cause: cause, data: data}
}

// faultCode 返回应回给客户端的 errcode 与文案。
func faultCode(err error) (int, string) {
	var f *fault
	if errors.As(err, &f) {
		return f.code, f.message
	}
	return codeInternal, "服务器内部错误"
}

// faultData 返回失败应答需要附带的数据 (没有则为 nil)。
func faultData(err error) any {
	var f *fault
	if errors.As(err, &f) {
		return f.data
	}
	return nil
}

func isFault(err error) bool {
	var f *fault
	return errors.As(err, &f)
}
