package fist

import (
	"errors"
	"fmt"
)

// 业务错误码与 fz_api 的 ctx.fail 一致:
//
//	1 = 普通业务失败 (参数/资源不足/条件未达成)
//	2 = 拳脚系统未开启 / 当前页无需重置 (客户端只弹提示, 不当作异常)
//	3 = 服务端异常 (未预期错误; 对外不暴露内部细节)
const (
	codeBusiness    = 1
	codeNotUnlocked = 2
	codeInternal    = 3
)

// 领域哨兵错误。fault 通过 errors.Is 暴露 cause, HTTP 层按 code 映射 errcode。
var (
	ErrNotUnlocked      = errors.New("fist: system not unlocked")
	ErrUnknownTask      = errors.New("fist: unknown task")
	ErrTaskBusy         = errors.New("fist: another task is in progress")
	ErrTaskSame         = errors.New("fist: task already in progress")
	ErrTaskLocked       = errors.New("fist: task locked")
	ErrTaskCooldown     = errors.New("fist: task cooling down")
	ErrNoTask           = errors.New("fist: no task in progress")
	ErrTaskMismatch     = errors.New("fist: task does not match")
	ErrTaskNotFinished  = errors.New("fist: task not finished")
	ErrInvalidTime      = errors.New("fist: invalid task time")
	ErrBagFull          = errors.New("fist: bag is full")
	ErrNoAccPoint       = errors.New("fist: insufficient constitution point")
	ErrNoFeelPoint      = errors.New("fist: insufficient insight point")
	ErrNoCharacterPoint = errors.New("fist: insufficient character point")
	ErrNoJing           = errors.New("fist: insufficient energy")
	ErrNoXinShen        = errors.New("fist: insufficient xinshen")
	ErrNoTili           = errors.New("fist: insufficient tili")
	ErrNoYuanbao        = errors.New("fist: insufficient yuanbao")
	ErrUnknownTechnique = errors.New("fist: unknown technique")
	ErrTechniqueMax     = errors.New("fist: technique at max level")
	ErrNoFeaturePool    = errors.New("fist: technique has no feature pool")
	ErrNoFeature        = errors.New("fist: technique has no captured feature")
	ErrUnknownFeature   = errors.New("fist: unknown feature")
	ErrInvalidPage      = errors.New("fist: invalid talent page")
	ErrNothingToReset   = errors.New("fist: nothing to reset")
	ErrInvalidRequest   = errors.New("fist: invalid request")
	ErrNoTalentPage     = errors.New("fist: talent page limit reached")
	ErrMaxXinShenLevel  = errors.New("fist: xinshen level at maximum")
	ErrConfig           = errors.New("fist: content table missing")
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
