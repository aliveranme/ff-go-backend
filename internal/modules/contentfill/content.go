package contentfill

import (
	"fmt"
	"sort"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

// contentFS 内嵌内容补全所需的游戏数据。
//
// 数据来源:
//   - teacher_goods.json: modules/Teacher/TeacherShop.php 的 teachShop_conf 缺省配置
//     (base_yuanbao=50 / goods_num=3 / 9 件普通商品), 名称与图标按 itemId 从
//     ARCHIVE/game-data/store/shoplist.json 补齐。
//   - festival_gifts.json: lib/SpringFestival.class.php 的档位表 (30/100/300/500/800),
//     具体商品按客户端 NewShouChongLayer.lua / LeiJiChongZhiLayer.lua 写死的 rewardList
//     解析成商店真货 (与 fz_api/content_fill.py 的核对结果一致)。
//   - festival_maps.json: 客户端 challengeMap/mapInfo.lua 中 type=2 的节庆副本,
//     按 section[0] 分组并按 section[1] 排序。
//   - sect_buildings.json: family/sectBuildInfo.json 的 17 种建筑 (名称/各等级门槛),
//     以及建筑 101「储宝库」的建材上限与 104/105/106 六级工坊的 +150 覆盖。
//   - feats.json: family/featInfo.json + family/featClassLevel.json。
//   - pursue.json: family/pursueEffectConfig.json + family/familyStateConfig.json。
//   - activities.json: fz_boot_server.py 上架清单 (名字逐字命中客户端 funcTab)。
var assetsFS = modules.ModuleFS("contentfill")

// Content 是只读内容层。
type Content struct {
	teacher    teacherContent
	gifts      giftContent
	maps       map[string][]festivalMap
	buildings  buildingContent
	feats      []featEntry
	classLevel []classLevelEntry
	effects    map[string]pursueEffect
	states     map[string]familyStateConfig
	activities []activityEntry
	products   map[string]int64
}

type teacherContent struct {
	BaseYuanbao int64         `json:"baseYuanbao"`
	GoodsNum    int64         `json:"goodsNum"`
	Goods       []teacherGood `json:"goods"`
}

type teacherGood struct {
	ItemID  string `json:"itemId"`
	ShopKey string `json:"shopKey"`
	Name    string `json:"name"`
	Dsc     string `json:"dsc"`
	Icon    string `json:"icon"`
	Price   int64  `json:"price"`
	Rand    int64  `json:"rand"`
	Menpai  string `json:"menpai"`
}

type giftContent struct {
	First     []giftItem            `json:"first"`
	Tiers     map[string][]giftItem `json:"tiers"`
	TierOrder []int64               `json:"tierOrder"`
}

type giftItem struct {
	Key    string `json:"key"`
	ItemID string `json:"itemId"`
	Name   string `json:"name"`
	Dsc    string `json:"dsc"`
	Icon   string `json:"icon"`
	Count  int64  `json:"count"`
	Orig   string `json:"orig"`
}

type festivalMap struct {
	ID       string `json:"id"`
	Index    int64  `json:"index"`
	Daily    int64  `json:"daily"`
	Activity int64  `json:"activity"`
}

type buildingContent struct {
	Buildings         []building        `json:"buildings"`
	MaterialLimits    []materialLimit   `json:"materialLimits"`
	MaterialOverrides map[string]int64  `json:"materialOverrides"`
	MaterialNames     map[string]string `json:"materialNames"`
}

type building struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Levels []buildingLevel `json:"levels"`
}

type buildingLevel struct {
	Level     int64    `json:"level"`
	MaxExp    int64    `json:"maxExp"`
	EffectIDs []string `json:"effectIds"`
}

type materialLimit struct {
	Level int64 `json:"level"`
	Limit int64 `json:"limit"`
}

type featEntry struct {
	ID         string      `json:"id"`
	Label      int64       `json:"label"`
	Camp       int64       `json:"camp"`
	Title      string      `json:"title"`
	Text       string      `json:"text"`
	AwardText  []string    `json:"awardText"`
	Awards     []featAward `json:"awards"`
	Completion []any       `json:"completion"`
}

