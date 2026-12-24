package shenbing

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("shenbing")

// 武器类型号与客户端 `ShenBingLayer.lua:775-778`、`DaZao.lua:591-594`
// 以及 `ShenBingDesc.lua:114-120` 的 facade 顺序一致。
var (
	weaponTypes = map[int64]string{
		1: "剑", 2: "刀", 3: "棍", 4: "鞭", 5: "双持", 6: "乐器", 7: "暗器",
	}
	weaponTypeIDs = map[string]int64{
		"剑": 1, "刀": 2, "棍": 3, "鞭": 4, "双持": 5, "乐器": 6, "暗器": 7,
	}
	// 第一批神兵的锻造基础材料：镔铁 + 长剑/长刀/长棍/长鞭
	// (`ShenBingDuanZao.lua:858-876` transBaseList)。
	baseWeaponTypes = map[int64]string{1: "长剑", 2: "长刀", 3: "长棍", 4: "长鞭"}
)

const defaultNameColor = "CYN"

// Takeoff 是 weaponTakeOffDesc.lua 的一行：拔剑/回鞘描述。
type Takeoff struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	DesID string `json:"desid"`
	Take  string `json:"take"`
	Wear  string `json:"wear"`
}

// FurnaceBase 是 itemOfFurnaceInfo.lua 中镔铁锻造的初始属性。
type FurnaceBase struct {
	Weapon          string `json:"weapon"`
	Damage          int64  `json:"damage"`
	Hardness        int64  `json:"hardness"`
	Toughness       int64  `json:"toughness"`
	Weight          int64  `json:"weight"`
	Characteristics int64  `json:"characteristics"`
	Desc            string `json:"desc"`
	Color           string `json:"color"`
}

type furnaceContent struct {
	Base         []FurnaceBase     `json:"base"`
	DescByWeapon map[string]string `json:"descByWeapon"`
}

// DescRange 是 weaponDesc.lua 里 "下界;上界" + 措辞的一行。
type DescRange struct {
	Down int64  `json:"down"`
	Up   int64  `json:"up"`
	Desc string `json:"dsc"`
}

// DescSet 是某兵器类型的重量/硬度/坚韧度区间表。
type DescSet struct {
	Weight []DescRange `json:"weight"`
	Yindu  []DescRange `json:"yindu"`
	Rendu  []DescRange `json:"rendu"`
}

// Cost 是突破配置里的一条 [[id, num]]。
type Cost struct {
	ID  string
	Num int64
}

// SkillBreak 是 skillBreakThrough.lua["武学突破"] 的一行。
type SkillBreak struct {
	ID       string
	Class    int64
	BLevel   int64
	Resource []Cost
	Reitem   []Cost
}

// ZhaoBreak 是 zhaoBreakThrough.lua["技能突破"] 的一行。
type ZhaoBreak struct {
	ID              string
	Skill           int64
	ActiveSkillType int64
	BLevel          int64
	Reitem          []Cost
}

// Content 是神兵域全部内嵌配置快照（全部来自官方客户端资源表）。
type Content struct {
	Takeoff        []Takeoff
	Furnace        furnaceContent
	Appearance     map[string][]string
	Specials       map[string]string
	WeaponDesc     map[string]DescSet
	CuilianItems   map[string]struct{}
	MaskWords      []string
	SkillBreak     map[string]SkillBreak
	ZhaoBreak      map[string]ZhaoBreak
	BreakItemNames map[string]string
	ZhaoTypes      map[string]int64
	furnaceByBase  map[string]FurnaceBase
	appearanceIDs  []string
}

type rawSkillBreak struct {
	ID       string  `json:"id"`
	Class    int64   `json:"class"`
	BLevel   int64   `json:"blevel"`
	Resource [][]any `json:"resource"`
	Reitem   [][]any `json:"reitem"`
}

type rawZhaoBreak struct {
	ID              string  `json:"id"`
	Skill           int64   `json:"skill"`
	ActiveSkillType int64   `json:"activeSkillType"`
	BLevel          int64   `json:"blevel"`
	Reitem          [][]any `json:"reitem"`
}

