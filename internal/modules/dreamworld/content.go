package dreamworld

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("dreamworld")

// 配表来源都是客户端资源表, 不是后台 Options:
//
//	assets/goods.json      dreamworld/dreamzhaimengge.lua["Sheet1"] (361 件摘梦阁商品)
//	assets/rewards.json    map/mapItemAttr/Rewards.lua (5513 条奖励内容)
//	assets/talents.json    dreamworld/dreamtfskill.lua["天赋表"] (141 条周公之术天赋)
//	assets/floor_exp.json  dreamworld/dreamfloorexp.lua["Sheet1"] (40 层) +
//	                       nanke/dreamworld/dreamfloorexp.lua["Sheet1"] (20 条, type 1/2)
//
// 官方 PHP 在后台 Options 里读 dream_reward_roles / dream_reward_floor /
// dream_reward_wxrule / dream_pijuan_config; 这些表不在本仓库。客户端
// RewardManager2 与 drUnit.lua 引用的 rewardId 全部命中 Rewards.lua, 所以
// 本模块按客户端表展开奖励 (与 fz_api/dream_world.py 同一口径), 不伪造概率表。
// 详情与缺口见 doc.go。

// goods 是摘梦阁的一件商品 (dreamzhaimengge.lua)。
type goods struct {
	OnlyID int64  `json:"onlyId"`
	ID     string `json:"id"`
	Name   string `json:"name"`
	Price  int64  `json:"price"`
	Number int64  `json:"number"`
	Type   int64  `json:"type"` // 1=物品 2=武学
	Limit1 int64  `json:"limit1"`
	Limit2 int64  `json:"limit2"`
	Group  int64  `json:"group"`
	Menpai string `json:"menpai,omitempty"`
	Con    int64  `json:"con,omitempty"`
}

// rewardRow 是 Rewards.lua 的一行; Number 可能是数字或 "min;max"。
type rewardRow struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Number  any    `json:"number"`
	Calc    string `json:"calc,omitempty"`
	Formula string `json:"formula,omitempty"`
}

// talentRow 是 dreamtfskill.lua 的一行 (只保留结算与展示要用的字段)。
type talentRow struct {
	Name  string `json:"name"`
	Money int64  `json:"money"`
	Exp   int64  `json:"exp"`
	Group int64  `json:"group"`
	Level int64  `json:"level"`
	Text  string `json:"text"`
}

// floorExp 是每层经验; Fond 的条目带 chessType (1/2)。
type floorExp struct {
	Floor     int64 `json:"floor"`
	Exp       int64 `json:"exp"`
	ChessType int64 `json:"type,omitempty"`
}

// Content 是配表的只读快照。
type Content struct {
	goods       []goods
	byOnlyID    map[int64]*goods
	rewards     map[string]rewardRow
	talents     map[string]talentRow
	dreamExp    []floorExp
	fondExp     []floorExp
	dreamExpMap map[int64]int64
	fondExpMap  map[[2]int64]int64
	dreamMax    int64
	fondFinal   map[int64]int64
	talentYiyu  map[int64]int64
}

// fondFinalFloors 来自官方 DreamController::settleOverdueFondDream 的注释:
// "chessType为1代表5层 2代表8层". 客户端楼层表每类都列到 10 层(尾部 exp=0),
// 不能把表尾当最终层, 否则南柯永远不会进入 is_final 状态。
var fondFinalFloors = map[int64]int64{1: 5, 2: 8}

func normalizeChessType(chessType int64) int64 {
	if chessType <= 0 {
		return 1
	}
	return chessType
}

