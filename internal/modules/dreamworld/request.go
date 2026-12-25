package dreamworld

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// number 把 JSON 数字/数字字符串归一成 int64。
func number(value any) int64 {
	switch typed := value.(type) {
	case nil:
		return 0
	case int:
		return int64(typed)
	case int64:
		return typed
	case float64:
		return int64(typed)
	case json.Number:
		parsed, _ := typed.Int64()
		if parsed == 0 {
			if float, err := typed.Float64(); err == nil {
				return int64(float)
			}
		}
		return parsed
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0
		}
		if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return parsed
		}
		if float, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return int64(float)
		}
		return 0
	default:
		return 0
	}
}

// text 把 JSON 标量归一成字符串。
func text(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		if typed {
			return "1"
		}
		return "0"
	default:
		return fmt.Sprint(typed)
	}
}

// object 取 JSON 对象; 数组或标量返回 false。
func object(value any) (map[string]any, bool) {
	typed, ok := value.(map[string]any)
	return typed, ok && typed != nil
}

// list 取 JSON 数组。
func list(value any) ([]any, bool) {
	typed, ok := value.([]any)
	return typed, ok
}

// nested 取对象里的子对象 (例如 roleAttr.dreamWorld)。
func nested(value map[string]any, key string) map[string]any {
	if value == nil {
		return nil
	}
	child, _ := object(value[key])
	return child
}

// floorOf 读梦境人物当前楼层: dreamWorld.cFloor, 再退到 cFloor。
func floorOf(attr map[string]any, maxFloor int64) int64 {
	floor := number(nested(attr, "dreamWorld")["cFloor"])
	if floor <= 0 {
		floor = number(attr["cFloor"])
	}
	if floor < 1 {
		floor = 1
	}
	if maxFloor > 0 && floor > maxFloor {
		floor = maxFloor
	}
	return floor
}

// settlementFloor 复现官方 settlementDream: 只认 dreamWorld.eFloor, 不回退。
func settlementFloor(attr map[string]any) int64 {
	world := nested(attr, "dreamWorld")
	if world == nil {
		return 0
	}
	return number(world["eFloor"])
}

// signature 生成 roleAttr/rewardParams 的稳定摘要, 用于持久结算幂等。
func signature(parts ...any) string {
	raw, err := json.Marshal(parts)
	if err != nil {
		return "x"
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:16]
}

// playerMenpai 读主角色门派; 读不到时返回空 (不做商品门派限制)。
func playerMenpai(role *roledata.Role) string {
	if role == nil {
		return ""
	}
	for _, key := range []string{"menpaiId", "menpai", "familyId", "sect"} {
		if value := strings.TrimSpace(role.String(key)); value != "" {
			return value
		}
	}
	return familyMenpai(role.Doc)
}

// familyMenpai 从角色档 family 对象读门派 id (兼容 family.name / family.menpaiId)。
func familyMenpai(doc map[string]any) string {
	family := nested(doc, "family")
	if family == nil {
		return ""
	}
	for _, key := range []string{"menpaiId", "menpai", "name"} {
		if value := strings.TrimSpace(text(family[key])); value != "" {
			return value
		}
	}
	return ""
}

// parseEvents 解析 upload_event_record 的 params。
func parseEvents(value any) []eventRow {
	rows, ok := list(value)
	if !ok {
		return nil
	}
	out := make([]eventRow, 0, len(rows))
	for _, raw := range rows {
		entry, ok := object(raw)
		if !ok {
			continue
		}
		row := eventRow{
			Type:     strings.TrimSpace(text(entry["type"])),
			ID:       number(entry["id"]),
			Count:    number(entry["count"]),
			Currency: strings.TrimSpace(text(entry["currency"])),
			Cost:     eventCostValue(entry["cost"]),
		}
		if row.Type == "" || row.ID <= 0 {
			continue
		}
		if row.Count <= 0 {
			row.Count = 1
		}
		out = append(out, row)
	}
	return out
}

// eventCostValue 解析客户端上报的事件花费。负数按 0 处理 (与旧行为一致);
// 超出 int64 的数值返回 MaxInt64, 让上传时的余额校验拒绝而不是静默免费。
func eventCostValue(value any) int64 {
	switch typed := value.(type) {
	case nil:
		return 0
	case float64:
		if math.IsNaN(typed) || typed >= float64(math.MaxInt64) {
			return math.MaxInt64
		}
		if typed <= 0 {
			return 0
		}
		return int64(typed)
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			if parsed < 0 {
				return 0
			}
			return parsed
		}
		if parsed, err := typed.Float64(); err == nil {
			if math.IsNaN(parsed) || parsed >= float64(math.MaxInt64) {
				return math.MaxInt64
			}
			if parsed <= 0 {
				return 0
			}
			return int64(parsed)
		}
		return math.MaxInt64
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0
		}
		if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			if parsed < 0 {
				return 0
			}
			return parsed
		}
		if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
			if math.IsNaN(parsed) || parsed >= float64(math.MaxInt64) {
				return math.MaxInt64
			}
			if parsed <= 0 {
				return 0
			}
			return int64(parsed)
		}
		return math.MaxInt64
	default:
		n := number(value)
		if n < 0 {
			return 0
		}
		return n
	}
}

// skillFromAttr 从梦境人物/主角色里挑一门武学 id。
func skillFromAttr(attr map[string]any) string {
	if attr == nil {
		return ""
	}
	if id := skillFromCollection(attr["skills"]); id != "" {
		return id
	}
	if id := skillFromCollection(attr["skillPrepare"]); id != "" {
		return id
	}
	return ""
}

func skillFromCollection(value any) string {
	switch typed := value.(type) {
	case []any:
		for _, entry := range typed {
			if id := skillFromEntry(entry); id != "" {
				return id
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if strings.TrimSpace(key) == "" {
				continue
			}
			if id := skillFromEntry(typed[key]); id != "" {
				return id
			}
			return key
		}
	}
	return ""
}

func skillFromEntry(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case map[string]any:
		for _, key := range []string{"skillId", "id", "skill", "name"} {
			if id := strings.TrimSpace(text(typed[key])); id != "" {
				return id
			}
		}
	}
	return ""
}
