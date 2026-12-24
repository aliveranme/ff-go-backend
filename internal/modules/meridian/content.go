package meridian

import (
	"encoding/json"
	"fmt"
	"strconv"

	modules "aliveranme.io/ff-go-backend/internal/modules"
)

var assetsFS = modules.ModuleFS("meridian")

// Cost is one {"currency": id, "amount": n} entry from a table resource list.
type Cost struct {
	ID     string
	Amount int64
}

// UnmarshalJSON accepts the table shape ["dmartial", 19].
func (c *Cost) UnmarshalJSON(data []byte) error {
	var pair []any
	if err := json.Unmarshal(data, &pair); err != nil {
		return fmt.Errorf("meridian: decoding cost pair %s: %w", data, err)
	}
	if len(pair) < 2 {
		return fmt.Errorf("meridian: cost pair needs two elements: %s", data)
	}
	id, ok := pair[0].(string)
	if !ok || id == "" {
		return fmt.Errorf("meridian: cost pair id is not a string: %s", data)
	}
	amount, ok := numberToInt64(pair[1])
	if !ok {
		return fmt.Errorf("meridian: cost pair amount is not a number: %s", data)
	}
	c.ID = id
	c.Amount = amount
	return nil
}

// Groove is one socket of a meridian chart, in activation order.
type Groove struct {
	ID  string     `json:"id"`
	Pre [][]string `json:"pre"`
}

// Chart is one 玄脉图 row (MeridianMapConfig.lua["玄脉图"]).
type Chart struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Class    int      `json:"class"`
	Time     int64    `json:"time"`
	Resource []Cost   `json:"resource"`
	Grooves  []Groove `json:"grooves"`
}

// Acupoint is one 窍关 row (AcupointConfig.lua["玄脉图"]).
type Acupoint struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     int    `json:"type"`
	Class    int    `json:"class"`
	Time     int64  `json:"time"`
	Resource []Cost `json:"resource"`
}

// Link is one 玄络 row (MeridianLinkConfig.lua["玄络"]).
type Link struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     int    `json:"type"`
	Class    int    `json:"class"`
	Resource []Cost `json:"resource"`
}

// Level is one 领悟境界 row (activeZhaoMeditateLevel.lua["data"]).
type Level struct {
	Level      int      `json:"level"`
	NeedTotal  int      `json:"needTotal"`
	NeedSkills [][4]int `json:"needSkills"`
	Cost       []Cost   `json:"cost"`
	CanyeProf  int64    `json:"canyeProf"`
	PowerProf  int64    `json:"powerProf"`
	CanyePower int64    `json:"canyePower"`
	WeeklyCap  int64    `json:"weeklyLimit"`
}

// Canye is one 残页 row: energy, proficiency and time bases.
type Canye struct {
	Energy       int64 `json:"e"`
	Proficiency  int64 `json:"p"`
	CostTimeBase int64 `json:"t"`
}

// Content is the immutable table snapshot the domain reads.
type Content struct {
	charts       map[string]Chart
	chartByClass map[int]Chart
	acupoints    map[string]Acupoint
	links        map[string]Link
	levels       map[int]Level
	canye        map[string]Canye
	zhaos        map[string]struct{}
	skillTypes   map[string]string
	skillNames   map[string]string
	// powerToProficiencyBase / powerCostTimeBase (activeZhaoMeditateConst.lua).
	powerProficiency int64
	powerCostTime    int64
	// acupointChart maps an acupoint id to the chart that contains it.
	acupointChart map[string]string
}

type meridianFile struct {
	Charts    []Chart    `json:"charts"`
	Acupoints []Acupoint `json:"acupoints"`
	Links     []Link     `json:"links"`
}

type insightFile struct {
	Levels     []Level           `json:"levels"`
	Canye      map[string]Canye  `json:"canye"`
	Const      map[string]int64  `json:"const"`
	Skills     map[string]string `json:"skills"`
	SkillNames map[string]string `json:"skillNames"`
	ZhaoIDs    []string          `json:"zhao"`
}

