package selfskill

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var catalogFS = modules.ModuleFS("selfskill")

// Catalog 是自创武学的只读配表, 由官方客户端表生成:
//
//	zhaoColors.lua["颜色表"]          颜料 (id/lock/yuanbao)
//	skillAfterAffix.lua["后缀内容"]   武学名后缀 (id/type/lock/yuanbao)
//	zhaosText.lua["系列"]+["文本内容"] 描述系列与文本 id
//	skillTemplates.lua["skills"]      15 个武学模板 (thirdType=客户端 methods)
//	zhaoTemplates.lua["招式"]         497 条招式模板 (action 即默认描述文本 id)
//	liLianTaskZhaos.lua["词缀规则"]   词缀档位数值 (10k/30k/40k 三档)
//	liLianTaskZhaos.lua["招式规则"]   品质分布 (1:14 / 2:3 / 3:12)
//	nameLibrary.lua["招式"]           随机招式名词库
//	params.lua["通用参数"]            6 招成书 / 5 招被动 / 各武学三型招式上限
//
// 官方管理后台的 config_selfwx_* 选项不在源码包里, 本表是它们的数据源等价物;
// doc.go 的差异表记录了无法复原的服务端选项。
type Catalog struct {
	Colors []Color            `json:"colors"`
	Affixs []Affix            `json:"affixs"`
	Series []Series           `json:"series"`
	Texts  map[string][]int64 `json:"texts"`
	Skills []SkillTemplate    `json:"skills"`
	Zhaos  []ZhaoTemplate     `json:"zhaos"`
	Rules  []AffixRule        `json:"rules"`
	Names  Names              `json:"names"`
	Params Params             `json:"params"`
	Props  []PropRate         `json:"props"`

	colorByID  map[int64]Color
	affixByID  map[int64]Affix
	seriesByID map[int64]Series
	skillByTh  map[int64]SkillTemplate
	zhaoByID   map[int64]ZhaoTemplate

	affixByType  map[int64][]Affix
	seriesByType map[int64][]Series
	zhaoByType   map[int64][]ZhaoTemplate

	// 词缀档位池: 2=精妙(1xxxx), 3=超凡(3xxxx), 4=神通(4xxxx)。
	affixTier map[int64][]AffixRule
	affixAll  []AffixRule

	textSet map[int64]struct{}
	propAdd map[string]float64
}

// Color 是招式颜料。
type Color struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Lock  int64  `json:"lock"`
	Price int64  `json:"price"`
}

// Affix 是武学名后缀。
type Affix struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Type  int64  `json:"type"`
	Lock  int64  `json:"lock"`
	Price int64  `json:"price"`
}

// Series 是一组招式描述文本。
type Series struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	WxType int64  `json:"wxtype"`
	Lock   int64  `json:"lock"`
	Price  int64  `json:"price"`
}

// SkillTemplate 是自创武学模板; ThirdType 与客户端上行 methods 一致。
type SkillTemplate struct {
	ID        int64 `json:"id"`
	ThirdType int64 `json:"thirdType"`
	Methods   int64 `json:"methods"`
}

// ZhaoTemplate 是招式模板; Action 同时是官方 getTemplateAction 返回的默认描述 id。
type ZhaoTemplate struct {
	ID         int64 `json:"id"`
	Type       int64 `json:"type"`
	Grade      int64 `json:"grade"`
	OutputType int64 `json:"outputType"`
	Action     int64 `json:"action"`
	UseType    int64 `json:"useType"`
}

// AffixRule 是词缀规则的一档数值 (官方 config_selfwx_affixEffect 的等价数据)。
type AffixRule struct {
	ID      int64  `json:"id"`
	AffixID string `json:"affixId"`
	Effect1 int64  `json:"effect1"`
	Effect2 int64  `json:"effect2"`
	Effect3 int64  `json:"effect3"`
	NeedLv  int64  `json:"needLv"`
	Random  int64  `json:"random"`
}

// Names 是随机招式名词库。
type Names struct {
	Words1 []string `json:"words1"`
	Words2 []string `json:"words2"`
	Words3 []string `json:"words3"`
}

// Params 是 params.lua 的成书/招式上限参数。
type Params struct {
	CompleteAllNum     int64            `json:"completeAllNum"`
	CompleteGeneralNum int64            `json:"completeGeneralNum"`
	ZhaoMax            map[string]int64 `json:"zhaoMax"`
	QualityWeights     [][2]int64       `json:"qualityWeights"`
}

// PropRate 是创作卷轴对成功率的加成 (官方 config_selfwx_prop.successRateAdd)。
type PropRate struct {
	PropID         string  `json:"propId"`
	SuccessRateAdd float64 `json:"successRateAdd"`
}

// loadCatalog 解码内嵌配表并建立索引。
func loadCatalog() (*Catalog, error) {
	raw, err := catalogFS.ReadFile("assets/catalog.json")
	if err != nil {
		return nil, fmt.Errorf("selfskill: reading catalog: %w", err)
	}
	var catalog Catalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, fmt.Errorf("selfskill: decoding catalog: %w", err)
	}
	if err := catalog.index(); err != nil {
		return nil, err
	}
	return &catalog, nil
}