func loadContent() (*Content, error) {
	c := &Content{}
	if err := readAsset("assets/takeoff.json", &c.Takeoff); err != nil {
		return nil, err
	}
	if len(c.Takeoff) == 0 {
		return nil, fmt.Errorf("shenbing: takeoff table is empty: %w", ErrConfig)
	}
	var furnace furnaceContent
	if err := readAsset("assets/furnace.json", &furnace); err != nil {
		return nil, err
	}
	c.Furnace = furnace
	c.furnaceByBase = make(map[string]FurnaceBase, len(furnace.Base))
	for _, row := range furnace.Base {
		c.furnaceByBase[row.Weapon] = row
	}
	if err := readAsset("assets/appearance.json", &c.Appearance); err != nil {
		return nil, err
	}
	c.appearanceIDs = make([]string, 0, len(c.Appearance))
	for id := range c.Appearance {
		c.appearanceIDs = append(c.appearanceIDs, id)
	}
	if err := readAsset("assets/specials.json", &c.Specials); err != nil {
		return nil, err
	}
	if err := readAsset("assets/weapon_desc.json", &c.WeaponDesc); err != nil {
		return nil, err
	}
	var cuilian []string
	if err := readAsset("assets/cuilian.json", &cuilian); err != nil {
		return nil, err
	}
	c.CuilianItems = make(map[string]struct{}, len(cuilian))
	for _, id := range cuilian {
		c.CuilianItems[id] = struct{}{}
	}
	if err := readAsset("assets/mask_words.json", &c.MaskWords); err != nil {
		return nil, err
	}
	if len(c.MaskWords) == 0 {
		return nil, fmt.Errorf("shenbing: mask word table is empty: %w", ErrConfig)
	}
	var skill map[string]rawSkillBreak
	if err := readAsset("assets/skill_break.json", &skill); err != nil {
		return nil, err
	}
	c.SkillBreak = make(map[string]SkillBreak, len(skill))
	for key, row := range skill {
		c.SkillBreak[key] = SkillBreak{
			ID: row.ID, Class: row.Class, BLevel: row.BLevel,
			Resource: decodeCosts(row.Resource), Reitem: decodeCosts(row.Reitem),
		}
	}
	if len(c.SkillBreak) == 0 {
		return nil, fmt.Errorf("shenbing: martial breakthrough table is empty: %w", ErrConfig)
	}
	var zhao map[string]rawZhaoBreak
	if err := readAsset("assets/zhao_break.json", &zhao); err != nil {
		return nil, err
	}
	c.ZhaoBreak = make(map[string]ZhaoBreak, len(zhao))
	for key, row := range zhao {
		c.ZhaoBreak[key] = ZhaoBreak{
			ID: row.ID, Skill: row.Skill, ActiveSkillType: row.ActiveSkillType,
			BLevel: row.BLevel, Reitem: decodeCosts(row.Reitem),
		}
	}
	if err := readAsset("assets/break_items.json", &c.BreakItemNames); err != nil {
		return nil, err
	}
	if err := readAsset("assets/zhao_types.json", &c.ZhaoTypes); err != nil {
		return nil, err
	}
	if err := mergeZhaoTypeExtensions(c.ZhaoTypes); err != nil {
		return nil, err
	}
	return c, nil
}

func readAsset(name string, dst any) error {
	raw, err := assetsFS.ReadFile(name)
	if err != nil {
		return fmt.Errorf("shenbing: reading %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("shenbing: decoding %s: %w", name, err)
	}
	return nil
}

func decodeCosts(rows [][]any) []Cost {
	out := make([]Cost, 0, len(rows))
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		id, ok := row[0].(string)
		if !ok || strings.TrimSpace(id) == "" {
			continue
		}
		num, ok := asInt64(row[1])
		if !ok || num <= 0 {
			continue
		}
		out = append(out, Cost{ID: id, Num: num})
	}
	return out
}

// baseFor 返回某武器类型对应的锻造基础值。
func (c *Content) baseFor(weaponType int64) (FurnaceBase, bool) {
	name, ok := baseWeaponTypes[weaponType]
	if !ok {
		return FurnaceBase{}, false
	}
	row, ok := c.furnaceByBase[name]
	return row, ok
}

// descForWeapon 用 bType 补 typeDesc（`ShenBingRepair.lua:535-543`）。
func (c *Content) descForWeapon(bType string) string {
	if bType = strings.TrimSpace(bType); bType == "" {
		return ""
	}
	if desc, ok := c.Furnace.DescByWeapon[bType]; ok {
		return desc
	}
	return ""
}

