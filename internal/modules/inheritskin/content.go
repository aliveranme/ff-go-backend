package inheritskin

import (
	"encoding/json"
	"fmt"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("inheritskin")

// Theme 是官方 configureSystem/contentConfiguration.json「界面内容配置表」的一条。
//
// type: 1 普通售卖 / 2 限时售卖 / 3 默认赠送(开局即拥有);
// price 的单位是角色货币 canghuangling(苍黄令), 与 UiThemes::buyUiTheme 一致。
type Theme struct {
	ID      int64  `json:"id"`
	UIID    string `json:"uiId"`
	Name    string `json:"uiName"`
	Price   int64  `json:"price"`
	Type    int64  `json:"type"`
	Rarity  int64  `json:"rarity"`
	BuyTime int64  `json:"buyTime"`
	EndTime int64  `json:"endTime"`
	// ButtonBG/Button 是官方配置里的按钮贴图, 客户端 SkinThemeView 直接读。
	ButtonBG string `json:"buttonbg"`
	Button   string `json:"button"`
}

// Prop 是客户端 selfCreatedSkill/propMap.lua 的一件创作/改良道具。
//
// functionType: 1 创作卷轴 / 2 提升品质 / 3 同品质重构 / 4 重置词缀。
type Prop struct {
	PropID           string `json:"propId"`
	Name             string `json:"name"`
	FunctionType     int64  `json:"functionType"`
	NeedLevel        int64  `json:"needLevel"`
	NeedZhaoQuality  int64  `json:"needZhaoQuality"`
	InconformityText string `json:"inconformityText"`
	CostCutDown      int64  `json:"costCutDown"`
	ToQ2             int64  `json:"createToQ2Weights"`
	ToQ3             int64  `json:"createToQ3Weights"`
	ToQ4             int64  `json:"createToQ4Weights"`
}

// InheritanceRules 是官方 RoleController::begin/checkCanInherit 的门槛。
type InheritanceRules struct {
	MaxCount        int      `json:"maxCount"`
	LevelThresholds []int64  `json:"levelThresholds"`
	IntervalDays    []int64  `json:"intervalDays"`
	ChildAttrs      []string `json:"childAttrs"`
	ChildIntimacy   int64    `json:"childIntimacy"`
	MaxNameRunes    int      `json:"maxNameRunes"`
}

// WashRules 是官方 Discoupon::getAttrTimes/setAttrTimes 的常量。
type WashRules struct {
	Currency        string `json:"currency"`
	Price           int64  `json:"price"`
	Count           int64  `json:"count"`
	CooldownSeconds int64  `json:"cooldownSeconds"`
}

// SkillsRules 是先贤书案(记录/学习武学)的花费。
type SkillsRules struct {
	RecordCurrency string `json:"recordCurrency"`
	RecordCost     int64  `json:"recordCost"`
	LearnCurrency  string `json:"learnCurrency"`
	LearnCost      int64  `json:"learnCost"`
}

// TaskRules 是地宫古迹 task22 的完成线与掉落。
type TaskRules struct {
	ID              string  `json:"id"`
	Milestones      []int64 `json:"milestones"`
	RewardProp      string  `json:"rewardProp"`
	RewardPropCount int64   `json:"rewardPropCount"`
}

// Content 是本模块内嵌的官方配置快照。
type Content struct {
	Themes      []Theme          `json:"themes"`
	Props       []Prop           `json:"props"`
	Inheritance InheritanceRules `json:"inheritance"`
	Wash        WashRules        `json:"wash"`
	Skills      SkillsRules      `json:"skills"`
	Task        TaskRules        `json:"task"`

	themes map[string]Theme
	props  map[string]Prop
}

// loadContent 读取内嵌配置并建立索引。
func loadContent() (*Content, error) {
	raw, err := assetsFS.ReadFile("assets/content.json")
	if err != nil {
		return nil, fmt.Errorf("inheritskin: reading embedded content: %w", err)
	}
	var content Content
	if err := json.Unmarshal(raw, &content); err != nil {
		return nil, fmt.Errorf("inheritskin: decoding embedded content: %w", err)
	}
	if err := content.prepare(); err != nil {
		return nil, err
	}
	return &content, nil
}

func (c *Content) prepare() error {
	if len(c.Themes) == 0 {
		return fmt.Errorf("inheritskin: content has no ui themes")
	}
	if len(c.Props) == 0 {
		return fmt.Errorf("inheritskin: content has no self-created props")
	}
	if c.Inheritance.MaxCount <= 0 || len(c.Inheritance.LevelThresholds) == 0 {
		return fmt.Errorf("inheritskin: content has no inheritance thresholds")
	}
	if c.Wash.Count <= 0 || c.Wash.CooldownSeconds <= 0 || c.Wash.Currency == "" {
		return fmt.Errorf("inheritskin: content has no wash rules")
	}
	if c.Task.ID == "" || len(c.Task.Milestones) == 0 {
		return fmt.Errorf("inheritskin: content has no guji task rules")
	}

	c.themes = make(map[string]Theme, len(c.Themes))
	for _, theme := range c.Themes {
		id := strings.TrimSpace(theme.UIID)
		if id == "" {
			return fmt.Errorf("inheritskin: ui theme without uiId")
		}
		if theme.Price < 0 {
			return fmt.Errorf("inheritskin: ui theme %q has a negative price", id)
		}
		c.themes[id] = theme
	}
	c.props = make(map[string]Prop, len(c.Props))
	for _, prop := range c.Props {
		id := strings.TrimSpace(prop.PropID)
		if id == "" {
			return fmt.Errorf("inheritskin: self-created prop without propId")
		}
		c.props[id] = prop
	}
	return nil
}

// Theme 按 uiId 查皮肤配置。
func (c *Content) Theme(uiID string) (Theme, bool) {
	theme, ok := c.themes[uiID]
	return theme, ok
}

// ThemeList 按官方配置顺序返回全部皮肤。
func (c *Content) ThemeList() []Theme { return c.Themes }

// DefaultTheme 返回官方 type==3 的默认皮肤(开局即拥有并装备)。
func (c *Content) DefaultTheme() Theme {
	for _, theme := range c.Themes {
		if theme.Type == 3 {
			return theme
		}
	}
	return Theme{UIID: "default", Name: "默认界面"}
}

// Prop 按 propId 查创作/改良道具。
func (c *Content) Prop(propID string) (Prop, bool) {
	prop, ok := c.props[propID]
	return prop, ok
}

// PropMatchesType 复刻 get_propList/<propType> 的分组口径：
// 1 = 创作卷轴(functionType 1)，2 = 改良书卷(functionType 2/3/4)。
// 表里出现本模块不认识的 functionType 时两个池都给(宁可多给, 不让面板空着)。
func (c *Content) PropMatchesType(propID string, propType int64) bool {
	prop, ok := c.props[propID]
	if !ok {
		return false
	}
	if prop.FunctionType == 0 {
		return true
	}
	if propType == 1 {
		return prop.FunctionType == 1
	}
	return prop.FunctionType != 1
}

// NeedLevel 按传承次数返回等级门槛；超过表长时沿用最后一档。
func (c *Content) NeedLevel(inheritCount int64) int64 {
	table := c.Inheritance.LevelThresholds
	if len(table) == 0 {
		return 0
	}
	index := int(inheritCount)
	if index < 0 {
		index = 0
	}
	if index >= len(table) {
		index = len(table) - 1
	}
	return table[index]
}

// IntervalDays 按已完成的传承次数返回两次传承之间的间隔天数。
func (c *Content) IntervalDays(finished int64) int64 {
	table := c.Inheritance.IntervalDays
	if len(table) == 0 {
		return 0
	}
	index := int(finished)
	if index < 0 {
		index = 0
	}
	if index >= len(table) {
		index = len(table) - 1
	}
	return table[index]
}

// IsMilestone 报告一个地宫古迹积分是否是官方奖励表里的档位。
func (c *Content) IsMilestone(point int64) bool {
	for _, milestone := range c.Task.Milestones {
		if milestone == point {
			return true
		}
	}
	return false
}