type featAward struct {
	Key    string `json:"key"`
	ItemID string `json:"itemId"`
	Number int64  `json:"number"`
	Name   string `json:"name"`
}

type classLevelEntry struct {
	FamilyID   string `json:"familyId"`
	ClassLevel int64  `json:"classlevel"`
	Text       string `json:"text"`
	Featscount int64  `json:"featscount"`
}

type pursueEffect struct {
	ID                  int64   `json:"functionId"`
	BuildGetRewardNum   int64   `json:"buildGetRewardNum"`
	BuildReward         [][]any `json:"buildReward"`
	Eligibility         [][]any `json:"eligibility"`
	BuildCondition      [][]any `json:"buildCondition"`
	Buildtext           string  `json:"buildtext"`
	CondilevelCondition [][]any `json:"condilevelCondition"`
}

type familyStateConfig struct {
	ID             string `json:"id"`
	ConditionType  int64  `json:"conditionType"`
	ConditionValue int64  `json:"conditionValue"`
	Name           string `json:"name"`
	Text           string `json:"text"`
	IconID         string `json:"iconId"`
	RefreshType    int64  `json:"refreshType"`
}

type activityEntry struct {
	ID         int64  `json:"id"`
	ActivityID string `json:"activityId"`
	Name       string `json:"name"`
}

// loadContent 解析内嵌资产; 失败是构建缺陷。所有快照都先经过生成的
// contentmeta 强类型解码器 (拒绝未知字段与结构漂移) 再转换为领域结构。
func loadContent() (*Content, error) {
	c := &Content{}
	read := func(name string) ([]byte, error) {
		dir := "assets/"
		if name == "festival_gifts.json" || name == "activities.json" {
			dir = "extensions/"
		}
		raw, err := assetsFS.ReadFile(dir + name)
		if err != nil {
			return nil, fmt.Errorf("contentfill: reading %s: %w", name, err)
		}
		return raw, nil
	}
	raw, err := read("teacher_goods.json")
	if err != nil {
		return nil, err
	}
	if c.teacher, err = decodeTeacherGoods(raw); err != nil {
		return nil, err
	}
	raw, err = read("festival_gifts.json")
	if err != nil {
		return nil, err
	}
	if c.gifts, err = decodeFestivalGifts(raw); err != nil {
		return nil, err
	}
	raw, err = read("festival_maps.json")
	if err != nil {
		return nil, err
	}
	if c.maps, err = decodeFestivalMaps(raw); err != nil {
		return nil, err
	}
	raw, err = read("sect_buildings.json")
	if err != nil {
		return nil, err
	}
	if c.buildings, err = decodeSectBuildings(raw); err != nil {
		return nil, err
	}
	raw, err = read("feats.json")
	if err != nil {
		return nil, err
	}
	if c.feats, c.classLevel, err = decodeFeats(raw); err != nil {
		return nil, err
	}
	raw, err = read("pursue.json")
	if err != nil {
		return nil, err
	}
	if c.effects, c.states, err = decodePursue(raw); err != nil {
		return nil, err
	}
	raw, err = read("activities.json")
	if err != nil {
		return nil, err
	}
	if c.activities, err = decodeActivities(raw); err != nil {
		return nil, err
	}
	raw, err = read("festival_products.json")
	if err != nil {
		return nil, err
	}
	if c.products, err = decodeFestivalProducts(raw); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Content) teacherPool(menpai string) []teacherGood {
	if menpai == "" {
		menpai = "youxia"
	}
	out := make([]teacherGood, 0, len(c.teacher.Goods))
	for _, good := range c.teacher.Goods {
		if good.Menpai == menpai || good.Menpai == "normal" {
			out = append(out, good)
		}
	}
	return out
}

func (c *Content) teacherGood(itemID string) (teacherGood, bool) {
	for _, good := range c.teacher.Goods {
		if good.ItemID == itemID {
			return good, true
		}
	}
	return teacherGood{}, false
}