// loadContent 解析内嵌配表; 数据损坏属于构建缺陷, 不在请求期静默降级。
func loadContent() (*Content, error) {
	content := &Content{
		byOnlyID: map[int64]*goods{},
		rewards:  map[string]rewardRow{},
		talents:  map[string]talentRow{},
	}
	goodsRaw, err := assetsFS.ReadFile("assets/goods.json")
	if err != nil {
		return nil, fmt.Errorf("dreamworld: reading goods.json: %w", err)
	}
	if content.goods, err = decodeGoods(goodsRaw); err != nil {
		return nil, err
	}
	rewardsRaw, err := assetsFS.ReadFile("assets/rewards.json")
	if err != nil {
		return nil, fmt.Errorf("dreamworld: reading rewards.json: %w", err)
	}
	if content.rewards, err = decodeRewards(rewardsRaw); err != nil {
		return nil, err
	}
	talentsRaw, err := assetsFS.ReadFile("assets/talents.json")
	if err != nil {
		return nil, fmt.Errorf("dreamworld: reading talents.json: %w", err)
	}
	if content.talents, err = decodeTalents(talentsRaw); err != nil {
		return nil, err
	}
	floorRaw, err := assetsFS.ReadFile("assets/floor_exp.json")
	if err != nil {
		return nil, fmt.Errorf("dreamworld: reading floor_exp.json: %w", err)
	}
	if content.dreamExp, content.fondExp, err = decodeFloorExp(floorRaw); err != nil {
		return nil, err
	}
	if len(content.goods) == 0 || len(content.rewards) == 0 || len(content.dreamExp) == 0 {
		return nil, fmt.Errorf("dreamworld: embedded content is incomplete")
	}
	sort.Slice(content.goods, func(i, j int) bool { return content.goods[i].OnlyID < content.goods[j].OnlyID })
	for index := range content.goods {
		row := &content.goods[index]
		content.byOnlyID[row.OnlyID] = row
	}
	content.prepare()
	return content, nil
}

// prepare 预计算楼层与天赋查表, 避免每次结算线性扫描配表。
func (c *Content) prepare() {
	c.dreamExpMap = make(map[int64]int64, len(c.dreamExp))
	for _, row := range c.dreamExp {
		c.dreamExpMap[row.Floor] = row.Exp
		if row.Floor > c.dreamMax {
			c.dreamMax = row.Floor
		}
	}
	if c.dreamMax <= 0 {
		c.dreamMax = 40
	}
	c.fondExpMap = make(map[[2]int64]int64, len(c.fondExp))
	tableMax := map[int64]int64{}
	for _, row := range c.fondExp {
		ct := normalizeChessType(row.ChessType)
		key := [2]int64{ct, row.Floor}
		if _, exists := c.fondExpMap[key]; !exists {
			c.fondExpMap[key] = row.Exp
		}
		if row.Floor > tableMax[ct] {
			tableMax[ct] = row.Floor
		}
	}
	c.fondFinal = make(map[int64]int64, len(tableMax))
	for ct, top := range tableMax {
		final := fondFinalFloors[ct]
		if final <= 0 || final > top {
			final = top
		}
		c.fondFinal[ct] = final
	}
	var overview int64
	for _, top := range tableMax {
		if top > overview {
			overview = top
		}
	}
	if overview <= 0 {
		overview = 20
	}
	c.fondFinal[0] = overview
	c.talentYiyu = make(map[int64]int64, len(c.talents))
	for key, row := range c.talents {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		match := yiyuText.FindStringSubmatch(row.Text)
		if len(match) != 2 {
			continue
		}
		if value, err := strconv.ParseInt(match[1], 10, 64); err == nil && value > 0 {
			c.talentYiyu[id] = value
		}
	}
}

// Goods 返回按 onlyId 升序的商品表。
func (c *Content) Goods() []goods { return c.goods }

// Good 按 onlyId 查商品。
func (c *Content) Good(onlyID int64) (*goods, bool) {
	row, ok := c.byOnlyID[onlyID]
	return row, ok
}

// FloorExp 返回某层经验; fond 时按 chessType 过滤。
func (c *Content) FloorExp(fond bool, floor, chessType int64) int64 {
	if fond {
		return c.fondExpMap[[2]int64{normalizeChessType(chessType), floor}]
	}
	return c.dreamExpMap[floor]
}

// MaxFloor 返回该玩法的最高有效层: 梦境 40 层, 南柯按 chessType 为 5/8 层。
func (c *Content) MaxFloor(fond bool, chessType int64) int64 {
	if !fond {
		return c.dreamMax
	}
	return c.FinalFloor(chessType)
}

// FinalFloor 返回南柯某棋局类型的最终层 (官方: type 1 = 5 层, type 2 = 8 层);
// 未知类型回退到配表最高层。
func (c *Content) FinalFloor(chessType int64) int64 {
	if final := c.fondFinal[normalizeChessType(chessType)]; final > 0 {
		return final
	}
	if final := c.fondFinal[0]; final > 0 {
		return final
	}
	return 20
}

var yiyuText = regexp.MustCompile(`额外获得\s*(\d+)\s*梦内呓语`)

// TalentYiyuBonus 复现 fz_api/dream_world.py _yiyu_bonus: 已解锁的
// "天随人愿" 各级文案里写明的额外梦内呓语之和。文案是客户端自己的配表,
// 不引入任何自造数值。
func (c *Content) TalentYiyuBonus(unlocked []int64) int64 {
	total := int64(0)
	seen := make(map[int64]struct{}, len(unlocked))
	for _, id := range unlocked {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		total += c.talentYiyu[id]
	}
	return total
}

