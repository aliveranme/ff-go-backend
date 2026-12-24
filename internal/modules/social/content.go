package social

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

// assets 内嵌社交模块使用的内容配置。
var assets = modules.ModuleFS("social")

// SectLevel 是 sectLevel.lua 的一档师门等级 (繁荣度门槛)。
type SectLevel struct {
	Level      int64 `json:"level"`
	Prosperity int64 `json:"prosperity"`
}

// BuildLevel 是 sectBuildInfo.lua 里某种建筑的一个等级档。
type BuildLevel struct {
	Level       int64    `json:"level"`
	MaxExp      int64    `json:"maxExp"`
	Cescalation int64    `json:"cescalation"`
	Sgbpoint    int64    `json:"sgbpoint"`
	DonateIDs   []string `json:"donateIds"`
	EffectIDs   []string `json:"effectIds"`
}

// Building 是 sectBuildInfo.lua 的 17 种师门建筑之一, 等级按 Level 升序。
type Building struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Levels []BuildLevel `json:"levels"`
}

// Donation 是 sectBuildDonate.lua 的一个捐献档位。
type Donation struct {
	ID          string   `json:"id"`
	Conditions  [][2]any `json:"conditions"`
	UpResources int64    `json:"upResources"`
	Renown      int64    `json:"renown"`
	Donate      int64    `json:"donate"`
	TitleText   string   `json:"titleText"`
	DonateText  string   `json:"donateText"`
}

// Task 是 tasks.lua 的一条师门日常。
type Task struct {
	ID     string   `json:"id"`
	Type   int64    `json:"type"`
	Name   string   `json:"name"`
	Hours  int64    `json:"hours"`
	Awards [][2]any `json:"awards"`
	Sign   []string `json:"sign"`
	Unlock [][2]any `json:"unlock"`
}

// Title 是 shengwangtouxian.lua 里由服务器解锁的头衔 (rank == 0)。
type Title struct {
	Title     string `json:"title"`
	Family    string `json:"family"`
	Shengwang int64  `json:"shengwang"`
}

// NPC 是 bfrw.lua["npc生成表"] 的一条候选同门。
type NPC struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Sex  string `json:"sex"`
	Lv   int64  `json:"lv"`
}

// prayItem 是 CVModel.lua:78-117 的祈福物品 (qixiqifu1..36) 的默认 value/type/tape。
type prayItem struct {
	Value int64
	Type  string
	Tape  string
}

// prayTypeNames 是 12 个祈福属性的客户端键 (CVModel.prayData 的 type 字段)。
var prayTypeNames = []string{
	"caiyuanguangjin", "wugongyoucheng", "huarongyuemao", "jinglichongpei",
	"juexuezhaoshi", "shangdenghaojiu", "shenbingliqi", "meishijiayao",
	"xuefuwuche", "shimenxingwang", "jianghumeiyu", "jingmaiyoucheng",
}

// Content 是社交/师门域的只读内容快照。
type Content struct {
	// familyCN2ID 是门派中文名 → 门派 id (family.lua["familys"])。
	familyCN2ID   map[string]string
	titles        []Title
	gifts         map[string]struct{}
	levels        []SectLevel
	buildings     map[string]*Building
	buildingIDs   []string
	donations     map[string]*Donation
	effects       map[string]int64
	donationOrder []string
	tasks         map[string]*Task
	taskIDs       []string
	npcs          []NPC
	pray          map[string]prayItem
}

