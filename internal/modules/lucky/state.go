package lucky

import (
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是角色档里的好运来活动状态键。
const stateKey = "_lucky"

// boxUsage 记录活动期内已兑换的礼盒个数, 按货币类型分开。
type boxUsage struct {
	LuckyPoint int64 `json:"lucky_point"`
	Yuanbao    int64 `json:"yuanbao"`
}

// ceilingState 对应官方 redis 里的累计充值额度与领奖标记 (fzjh:luckdraw:money /
// fzjh:luckdraw:prize)。本服没有充值账本, 只保留测试后门可清空的存档位。
type ceilingState struct {
	Money int64 `json:"money"`
	Prize int64 `json:"prize"`
}

// state 是 _lucky 的 JSON 结构。
type state struct {
	Boxes   boxUsage     `json:"boxes"`
	Ceiling ceilingState `json:"ceiling"`
}

// used 返回指定货币已兑换的礼盒个数。
func (s *state) used(kind string) int64 {
	switch kind {
	case boxLuckyPoint:
		return s.Boxes.LuckyPoint
	case boxYuanbao:
		return s.Boxes.Yuanbao
	default:
		return 0
	}
}

// addUsed 累加指定货币的礼盒个数。
func (s *state) addUsed(kind string, num int64) {
	switch kind {
	case boxLuckyPoint:
		s.Boxes.LuckyPoint += num
	case boxYuanbao:
		s.Boxes.Yuanbao += num
	}
}

// loadState 读取角色档里的 _lucky 状态。
func loadState(role *roledata.Role) state {
	var st state
	if raw := role.String(stateKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	return st
}

// saveState 把状态写回角色档。
func saveState(role *roledata.Role, st state) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("lucky: encoding state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}