// festivalMaps 返回一个 groupId 下的节庆副本, 已按 section[1] 排序。
func (c *Content) festivalMaps(group string) ([]festivalMap, bool) {
	rows, ok := c.maps[group]
	if !ok || len(rows) == 0 {
		return nil, false
	}
	return rows, true
}

func (c *Content) firstGifts() []giftItem { return c.gifts.First }

func (c *Content) tierGifts(money int64) ([]giftItem, bool) {
	rows, ok := c.gifts.Tiers[fmt.Sprint(money)]
	return rows, ok && len(rows) > 0
}

func (c *Content) tierOrder() []int64 { return c.gifts.TierOrder }

func (c *Content) building(id string) (building, bool) {
	for _, b := range c.buildings.Buildings {
		if b.ID == id {
			return b, true
		}
	}
	return building{}, false
}

// buildLevel 复刻官方 SectBuilding::getBuildingLevel: exp 达到过的最高等级。
func (b building) level(exp int64) (level, maxExp int64) {
	level = 0
	for _, l := range b.Levels {
		if exp >= l.MaxExp {
			level = l.Level
		}
		if l.MaxExp > maxExp {
			maxExp = l.MaxExp
		}
	}
	return level, maxExp
}

// effectsAt 返回该等级生效的 effectid (官方 getSectBuildingEffects 按最高等级取)。
func (b building) effectsAt(level int64) []string {
	var out []string
	for _, row := range b.Levels {
		if row.Level <= level {
			out = row.EffectIDs
		}
	}
	return out
}

// materialLimits 按建筑等级给出 6 种建材的储存上限。
//
// 基准是储宝库 101 对应名位等级的「储存上限到 N 个」(360/420/510/600/720);
// 土窑 104 / 砖窑 105 / 木坊 106 的 6 级把各自建材再 +150 (三个 effecttext
// 写的是「储存上限增加150个」, 所以是基准加 150, 不是用 150 覆盖基准)。
func (c *Content) materialLimits(levels map[string]int64) map[string]int64 {
	base := int64(360)
	for _, row := range c.buildings.MaterialLimits {
		if levels["101"] >= row.Level && row.Limit > base {
			base = row.Limit
		}
	}
	owner := map[string]string{
		"bmaterials1": "104",
		"bmaterials2": "105",
		"bmaterials3": "106",
	}
	out := make(map[string]int64, 6)
	for _, attr := range materialAttrs {
		limit := base
		if bid, ok := owner[attr]; ok && levels[bid] >= 6 {
			limit += c.buildings.MaterialOverrides[attr]
		}
		out[attr] = limit
	}
	return out
}

func (c *Content) materialName(attr string) string {
	if name, ok := c.buildings.MaterialNames[attr]; ok {
		return name
	}
	return attr
}

func (c *Content) featsAll() []featEntry { return c.feats }

func (c *Content) feat(id string) (featEntry, bool) {
	for _, entry := range c.feats {
		if entry.ID == id {
			return entry, true
		}
	}
	return featEntry{}, false
}

func (c *Content) classLevels(family string) []classLevelEntry {
	out := make([]classLevelEntry, 0, len(c.classLevel))
	all := make([]classLevelEntry, 0, len(c.classLevel))
	for _, entry := range c.classLevel {
		if entry.FamilyID == family {
			out = append(out, entry)
		}
		all = append(all, entry)
	}
	if len(out) == 0 {
		out = all
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClassLevel < out[j].ClassLevel })
	return out
}

func (c *Content) pursueEffect(id string) (pursueEffect, bool) {
	effect, ok := c.effects[id]
	return effect, ok
}

func (c *Content) stateConfigs() map[string]familyStateConfig { return c.states }

func (c *Content) activityRows() []activityEntry { return c.activities }

// productPrice 返回官方商品键对应的真实充值额 (元); 支持完整商品键与 productN 后缀。
func (c *Content) productPrice(key string) (int64, bool) {
	key = strings.TrimSpace(key)
	if price, ok := c.products[key]; ok {
		return price, true
	}
	for full, price := range c.products {
		if strings.HasSuffix(full, "."+key) || strings.HasSuffix(full, "/"+key) {
			return price, true
		}
	}
	return 0, false
}