func (c *Catalog) index() error {
	if len(c.Colors) == 0 || len(c.Skills) == 0 || len(c.Zhaos) == 0 {
		return fmt.Errorf("selfskill: catalog is missing colors/skills/zhaos")
	}
	c.colorByID = make(map[int64]Color, len(c.Colors))
	c.affixByType = make(map[int64][]Affix)
	c.seriesByType = make(map[int64][]Series)
	c.zhaoByType = make(map[int64][]ZhaoTemplate)
	for _, color := range c.Colors {
		c.colorByID[color.ID] = color
	}
	c.affixByID = make(map[int64]Affix, len(c.Affixs))
	for _, affix := range c.Affixs {
		c.affixByID[affix.ID] = affix
		c.affixByType[affix.Type] = append(c.affixByType[affix.Type], affix)
	}
	c.seriesByID = make(map[int64]Series, len(c.Series))
	for _, series := range c.Series {
		c.seriesByID[series.ID] = series
		c.seriesByType[series.WxType] = append(c.seriesByType[series.WxType], series)
	}
	for _, list := range c.seriesByType {
		sort.SliceStable(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	}
	for _, list := range c.affixByType {
		sort.SliceStable(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	}
	c.skillByTh = make(map[int64]SkillTemplate, len(c.Skills))
	for _, skill := range c.Skills {
		c.skillByTh[skill.ThirdType] = skill
	}
	c.zhaoByID = make(map[int64]ZhaoTemplate, len(c.Zhaos))
	for _, zhao := range c.Zhaos {
		c.zhaoByID[zhao.ID] = zhao
		c.zhaoByType[zhao.Type] = append(c.zhaoByType[zhao.Type], zhao)
	}
	for _, list := range c.zhaoByType {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Grade < list[j].Grade })
	}
	c.affixTier = map[int64][]AffixRule{}
	for _, rule := range c.Rules {
		if rule.Effect1 <= 0 || rule.AffixID == "" {
			continue // 负面词缀 (轻击/绵软等) 不进入创作池
		}
		c.affixAll = append(c.affixAll, rule)
		switch {
		case rule.ID >= 10000 && rule.ID < 20000:
			c.affixTier[2] = append(c.affixTier[2], rule)
		case rule.ID >= 30000 && rule.ID < 40000:
			c.affixTier[3] = append(c.affixTier[3], rule)
		case rule.ID >= 40000 && rule.ID < 50000:
			c.affixTier[4] = append(c.affixTier[4], rule)
		}
	}
	c.textSet = map[int64]struct{}{}
	for _, ids := range c.Texts {
		for _, id := range ids {
			c.textSet[id] = struct{}{}
		}
	}
	c.propAdd = map[string]float64{}
	for _, prop := range c.Props {
		c.propAdd[prop.PropID] = prop.SuccessRateAdd
	}
	if c.Params.CompleteAllNum <= 0 {
		c.Params.CompleteAllNum = 6
	}
	if c.Params.CompleteGeneralNum <= 0 {
		c.Params.CompleteGeneralNum = 5
	}
	if len(c.Params.QualityWeights) == 0 {
		c.Params.QualityWeights = [][2]int64{{1, 14}, {2, 3}, {3, 12}, {4, 1}}
	}
	return nil
}

// Color 按 id 查颜料。
func (c *Catalog) Color(id int64) (Color, bool) {
	color, ok := c.colorByID[id]
	return color, ok
}

// Affix 按 id 查后缀。
func (c *Catalog) Affix(id int64) (Affix, bool) {
	affix, ok := c.affixByID[id]
	return affix, ok
}

// SeriesByID 按 id 查描述系列。
func (c *Catalog) SeriesByID(id int64) (Series, bool) {
	series, ok := c.seriesByID[id]
	return series, ok
}

// Zhao 按 id 查招式模板。
func (c *Catalog) Zhao(id int64) (ZhaoTemplate, bool) {
	zhao, ok := c.zhaoByID[id]
	return zhao, ok
}

// SkillByThird 按客户端上行 methods (武学三型) 查武学模板。
func (c *Catalog) SkillByThird(third int64) (SkillTemplate, bool) {
	skill, ok := c.skillByTh[third]
	return skill, ok
}

// AffixesForType 返回某武学三型可用的武学名后缀。
func (c *Catalog) AffixesForType(third int64) []Affix {
	return c.affixByType[third]
}

// SeriesForType 返回某武学三型的描述系列。
func (c *Catalog) SeriesForType(third int64) []Series {
	return c.seriesByType[third]
}

// ZhaosForType 返回某武学三型的招式模板。
func (c *Catalog) ZhaosForType(third int64) []ZhaoTemplate {
	return c.zhaoByType[third]
}

// TextsForSeries 返回一个描述系列的文本 id。
func (c *Catalog) TextsForSeries(id int64) []int64 {
	return c.Texts[fmt.Sprintf("%d", id)]
}

// HasText 判断文本 id 是否存在。
func (c *Catalog) HasText(id int64) bool {
	_, ok := c.textSet[id]
	return ok
}

// ZhaoMax 返回官方 params.creat_zhao_numMax 的招式上限 (缺省 49)。
func (c *Catalog) ZhaoMax(third int64) int64 {
	if limit, ok := c.Params.ZhaoMax[fmt.Sprintf("%d", third)]; ok && limit > 0 {
		return limit
	}
	return 49
}

// PropSuccessRate 返回创作卷轴的成功率加成。
func (c *Catalog) PropSuccessRate(propID string) float64 {
	return c.propAdd[strings.TrimSpace(propID)]
}

// DefaultDsc 返回某武学三型的兜底描述 id。
func (c *Catalog) DefaultDsc(third int64) int64 {
	for _, series := range c.seriesByType[third] {
		if ids := c.TextsForSeries(series.ID); len(ids) > 0 {
			return ids[0]
		}
	}
	return 1
}