// loadContent 解析内嵌快照; 失败是构建缺陷, 由 New 直接 panic。
func loadContent() (*Content, error) {
	c := &Content{
		familyCN2ID: map[string]string{},
		gifts:       map[string]struct{}{},
		buildings:   map[string]*Building{},
		donations:   map[string]*Donation{},
		effects:     map[string]int64{},
		tasks:       map[string]*Task{},
		pray:        map[string]prayItem{},
	}

	var families struct {
		Families map[string]string `json:"families"`
	}
	if err := readAsset("families.json", &families); err != nil {
		return nil, err
	}
	for name, id := range families.Families {
		c.familyCN2ID[name] = id
	}

	var titles struct {
		Titles []Title `json:"titles"`
	}
	if err := readAsset("titles.json", &titles); err != nil {
		return nil, err
	}
	c.titles = titles.Titles

	var gifts struct {
		Gifts []string `json:"gifts"`
	}
	if err := readAsset("gifts.json", &gifts); err != nil {
		return nil, err
	}
	for _, id := range gifts.Gifts {
		c.gifts[id] = struct{}{}
	}

	var levels struct {
		Levels []SectLevel `json:"levels"`
	}
	if err := readAsset("sect_levels.json", &levels); err != nil {
		return nil, err
	}
	c.levels = levels.Levels
	sort.Slice(c.levels, func(i, j int) bool { return c.levels[i].Level < c.levels[j].Level })

	var buildings struct {
		Buildings []*Building `json:"buildings"`
	}
	if err := readAsset("sect_buildings.json", &buildings); err != nil {
		return nil, err
	}
	for _, b := range buildings.Buildings {
		if b == nil || b.ID == "" {
			continue
		}
		sort.Slice(b.Levels, func(i, j int) bool { return b.Levels[i].Level < b.Levels[j].Level })
		c.buildings[b.ID] = b
		c.buildingIDs = append(c.buildingIDs, b.ID)
	}
	sort.Strings(c.buildingIDs)

	var donations struct {
		Donations []*Donation `json:"donations"`
	}
	if err := readAsset("sect_donations.json", &donations); err != nil {
		return nil, err
	}
	for _, d := range donations.Donations {
		if d == nil || d.ID == "" {
			continue
		}
		c.donations[d.ID] = d
		c.donationOrder = append(c.donationOrder, d.ID)
	}
	sort.Strings(c.donationOrder)

	// 七夕祈福物品: 1..12 值 5 (qixiqiyuan1), 13..24 值 10, 25..36 值 20。
	for index, name := range prayTypeNames {
		c.pray[fmt.Sprintf("qixiqifu%d", index+1)] = prayItem{Value: 5, Type: name, Tape: "qixiqiyuan1"}
		c.pray[fmt.Sprintf("qixiqifu%d", index+13)] = prayItem{Value: 10, Type: name, Tape: "qixiqiyuan2"}
		c.pray[fmt.Sprintf("qixiqifu%d", index+25)] = prayItem{Value: 20, Type: name, Tape: "qixiqiyuan3"}
	}

	var effects struct {
		Effects map[string]int64 `json:"effects"`
	}
	if err := readAsset("sect_effects.json", &effects); err != nil {
		return nil, err
	}
	c.effects = effects.Effects

	var tasks struct {
		Tasks []*Task `json:"tasks"`
	}
	if err := readAsset("sect_tasks.json", &tasks); err != nil {
		return nil, err
	}
	for _, t := range tasks.Tasks {
		if t == nil || t.ID == "" {
			continue
		}
		c.tasks[t.ID] = t
		c.taskIDs = append(c.taskIDs, t.ID)
	}
	sort.Strings(c.taskIDs)

	var npcs struct {
		NPCs []NPC `json:"npcs"`
	}
	if err := readAsset("npcs.json", &npcs); err != nil {
		return nil, err
	}
	c.npcs = npcs.NPCs

	if len(c.buildings) == 0 || len(c.tasks) == 0 || len(c.donations) == 0 {
		return nil, fmt.Errorf("social: content snapshot is empty (buildings=%d tasks=%d donations=%d)",
			len(c.buildings), len(c.tasks), len(c.donations))
	}
	return c, nil
}

