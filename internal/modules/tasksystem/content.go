package tasksystem

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"
)

//go:embed assets/config.json assets/goods.json
var assetsFS embed.FS

// activity 是限时历练活动窗口。
//
// 官方配置来自 limitedTimeActivity.json 的一份 Sheet1 行, 活动开关由
// Activity::getActivityByItemId 提供的 is_open/status 决定。服务端归档里没有
// Activity 表, 这里把窗口直接写进内嵌配置: Start/End 为空表示长期开放。
type activity struct {
	ID           int64    `json:"id"`
	ActivityID   string   `json:"activityId"`
	Name         string   `json:"name"`
	DetailTime   string   `json:"detailTime"`
	DetailDesc   []string `json:"detailDesc"`
	RefreshMoney int64    `json:"refreshMoney"`
	TaskTimes    int64    `json:"taskTimes"`
	LevelID      []int64  `json:"levelId"`
	Start        string   `json:"start"`
	End          string   `json:"end"`
}

// task 是 limitedTimeExperience.json 的一行任务配置。
type task struct {
	ID         int64  `json:"id"`
	TaskType   string `json:"tasktype"`
	Name       string `json:"name"`
	Desc       string `json:"desc"`
	CNum       int64  `json:"cnumber"`
	NeedPoints int64  `json:"needpoints"`
	Weight     int64  `json:"weight"`
	StartTime  string `json:"starttime"`
	EndTime    string `json:"endtime"`
}

// tier 是 limitedTimeGfit.json 的一档积分宝箱。
type tier struct {
	ID         int64   `json:"id"`
	NeedPoints int64   `json:"needpoints"`
	GiftIDs    []int64 `json:"giftIds"`
}

// giftRow 是礼包里的一对 (商品键, 数量)。
type giftRow struct {
	Goods string
	Num   int64
}

// goods 是 store/shoplist.lua 的商品行: ID 是商品键, ItemID 是真物品/货币键。
type goods struct {
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	IType  int64  `json:"itype"`
}

// content 是历练活动的内嵌配置快照。
type content struct {
	Activities []activity                      `json:"activities"`
	Tasks      []task                          `json:"tasks"`
	Tiers      []tier                          `json:"tiers"`
	Gifts      map[string][][2]json.RawMessage `json:"gifts"`
	Goods      map[string]goods                `json:"-"`
}

// loadContent 解析内嵌配置; 配置残缺时直接报错, 不带着半张表上线。
func loadContent() (*content, error) {
	raw, err := assetsFS.ReadFile("assets/config.json")
	if err != nil {
		return nil, fmt.Errorf("tasksystem: reading config: %w", err)
	}
	var cfg content
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("tasksystem: decoding config: %w", err)
	}
	goodsRaw, err := assetsFS.ReadFile("assets/goods.json")
	if err != nil {
		return nil, fmt.Errorf("tasksystem: reading goods: %w", err)
	}
	if err := json.Unmarshal(goodsRaw, &cfg.Goods); err != nil {
		return nil, fmt.Errorf("tasksystem: decoding goods: %w", err)
	}
	if len(cfg.Activities) == 0 || len(cfg.Tasks) == 0 || len(cfg.Tiers) == 0 || len(cfg.Gifts) == 0 {
		return nil, fmt.Errorf("tasksystem: embedded config is empty")
	}
	return &cfg, nil
}

// activityByID 按客户端上报的 activity_id 取活动。
//
// 客户端传的是 actionId (活动字符串 id, 如 trainingtask), 官方 PHP 也接受
// 数字活动 id; 两种写法都认。
func (c *content) activityByID(id string) (activity, bool) {
	if id == "" {
		return activity{}, false
	}
	for _, act := range c.Activities {
		if act.ActivityID == id || strconv.FormatInt(act.ID, 10) == id {
			return act, true
		}
	}
	return activity{}, false
}

// openActivity 返回第一个开启的活动; 用于没有 activity_id 的加分接口
// (官方 TrainingTask(null, uid) 会落到第一个开启的活动)。
func (c *content) openActivity(now time.Time) (activity, bool) {
	for _, act := range c.Activities {
		if act.open(now) {
			return act, true
		}
	}
	return activity{}, false
}

// open 判断活动窗口是否包含 now; Start/End 为空表示长期开放。
func (a activity) open(now time.Time) bool {
	if a.Start == "" && a.End == "" {
		return true
	}
	day := dayKey(now)
	if a.Start != "" && day < a.Start {
		return false
	}
	if a.End != "" && day > a.End {
		return false
	}
	return true
}

// tasksInWindow 返回当期任务配置。
//
// 官方 checkActivityIsOpen 按 starttime/endtime 过滤; 任务表按 starttime 分
// 多期, 这里保留全部在窗口内的行 (即当前期), 并保持配表顺序。
func (c *content) tasksInWindow(now time.Time) []task {
	day := dayKey(now)
	out := make([]task, 0, len(c.Tasks))
	for _, item := range c.Tasks {
		if item.StartTime != "" && day < item.StartTime {
			continue
		}
		if item.EndTime != "" && day > item.EndTime {
			continue
		}
		out = append(out, item)
	}
	return out
}

// tiersFor 返回活动挂载的积分档位, 按积分升序 (与客户端排序一致)。
func (c *content) tiersFor(act activity) []tier {
	allowed := make(map[int64]struct{}, len(act.LevelID))
	for _, id := range act.LevelID {
		allowed[id] = struct{}{}
	}
	out := make([]tier, 0, len(c.Tiers))
	for _, item := range c.Tiers {
		if _, ok := allowed[item.ID]; ok {
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NeedPoints != out[j].NeedPoints {
			return out[i].NeedPoints < out[j].NeedPoints
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// tierByID 取活动的某一档。
func (c *content) tierByID(act activity, rid int64) (tier, bool) {
	for _, item := range c.tiersFor(act) {
		if item.ID == rid {
			return item, true
		}
	}
	return tier{}, false
}

// giftRows 把礼包 id 解析成 (商品键, 数量) 列表。
//
// 官方礼包表写法固定为 [[商品键, 数量], ...]; 商品键可能是字符串或数字。
func (c *content) giftRows(giftID int64) ([]giftRow, bool) {
	raw, ok := c.Gifts[strconv.FormatInt(giftID, 10)]
	if !ok {
		return nil, false
	}
	rows := make([]giftRow, 0, len(raw))
	for _, pair := range raw {
		if len(pair) != 2 {
			continue
		}
		var key string
		if err := json.Unmarshal(pair[0], &key); err != nil {
			var number json.Number
			if err := json.Unmarshal(pair[0], &number); err != nil {
				continue
			}
			key = number.String()
		}
		var num int64
		if err := json.Unmarshal(pair[1], &num); err != nil {
			continue
		}
		if key == "" || num <= 0 {
			continue
		}
		rows = append(rows, giftRow{Goods: key, Num: num})
	}
	return rows, len(rows) > 0
}

// good 按商品键取商品目录行。
func (c *content) good(key string) (goods, bool) {
	item, ok := c.Goods[key]
	return item, ok
}

// taskConf 返回某任务在配置里的那一行。
func (c *content) taskConf(now time.Time, id int64) (task, bool) {
	for _, item := range c.tasksInWindow(now) {
		if item.ID == id {
			return item, true
		}
	}
	return task{}, false
}