// randomTakeoff 从同兵器类型里随机取一条拔剑/回鞘描述
// （`ShenBingDuanZao:getequipDescAndGetOffDesc`，`ShenBingDuanZao.lua:325-340`）。
func (c *Content) randomTakeoff(weaponType string) (Takeoff, bool) {
	rows := make([]Takeoff, 0, 8)
	for _, row := range c.Takeoff {
		if row.Type == weaponType {
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return Takeoff{}, false
	}
	return rows[rand.IntN(len(rows))], true
}

func (c *Content) randomLookID() string {
	if len(c.appearanceIDs) == 0 {
		return ""
	}
	return c.appearanceIDs[rand.IntN(len(c.appearanceIDs))]
}

// facade 对应 `ShenBingDesc:getWeaponFacade`：facade[lookId][type]。
func (c *Content) facade(lookID, weaponType string) string {
	if lookID == "" {
		return ""
	}
	values, ok := c.Appearance[lookID]
	if !ok {
		return ""
	}
	idx, ok := weaponTypeIDs[weaponType]
	if !ok || idx < 1 || int(idx) > len(values) {
		return ""
	}
	return values[idx-1]
}

// describe 是 `ShenBingDesc:getShenBingDesc`（`ShenBingDesc.lua:324-399`）的移植：
// typeDesc + 外观 + 重量 + 硬度 + 坚韧 + 特效1..3，`，` 连、`。` 收尾。
func (c *Content) describe(weapon map[string]any) string {
	typeDesc := stringValue(weapon["typeDesc"])
	if val, ok := asInt64(weapon["wanhaodu"]); ok && val == 0 {
		if typeDesc == "" {
			return "如今它已经损坏。"
		}
		return typeDesc + "，如今它已经损坏。"
	}
	weaponType := stringValue(weapon["type"])
	parts := make([]string, 0, 6)
	if typeDesc != "" {
		parts = append(parts, typeDesc)
	}
	if look := c.facade(stringValue(weapon["weaponLookId"]), weaponType); look != "" && look != "暂无描述" {
		parts = append(parts, look)
	}
	for _, field := range []struct {
		key   string
		field string
	}{{"weight", "weight"}, {"yindu", "yindu"}, {"rendu", "rendu"}} {
		if desc := c.descOf(field.key, weapon[field.field], weaponType); desc != "" {
			parts = append(parts, desc)
		}
	}
	for i := 1; i <= 3; i++ {
		if text := c.Specials[stringValue(weapon[fmt.Sprintf("effct%d", i)])]; text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "，") + "。"
}

// descOf 对应 `ShenBingDesc:getDesc`：`up >= v and down < v` 的那一条措辞。
func (c *Content) descOf(key string, value any, weaponType string) string {
	set, ok := c.WeaponDesc[weaponType]
	if !ok {
		return ""
	}
	var rows []DescRange
	switch key {
	case "weight":
		rows = set.Weight
	case "yindu":
		rows = set.Yindu
	case "rendu":
		rows = set.Rendu
	default:
		return ""
	}
	number, ok := asFloat64(value)
	if !ok {
		return ""
	}
	for _, row := range rows {
		if float64(row.Up) >= number && float64(row.Down) < number {
			return row.Desc
		}
	}
	return ""
}

// blockedWord 等价于官方 `Name::isForbid`：串里含任一屏蔽词即命中。
func (c *Content) blockedWord(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	for _, word := range c.MaskWords {
		if word != "" && strings.Contains(text, word) {
			return word
		}
	}
	return ""
}

// zhaoType 返回招式名对应的 activeSkillType；配置里没有时返回 false
// （调用方按"未知招式不校验"处理，与 Python 参考一致）。
func (c *Content) zhaoType(name string) (int64, bool) {
	value, ok := c.ZhaoTypes[strings.TrimSpace(name)]
	return value, ok
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	}
	return ""
}

func asInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return n, true
		}
		if f, err := typed.Float64(); err == nil {
			return int64(f), true
		}
	case float64:
		return int64(typed), true
	case float32:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return int64(f), true
		}
	}
	return 0, false
}

func asFloat64(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		f, err := typed.Float64()
		return f, err == nil
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(text, 64)
		return f, err == nil
	}
	return 0, false
}