// attrIDs 是客户端 RewardManager2.lua:118-145 的 attr_list 反查表。
var attrIDs = map[string]int64{
	"exp": 1, "pot": 2, "weiwang": 3, "yueli": 4, "money": 5, "zhengqi": 6,
	"dreamCoins": 7, "sober": 8, "pijuan": 9, "dreamYiYu": 10, "lv": 20,
	"dreamPoints": 21, "qiMax": 22, "neiliMax": 23, "qi": 24, "neili": 25,
	"str": 26, "con": 27, "dex": 28, "secStr": 29, "secCon": 30, "secDex": 31,
	"qiPercent": 32, "zhounianqin_jf": 40, "zhounianliquan": 41, "daily_point": 42,
}

// attrIgnore 是 Rewards.lua 里出现但客户端 attr_list 不认的属性名。
var attrIgnore = map[string]struct{}{"gold": {}, "jing": {}, "yinpiao": {}}

// rewardPayload 是客户端 RewardManager2:getReward 认的奖励桶。
type rewardPayload struct {
	Item1   map[string]int64 `json:"item1"`
	Item2   map[string]int64 `json:"item2"`
	NetAttr map[string]int64 `json:"net_attrTab"`
	LocAttr map[string]int64 `json:"loc_attrTab"`
	Skill   []any            `json:"skillTab"`
}

func newRewardPayload() rewardPayload {
	return rewardPayload{
		Item1:   map[string]int64{},
		Item2:   map[string]int64{},
		NetAttr: map[string]int64{},
		LocAttr: map[string]int64{},
		Skill:   []any{},
	}
}

// map 转成客户端 JSON 形状 (空桶也必须是对象/数组, 客户端会 pairs/ipairs)。
func (p rewardPayload) toMap() map[string]any {
	return map[string]any{
		"item1":       intMap(p.Item1),
		"item2":       intMap(p.Item2),
		"net_attrTab": intMap(p.NetAttr),
		"loc_attrTab": intMap(p.LocAttr),
		"skillTab":    p.Skill,
	}
}

// ExpandReward 把 Rewards.lua 的一条 (或 `;`/`|` 分隔的多条) 奖励摊进桶。
//
// 官方 setDreamRewardRoles 只把属性 7 (dreamCoins) / 10 (dreamYiYu) 放进
// net_attrTab (服务端发放), 其它属性放 loc_attrTab 由客户端加到角色上;
// 这里完全照做。
func (c *Content) ExpandReward(rewardID string) (rewardPayload, bool) {
	out := newRewardPayload()
	found := false
	for _, segment := range splitRewardIDs(rewardID) {
		row, ok := c.rewards[segment]
		if !ok {
			continue
		}
		found = true
		count := c.rewardNumber(row)
		switch strings.TrimSpace(row.Type) {
		case "物品":
			if row.Name == "" || count <= 0 {
				continue
			}
			out.Item1[row.Name] += count
		case "属性":
			if _, ignored := attrIgnore[row.Name]; ignored {
				continue
			}
			id, ok := attrIDs[row.Name]
			if !ok {
				continue
			}
			key := strconv.FormatInt(id, 10)
			if id == 7 || id == 10 {
				out.NetAttr[key] += count
			} else {
				out.LocAttr[key] += count
			}
		default:
			// `称号` 等客户端没有对应桶, 跳过而不是硬塞。
		}
	}
	return out, found
}

func splitRewardIDs(raw string) []string {
	fields := strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool { return r == ';' || r == '|' })
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field = strings.TrimSpace(field); field != "" {
			out = append(out, field)
		}
	}
	return out
}

// rewardNumber 解析 rwNumber; "min;max" (随机类) 取区间随机值。
func (c *Content) rewardNumber(row rewardRow) int64 {
	switch value := row.Number.(type) {
	case float64:
		return int64(value)
	case json.Number:
		parsed, _ := value.Int64()
		return parsed
	case string:
		if !strings.Contains(value, ";") {
			parsed, _ := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			return parsed
		}
		parts := strings.SplitN(value, ";", 2)
		low, _ := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
		high, _ := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
		if high < low {
			low, high = high, low
		}
		if high <= low {
			return low
		}
		return low + rand.Int64N(high-low+1)
	default:
		return 0
	}
}

// intMap 把 map[string]int64 复制成 JSON 对象; 保持客户端需要的对象形状。
func intMap(source map[string]int64) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}
