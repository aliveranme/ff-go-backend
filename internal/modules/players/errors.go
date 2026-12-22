package players

import (
	"errors"
	"fmt"
)

var (
	// ErrNotFound 表示玩家不存在。
	ErrNotFound = errors.New("player not found")
	// ErrNameTaken 表示昵称已被占用。
	ErrNameTaken = errors.New("player name already taken")
)

// ValidationError 表示客户端输入不合法, Field 用于定位出错字段。
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid %s: %s", e.Field, e.Message)
}
