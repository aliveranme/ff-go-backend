package groupfight

import (
	"fmt"
	"time"
)

// 官方常量 (modules/Fight/Config.php)。
const (
	// groupSize 是一个房间最多 7 人。
	groupSize = 7

	// 连胜场数与对应酒筹奖励。
	winThreeTimes   = 3
	winSixTimes     = 6
	winThreeJiuchou = 1
	winSixJiuchou   = 2

	// limitPoint 同时是积分绝对上限与每日获得上限 (Config::LIMIT_POINT)。
	limitPoint = 3000

	// intervalMinutes 是同一对手的挑战冷却 (Config::INTERVAL_MINUTES = 180)。
	intervalMinutes = 180

	// promotionSeconds 是直接晋级机会的有效期 (Config::$count_time = 2 天)。
	promotionSeconds = 172800

	// winNum 是结算晋级要求的主场胜场 (Config::WIN_NUM = 3)。
	winNum = 3

	// boardLimit 是房间排行榜返回条数。
	boardLimit = 10

	// sessionPeriod / sessionBattle 对应官方两日一结算、结算后 4 小时再开战。
	sessionPeriod = 48 * time.Hour
	sessionBattle = sessionPeriod - 4*time.Hour
)

// sessionAnchor 是奖励周期的时间锚点 (结算日 05:00)。
var sessionAnchor = time.Date(2017, 9, 7, 5, 0, 0, 0, time.Local)

// buffDef 对应 Config::$gf_conf['buffer'] 的一项。
type buffDef struct {
	ID             string
	Price          int64 // 元宝价格
	ExpiresSeconds int64 // 0 表示不过期 (鎏金缶)
	JiuchouPercent int64 // 兽首尊: 被挑战失败时保住酒筹的百分比
	WinLimit       int64 // 鎏金缶: 生效场次
}

// exchangeDef 对应 Config::$gf_conf['exchange'] 的一项。
type exchangeDef struct {
	ID    string
	Point int64
	Limit int64
}

// segmentDef 对应后台 tbl_group_conf 的一行; 官方从 admin 库读取后缓存到
// Redis config_cache。服务端仓库没有这批数据, 这里按 Config.php 注释里的
// 结构固化成两段, 并把实际生效的酒令 id 填进 gpBuff。
type segmentDef struct {
	ID          int64
	Name        string
	RoomNames   []string
	Buffs       []string
	RandNum     int
	NorRewards  []string
	HeadRewards []string
	Static      bool
}

// Content 是分组对抗配表的只读快照。
type Content struct {
	segments      map[int64]*segmentDef
	order         []int64
	buffs         map[string]*buffDef
	exchanges     map[string]*exchangeDef
	exchangeOrder []string
	refreshCost   map[string]int64
	refreshExpire time.Duration
}

// loadContent 构造内嵌配表; 配表是代码常量, 校验失败是构建缺陷。
func loadContent() (*Content, error) {
	c := &Content{
		segments: map[int64]*segmentDef{},
		buffs: map[string]*buffDef{
			// 兽首尊: 被同组玩家挑战失败时 50% 不掉酒筹, 持续 8 小时。
			"wine_item01": {ID: "wine_item01", Price: 100, ExpiresSeconds: 8 * 3600, JiuchouPercent: 50},
			// 鎏金缶: 接下来 6 场战斗攻击/防御 +5%, 不入背包。
			"wine_item02": {ID: "wine_item02", Price: 200, WinLimit: winSixTimes},
		},
		exchanges: map[string]*exchangeDef{
			"jingmai103": {ID: "jingmai103", Point: 1000, Limit: 10},
			"jingmai104": {ID: "jingmai104", Point: 100, Limit: 3},
		},
		exchangeOrder: []string{"jingmai103", "jingmai104"},
		refreshCost: map[string]int64{
			"norReward":  50,
			"headReward": 100,
		},
		refreshExpire: 6 * time.Hour,
	}

	// 甲子段: 静态奖励 (段位绑定), 房间酒令覆盖定时酒令 20/22/23。
	c.segments[1] = &segmentDef{
		ID:   1,
		Name: "甲子",
		RoomNames: []string{
			"梅花厅", "菊花厅", "兰花厅", "牡丹厅",
			"茉莉厅", "杜鹃厅", "杏花厅", "桃花厅",
		},
		Buffs:       []string{"jiuling20", "jiuling22", "jiuling23"},
		RandNum:     3,
		NorRewards:  []string{"libhaoid1"},
		HeadRewards: []string{"libaoid2"},
		Static:      true,
	}
	// 乙丑段: 随机装备奖励, 房间酒令覆盖战斗酒令 19/24/26/30。
	c.segments[2] = &segmentDef{
		ID:   2,
		Name: "乙丑",
		RoomNames: []string{
			"龟山厅", "鹤山厅", "黄山厅", "泰山厅",
			"衡山厅", "君山厅", "崂山厅", "茅山厅",
		},
		Buffs:       []string{"jiuling19", "jiuling24", "jiuling26", "jiuling30"},
		RandNum:     2,
		NorRewards:  []string{"randomequip1", "randomequip2", "randomequip3"},
		HeadRewards: []string{"randomequip4", "randomequip5", "randomequip6"},
		Static:      false,
	}
	c.order = []int64{1, 2}

	for id, def := range c.segments {
		if def == nil || def.ID != id || def.Name == "" || len(def.RoomNames) == 0 {
			return nil, fmt.Errorf("groupfight: invalid segment %d", id)
		}
		if def.RandNum <= 0 || def.RandNum > len(def.Buffs) {
			return nil, fmt.Errorf("groupfight: segment %d has invalid buff count", id)
		}
		if len(def.NorRewards) == 0 || len(def.HeadRewards) == 0 {
			return nil, fmt.Errorf("groupfight: segment %d has no rewards", id)
		}
	}
	for id, def := range c.buffs {
		if def == nil || def.ID != id || def.Price <= 0 {
			return nil, fmt.Errorf("groupfight: invalid buff %q", id)
		}
	}
	return c, nil
}

// Segment 返回过滤后的段位配置; 超过段位总数时按官方 filterSid 取模。
func (c *Content) Segment(sid int64) (*segmentDef, bool) {
	if len(c.order) == 0 {
		return nil, false
	}
	count := int64(len(c.order))
	if sid > count {
		sid = sid % count
	}
	if sid < 1 {
		sid = 1
	}
	def, ok := c.segments[sid]
	return def, ok
}

// SegmentCount 返回配置表中的段位总数 (Config::getSegNum)。
func (c *Content) SegmentCount() int64 { return int64(len(c.order)) }

// Buff 返回特殊效果配置。
func (c *Content) Buff(id string) (*buffDef, bool) {
	def, ok := c.buffs[id]
	return def, ok
}

// Exchange 返回积分兑换商品配置。
func (c *Content) Exchange(id string) (*exchangeDef, bool) {
	def, ok := c.exchanges[id]
	return def, ok
}

// ExchangeOrder 返回积分商店的固定商品顺序。
func (c *Content) ExchangeOrder() []string {
	out := make([]string, len(c.exchangeOrder))
	copy(out, c.exchangeOrder)
	return out
}

// RefreshCost 返回刷新奖励的元宝价格。
func (c *Content) RefreshCost(rewardType string) (int64, bool) {
	cost, ok := c.refreshCost[rewardType]
	return cost, ok
}
