package challengemap

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("challengemap")

// 配表来源: 官方后台 tbl_dungeon_info 与客户端
// client_fz/res/script/challengeMap/mapInfo.lua 是同一批副本数据。官方 PHP
// 从 admin 库读 tbl_dungeon_info; 服务端仓库没有那套 admin 表, 因此把
// mapInfo.lua["map"] 的 164 行按本模块真正用到的字段固化成 assets/maps.json。
//
// 字段对照:
//
//	mapInfo.lua   tbl_dungeon_info   用途
//	id            id                 副本 id (tzfb0101)
//	type          1 普通 / 2 活动 / 3 特殊
//	strain        轶闻消耗
//	ExpendItem    前端消耗 (本服只回显/审计, 不扣客户端背包)
//	awardId       正常通关奖励策略
//	cleanId       匆匆了事奖励策略
//	rsesources    服务端发放的货币/物品
//	sign          进入副本签名
//	startTime/endTime  活动窗口 (YYYYMMDDHH)
//	activity      累计次数上限
//	daily         每日次数上限
//	notcleaningtime 禁止匆匆了事的时间段
type mapDef struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Type           int64           `json:"type"`
	Level          int64           `json:"level"`
	Strain         int64           `json:"strain"`
	Section        []int64         `json:"section"`
	Expend         json.RawMessage `json:"expend"`
	AwardID        string          `json:"awardId"`
	CleanID        string          `json:"cleanId"`
	RseResources   [][]any         `json:"rsesources"`
	Sign           json.RawMessage `json:"sign"`
	StartTime      string          `json:"startTime"`
	EndTime        string          `json:"endTime"`
	Activity       int64           `json:"activity"`
	Daily          int64           `json:"daily"`
	NotCleaningRaw json.RawMessage `json:"notcleaningtime"`
}

// Content 是副本配表的只读快照。
type Content struct {
	maps     map[string]*mapDef
	festival []*mapDef
	byGroup  map[int64][]*mapDef
}

// loadContent 解析内嵌配表; 数据损坏是构建缺陷, 不应在请求期静默降级。
func loadContent() (*Content, error) {
	raw, err := assetsFS.ReadFile("assets/maps.json")
	if err != nil {
		return nil, fmt.Errorf("challengemap: reading embedded maps: %w", err)
	}
	maps, err := decodeMapsTyped(raw)
	if err != nil {
		return nil, fmt.Errorf("challengemap: %w", err)
	}
	content := &Content{maps: maps, byGroup: map[int64][]*mapDef{}}
	for id, def := range maps {
		if def == nil {
			return nil, fmt.Errorf("challengemap: map %q is null", id)
		}
		if def.ID == "" {
			def.ID = id
		}
		if def.Type == 2 {
			content.festival = append(content.festival, def)
			if len(def.Section) > 0 {
				group := def.Section[0]
				content.byGroup[group] = append(content.byGroup[group], def)
			}
		}
	}
	sort.Slice(content.festival, func(i, j int) bool {
		return content.festival[i].ID < content.festival[j].ID
	})
	for group := range content.byGroup {
		list := content.byGroup[group]
		sort.Slice(list, func(i, j int) bool {
			return sectionOrder(list[i]) < sectionOrder(list[j])
		})
	}
	return content, nil
}

func sectionOrder(def *mapDef) int64 {
	if len(def.Section) < 2 {
		return 0
	}
	return def.Section[1]
}

// Map 返回副本配置。
func (c *Content) Map(id string) (*mapDef, bool) {
	def, ok := c.maps[id]
	return def, ok
}

// Expend 把配表里的 ExpendItem 还原成客户端认的结构。
func (d *mapDef) ExpendPayload() any {
	if len(d.Expend) == 0 {
		return map[string]any{}
	}
	var value any
	if err := json.Unmarshal(d.Expend, &value); err != nil {
		return map[string]any{}
	}
	return value
}

// Sign 返回进入副本签名。
func (d *mapDef) SignPayload() any {
	if len(d.Sign) == 0 {
		return map[string]any{}
	}
	var value any
	if err := json.Unmarshal(d.Sign, &value); err != nil {
		return map[string]any{}
	}
	return value
}