func readAsset(name string, dst any) error {
	raw, err := assets.ReadFile("assets/" + name)
	if err != nil {
		return fmt.Errorf("social: reading embedded %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("social: decoding embedded %s: %w", name, err)
	}
	return nil
}

// familyKey 归一化门派输入: 中文名走 family.lua 的映射, 其余小写比对 (同 Python sect_key)。
func (c *Content) familyKey(menpai string) string {
	text := strings.TrimSpace(menpai)
	if text == "" {
		return ""
	}
	if id, ok := c.familyCN2ID[text]; ok {
		return id
	}
	return strings.ToLower(text)
}

// titlesFor 复刻 FamilyPrestige:rankCondition: 只有 rank == 0 的头衔由服务器按声望/门派下发。
func (c *Content) titlesFor(prestige int64, menpai string) []string {
	key := c.familyKey(menpai)
	out := make([]string, 0, len(c.titles))
	for _, t := range c.titles {
		if t.Title == "" {
			continue
		}
		if t.Shengwang != 0 && prestige < t.Shengwang {
			continue
		}
		if family := c.familyKey(t.Family); key != "" && family != "" && family != key {
			continue
		}
		if !containsString(out, t.Title) {
			out = append(out, t.Title)
		}
	}
	return out
}

// giftKnown 报告 gift 是否是 fgTemplate 里客户端允许赠送的礼物。
func (c *Content) giftKnown(gift string) bool {
	_, ok := c.gifts[gift]
	return ok
}

// prayItem 返回祈福物品的客户端权威值。
func (c *Content) prayItem(id string) (prayItem, bool) {
	item, ok := c.pray[id]
	return item, ok
}

// donationIDs 返回全部捐献档位 id (升序)。
func (c *Content) donationIDs() []string { return c.donationOrder }

// building 返回某建筑的等级档。
func (c *Content) building(id string) (*Building, bool) {
	b, ok := c.buildings[id]
	return b, ok
}

// donation 返回某捐献档位。
func (c *Content) donation(id string) (*Donation, bool) {
	d, ok := c.donations[id]
	return d, ok
}

// task 返回某条师门日常。
func (c *Content) task(id string) (*Task, bool) {
	t, ok := c.tasks[id]
	return t, ok
}

// levelByExp 照抄 TeacherBuildSystem:getBuildByExp: 取 exp >= maxupresources 的最高等级。
func levelByExp(levels []BuildLevel, exp int64) int64 {
	level := int64(0)
	for _, entry := range levels {
		if exp >= entry.MaxExp {
			level = entry.Level
		}
	}
	return level
}

// entryByLevel 返回指定名位等级的建筑档。
func entryByLevel(levels []BuildLevel, level int64) (BuildLevel, bool) {
	for _, entry := range levels {
		if entry.Level == level {
			return entry, true
		}
	}
	return BuildLevel{}, false
}

// nextNeedExp 照抄 getBuildUpgradeNeedExp: 下一级的 maxupresources; 满级时 ok=false。
func nextNeedExp(levels []BuildLevel, exp int64) (int64, bool) {
	current := levelByExp(levels, exp)
	for _, entry := range levels {
		if entry.Level == current+1 {
			return entry.MaxExp, true
		}
	}
	return 0, false
}

// taskUpperLimit 复刻 teacher_build._task_limit: 勤务阁等建筑的 taskul 效果给出日常次数上限。
func (c *Content) taskUpperLimit(levels map[string]int64) int64 {
	taskul := int64(0)
	for buildID, buildLevel := range levels {
		build, ok := c.buildings[buildID]
		if !ok {
			continue
		}
		for _, entry := range build.Levels {
			if entry.Level > buildLevel {
				break
			}
			for _, effectID := range entry.EffectIDs {
				if value, ok := c.effects[effectID]; ok && value > taskul {
					taskul = value
				}
			}
		}
	}
	if taskul > 0 {
		taskul--
	} else {
		taskul = 0
	}
	return 4 + taskul
}

// sectLevelFor 返回 gbpoint 繁荣度对应的师门等级 (sectLevel.lua 门槛)。
func (c *Content) sectLevelFor(gbpoint int64) int64 {
	level := int64(0)
	for _, entry := range c.levels {
		if gbpoint >= entry.Prosperity {
			level = entry.Level
		}
	}
	return level
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