// loadContent reads the embedded snapshots.
func loadContent() (*Content, error) {
	rawMeridian, err := assetsFS.ReadFile("assets/meridian.json")
	if err != nil {
		return nil, fmt.Errorf("meridian: reading embedded meridian table: %w", err)
	}
	var meridianTable meridianFile
	if err := json.Unmarshal(rawMeridian, &meridianTable); err != nil {
		return nil, fmt.Errorf("meridian: decoding embedded meridian table: %w", err)
	}

	rawInsight, err := assetsFS.ReadFile("assets/insight.json")
	if err != nil {
		return nil, fmt.Errorf("meridian: reading embedded insight table: %w", err)
	}
	var insightTable insightFile
	if err := json.Unmarshal(rawInsight, &insightTable); err != nil {
		return nil, fmt.Errorf("meridian: decoding embedded insight table: %w", err)
	}

	content := &Content{
		charts:        make(map[string]Chart, len(meridianTable.Charts)),
		chartByClass:  make(map[int]Chart, len(meridianTable.Charts)),
		acupoints:     make(map[string]Acupoint, len(meridianTable.Acupoints)),
		links:         make(map[string]Link, len(meridianTable.Links)),
		levels:        make(map[int]Level, len(insightTable.Levels)),
		canye:         insightTable.Canye,
		zhaos:         make(map[string]struct{}, len(insightTable.ZhaoIDs)),
		skillTypes:    insightTable.Skills,
		skillNames:    insightTable.SkillNames,
		acupointChart: make(map[string]string),
	}
	for _, chart := range meridianTable.Charts {
		chart.Grooves = append([]Groove(nil), chart.Grooves...)
		content.charts[chart.ID] = chart
		content.chartByClass[chart.Class] = chart
	}
	for _, acupoint := range meridianTable.Acupoints {
		content.acupoints[acupoint.ID] = acupoint
	}
	for _, link := range meridianTable.Links {
		content.links[link.ID] = link
	}
	for _, chart := range meridianTable.Charts {
		for _, groove := range chart.Grooves {
			if _, exists := content.acupointChart[groove.ID]; !exists {
				content.acupointChart[groove.ID] = chart.ID
			}
		}
	}
	for _, level := range insightTable.Levels {
		content.levels[level.Level] = level
	}
	for _, zhao := range insightTable.ZhaoIDs {
		content.zhaos[zhao] = struct{}{}
	}
	content.powerProficiency = insightTable.Const["powerToProficiencyBase"]
	content.powerCostTime = insightTable.Const["powerCostTimeBase"]

	if len(content.charts) == 0 || len(content.acupoints) == 0 || len(content.links) == 0 ||
		len(content.levels) == 0 || len(content.canye) == 0 {
		return nil, fmt.Errorf("meridian: embedded content is incomplete: charts=%d acupoints=%d links=%d levels=%d canye=%d",
			len(content.charts), len(content.acupoints), len(content.links), len(content.levels), len(content.canye))
	}
	return content, nil
}

// Chart returns a chart by id.
func (c *Content) Chart(id string) (Chart, bool) {
	chart, ok := c.charts[id]
	return chart, ok
}

// ChartByClass returns the chart with the given class (1..17).
func (c *Content) ChartByClass(class int) (Chart, bool) {
	chart, ok := c.chartByClass[class]
	return chart, ok
}

// Acupoint returns an acupoint by id.
func (c *Content) Acupoint(id string) (Acupoint, bool) {
	acupoint, ok := c.acupoints[id]
	return acupoint, ok
}

// Link returns a meridian link by id.
func (c *Content) Link(id string) (Link, bool) {
	link, ok := c.links[id]
	return link, ok
}

// Level returns an insight realm row.
func (c *Content) Level(realm int) (Level, bool) {
	level, ok := c.levels[realm]
	return level, ok
}

// Canye returns a residual-page row.
func (c *Content) Canye(id string) (Canye, bool) {
	row, ok := c.canye[id]
	return row, ok
}

// HasZhao reports whether zhaoID is a 主动招式 the client can meditate on.
// The snapshot derives the set from activeZhaoMeditateCanye.lua (every page id
// is "<zhaoId>canye"); all 657 entries were verified to exist in activeZhao.lua.
func (c *Content) HasZhao(zhaoID string) bool {
	_, ok := c.zhaos[zhaoID]
	return ok
}

// SkillType returns the wxclassify of a skill (拳脚/兵器/内功/轻功…), or "".
func (c *Content) SkillType(skillID string) string { return c.skillTypes[skillID] }

// SkillName returns the display name of a skill, falling back to its id.
func (c *Content) SkillName(skillID string) string {
	if name := c.skillNames[skillID]; name != "" {
		return name
	}
	if skillID == "" {
		return "武学"
	}
	return skillID
}

// ChartOf returns the chart that owns acupointID.
func (c *Content) ChartOf(acupointID string) (string, bool) {
	chart, ok := c.acupointChart[acupointID]
	return chart, ok
}

// GrooveOf returns the groove row for acupointID inside chartID.
func (c *Content) GrooveOf(chartID, acupointID string) (Groove, bool) {
	chart, ok := c.charts[chartID]
	if !ok {
		return Groove{}, false
	}
	for _, groove := range chart.Grooves {
		if groove.ID == acupointID {
			return groove, true
		}
	}
	return Groove{}, false
}

// numberToFloat converts decoded JSON numbers to float64.
func numberToFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		f, err := typed.Float64()
		return f, err == nil
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case string:
		f, err := strconv.ParseFloat(typed, 64)
		return f, err == nil
	default:
		return 0, false
	}
}

// numberToInt64 converts decoded JSON numbers to int64.
func numberToInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case json.Number:
		n, err := typed.Int64()
		if err == nil {
			return n, true
		}
		f, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		return int64(f), true
	case float64:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case string:
		n, err := strconv.ParseInt(typed, 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}