// PreviousFestival 返回同组里 section[1]-1 的副本 id。
// 官方 checkLastMapIsCleared: section = {组, 序号}, 前置副本必须先通关。
func (c *Content) PreviousFestival(def *mapDef) (string, bool) {
	if def == nil || len(def.Section) < 2 {
		return "", false
	}
	group, order := def.Section[0], def.Section[1]
	for _, candidate := range c.byGroup[group] {
		if sectionOrder(candidate) == order-1 {
			return candidate.ID, true
		}
	}
	return "", false
}

// resource 是 rsesources 的一项; ygpill 等配表货币在服务端是物品而非钱包币种。
type resource struct {
	ID  string
	Num int64
}

func (d *mapDef) Resources() []resource {
	out := make([]resource, 0, len(d.RseResources))
	for _, item := range d.RseResources {
		if len(item) < 2 {
			continue
		}
		id := strings.TrimSpace(toString(item[0]))
		if id == "" {
			continue
		}
		num := toInt(item[1])
		if num == 0 {
			num = 1
		}
		out = append(out, resource{ID: id, Num: num})
	}
	return out
}

func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return fmt.Sprint(typed)
	}
}

func toInt(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case json.Number:
		parsed, _ := typed.Int64()
		return parsed
	case string:
		parsed, _ := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return parsed
	default:
		return 0
	}
}

// parseWindowsTime 解析配表的副本时间。客户端格式是 10 位 YYYYMMDDHH;
// 官方构建工具里也出现过 14 位 YYYYMMDDHHMMSS, 两种都接受。
func parseWindowsTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	switch len(value) {
	case 10:
		parsed, err := time.ParseInLocation("2006010215", value, time.Local)
		return parsed, err == nil
	case 14:
		parsed, err := time.ParseInLocation("20060102150405", value, time.Local)
		return parsed, err == nil
	default:
		return time.Time{}, false
	}
}

// NotebookTicketID 返回该副本 ExpendItem 里配置的「奇闻札记」类票券 id
// (以 challengelv 开头)。官方票务是 ExpendItem 的“任一满足”组，札记入场
// 不消耗轶闻值。
func (d *mapDef) NotebookTicketID() string {
	if d == nil || len(d.Expend) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(d.Expend, &value); err != nil {
		return ""
	}
	var found string
	var walk func(any) bool
	walk = func(node any) bool {
		switch typed := node.(type) {
		case string:
			text := strings.TrimSpace(typed)
			if strings.HasPrefix(text, "challengelv") {
				found = text
				return true
			}
		case []any:
			for _, child := range typed {
				if walk(child) {
					return true
				}
			}
		case map[string]any:
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if walk(typed[key]) {
					return true
				}
			}
		}
		return false
	}
	walk(value)
	return found
}

// NotebookConfigured 表示该副本的 ExpendItem 允许奇闻札记入场。
func (d *mapDef) NotebookConfigured() bool { return d.NotebookTicketID() != "" }

// NotebookBypass 判断本次入场是否用奇闻札记免扣轶闻。
// consume 为 nil 时用于 enter 预检（只看配置），否则要求本次实际扣掉的
// consume_map 中包含配置的 challengelv* 票券。
func (d *mapDef) NotebookBypass(consume []consumeItem) bool {
	ticket := d.NotebookTicketID()
	if ticket == "" {
		return false
	}
	if consume == nil {
		return true
	}
	for _, item := range consume {
		if strings.TrimSpace(item.ID) == ticket {
			return true
		}
	}
	return false
}

// nonSweepWindow 解析 notcleaningtime: [开始, 结束] 14 位时间。
func (d *mapDef) nonSweepWindow() (time.Time, time.Time, bool) {
	if len(d.NotCleaningRaw) == 0 {
		return time.Time{}, time.Time{}, false
	}
	var raw []any
	if err := json.Unmarshal(d.NotCleaningRaw, &raw); err != nil || len(raw) < 2 {
		return time.Time{}, time.Time{}, false
	}
	start, okStart := parseWindowsTime(toString(raw[0]))
	end, okEnd := parseWindowsTime(toString(raw[1]))
	if !okStart || !okEnd {
		return time.Time{}, time.Time{}, false
	}
	return start, end, true
}
