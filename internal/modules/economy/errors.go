package economy

import "errors"

var (
	// ErrInvalidRequest 表示请求形状/数值不合法 (官方 errcode 1)。
	ErrInvalidRequest = errors.New("economy: invalid request")

	// ErrDuplicateGrant 表示同一派遣奖励 addType 在去重窗口内重复领取
	// (官方 errcode 2)。
	ErrDuplicateGrant = errors.New("economy: duplicate grant")
)
