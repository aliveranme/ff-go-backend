package biwu

import (
	"errors"
	"fmt"
)

// 官方 errcode:
//
//	0    成功
//	-1   invalid param (官方 getFightReward/board 参数缺失)
//	1    普通业务失败 (次数/元宝/奖励/状态/配置)
//	2    还有未提交的比试 (官方 fight) / 正在观战 (can_watch_fight)
//	3    上场挑战达到上限 (fight2 挑战) / 未预期错误
//	4    当前战斗不存在, 请重新上台
//	5    本次挑战已超时
//
// 官方另有 201 (需要消耗挑战道具 tiaozhanN) 与 301/302 (开挂/休赛窗口),
// 本模块不发放挑战道具, 也不在配置窗口外拒绝请求 (见 doc.go)。
const (
	codeInvalidParam  = -1
	codeBusiness      = 1
	codePendingFight  = 2
	codeChallengeMax  = 3
	codeNoFight       = 4
	codeChallengeLate = 5
	codeFightClosed   = 6
	codeInternal      = 3

	maxRecordKeys     = 64
	maxRecordKeyChars = 64
	maxReportReplay   = 10
)

var (
	ErrInvalidRequest   = errors.New("biwu: invalid request")
	ErrTimesExhausted   = errors.New("biwu: daily fight times exhausted")
	ErrInsufficientCoin = errors.New("biwu: insufficient yuanbao")
	ErrNoReward         = errors.New("biwu: no reward available")
	ErrRewardClaimed    = errors.New("biwu: reward already claimed")
	ErrCorruptState     = errors.New("biwu: corrupted role state")
	ErrConfig           = errors.New("biwu: invalid content")
	ErrNotOnStage       = errors.New("biwu: role is not on stage")
)

// fault 是一次可对外说明的业务失败。data 用于错误码 2 这类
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
