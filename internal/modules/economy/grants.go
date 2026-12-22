package economy

import (
	"strings"
	"time"
)

const (
	// grantWindowSeconds 是派遣奖励的重试去重窗口, 与
	// fz_api/items_currency.py 的 DISPATCH_DUP_WINDOW 一致。
	//
	// 客户端 HTTP 层丢响应后会原样重发同一 body; 同一派遣任务的合法结算
	// 至少间隔一个任务周期, 所以不能永久占键。
	grantWindowSeconds int64 = 120
)

// grantedAddType 只认派遣任务形态的 addType (task123 / task123_y),
// 避免误伤同样带 addType 但语义不同的调用。
func grantAddType(addType string) bool {
	digits, ok := strings.CutPrefix(strings.TrimSpace(addType), "task")
	if !ok {
		return false
	}
	digits, _ = strings.CutSuffix(digits, "_y")
	if digits == "" {
		return false
	}
	for _, digit := range []byte(digits) {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}

func nowUnix() int64 { return time.Now().Unix() }

func timeSince(unixSeconds int64) int64 { return time.Now().Unix() - unixSeconds }
