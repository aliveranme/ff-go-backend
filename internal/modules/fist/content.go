package fist

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

// 内容层: 只读的拳脚/练功配置快照。
//
// 官方真源是客户端 Lua 表 (res/script/fistFoot/*.lua、skill/liangongParamsConf.lua、
// skill/maxMindUpgrade.lua)。本仓库不在运行时读 main-reverse, 构建期把需要的字段
// 固化成 assets/*.json 并用 go:embed 打进二进制:
//
//	assets/params.json        fistFootConst + liangongParamsConf 的关键参数
//	assets/branches.json      5 条分支各 500 级的阅历阈值 (level = 下标+1)
//	assets/tasks.json         146 条修行任务: 时长/解锁标记/锻境门槛/冷却/奖励
//	assets/techniques.json    50 条技巧: 分支/特性池/见解消耗/逐级感悟点消耗
//	assets/characters.json    220 个特性 id + 15 个特性池 (id/weight)
//	assets/progression.json   技巧回溯价格 (11 档) + 心神上限阶段 (51 级)
//
// 只保留服务端判定需要的列; 名称/描述/图标等客户端本地已有, 不再下发。
// 表缺失或形状不对时 New 直接失败, 不会用默认值假装成功。

//go:embed assets/*.json
var assetsFS embed.FS

const (
	defaultTalentPages = 10
	maxTalentPages     = 12
)

// branchTypes 是 5 个拳脚分支, 顺序与官方 branchInfo 一致。
var branchTypes = [...]string{"10010", "10020", "10030", "10040", "10050"}

type params struct {
	UnlockLevel        int64 `json:"unlockLevel"`
	SkillPageUL        int64 `json:"skillPageUL"`
	CharacterFrequency int64 `json:"characterFrequency"`
	BaseXinShenMax     int64 `json:"baseXinShenMax"`
	RecoverInterval    int64 `json:"recoverInterval"`
	RecoverValue       int64 `json:"recoverValue"`
}

type award struct {
	Type   int    `json:"type"`
	Branch string `json:"branch,omitempty"`
	Item   string `json:"item,omitempty"`
	Key    string `json:"key,omitempty"`
	Amount int64  `json:"amount"`
}

type taskConfig struct {
	ID        string  `json:"id"`
	Type      int     `json:"type"`
	Hours     int64   `json:"hours"`
	Sign      string  `json:"sign"`
	ConBranch string  `json:"conBranch"`
	ConLevel  int64   `json:"conLevel"`
	CDType    int64   `json:"cdType"`
	CDSeconds int64   `json:"cdSeconds"`
	Awards    []award `json:"awards"`
}

type techniqueConfig struct {
	Type     string  `json:"type"`
	Pool     string  `json:"pool"`
	Resource int64   `json:"resource"`
	Costs    []int64 `json:"costs"` // Costs[i] = 升到 i+1 级消耗的感悟点
}

type poolEntry struct {
	ID     string `json:"id"`
	Weight int64  `json:"weight"`
}

type charactersSnapshot struct {
	IDs   []string               `json:"ids"`
	Pools map[string][]poolEntry `json:"pools"`
}

type resetRow struct {
	Recall int64 `json:"recall"`
	Type   int64 `json:"type"`
	Count  int64 `json:"count"`
}

type mindRow struct {
	Stage   int64 `json:"stage"`
	MaxMind int64 `json:"maxMind"`
	Deplete int64 `json:"deplete"`
	Level   int64 `json:"level"`
}

type progressionSnapshot struct {
	Resets       []resetRow `json:"resets"`
	MindUpgrades []mindRow  `json:"mindUpgrades"`
}

// content 是加载并校验后的只读内容表。
type content struct {
	params        params
	branches      map[string][]int64 // 分支 → 按 level 升序的阅历阈值
	tasks         []taskConfig
	taskByID      map[string]taskConfig
	techniques    map[string]techniqueConfig
	characters    map[string]struct{}
	pools         map[string][]poolEntry
	resets        []resetRow
	resetByRecall map[int64]resetRow
	mind          []mindRow
	mindByStage   map[int64]mindRow
}

// loadContent 读取内嵌快照并做完整性校验。
func loadContent() (*content, error) {
	var p params
	if err := decodeAsset("assets/params.json", &p); err != nil {
		return nil, err
	}
	var branches map[string][]int64
	if err := decodeAsset("assets/branches.json", &branches); err != nil {
		return nil, err
	}
	var tasks []taskConfig
	if err := decodeAsset("assets/tasks.json", &tasks); err != nil {
		return nil, err
	}
	var techniques map[string]techniqueConfig
	if err := decodeAsset("assets/techniques.json", &techniques); err != nil {
		return nil, err
	}
	var chars charactersSnapshot
	if err := decodeAsset("assets/characters.json", &chars); err != nil {
		return nil, err
	}
	var progression progressionSnapshot
	if err := decodeAsset("assets/progression.json", &progression); err != nil {
		return nil, err
	}

	if p.SkillPageUL <= 0 {
		p.SkillPageUL = defaultTalentPages
	}
	if p.BaseXinShenMax <= 0 {
		return nil, fmt.Errorf("fist: params missing baseXinShenMax: %w", ErrConfig)
	}
	if p.RecoverInterval <= 0 || p.RecoverValue <= 0 {
		return nil, fmt.Errorf("fist: params missing xinshen recovery: %w", ErrConfig)
	}
	for _, branch := range branchTypes {
		if len(branches[branch]) == 0 {
			return nil, fmt.Errorf("fist: branch %s thresholds missing: %w", branch, ErrConfig)
		}
	}
	if len(tasks) == 0 || len(techniques) == 0 || len(chars.IDs) == 0 || len(progression.MindUpgrades) == 0 {
		return nil, fmt.Errorf("fist: empty content snapshot: %w", ErrConfig)
	}

	c := &content{
		params:        p,
		branches:      branches,
		tasks:         tasks,
		taskByID:      make(map[string]taskConfig, len(tasks)),
		techniques:    techniques,
		characters:    make(map[string]struct{}, len(chars.IDs)),
		pools:         chars.Pools,
		resets:        progression.Resets,
		resetByRecall: make(map[int64]resetRow, len(progression.Resets)),
		mind:          progression.MindUpgrades,
		mindByStage:   make(map[int64]mindRow, len(progression.MindUpgrades)),
	}
	for _, task := range tasks {
		c.taskByID[task.ID] = task
	}
	for _, id := range chars.IDs {
		c.characters[id] = struct{}{}
	}
	for _, row := range progression.Resets {
		c.resetByRecall[row.Recall] = row
	}
	for _, row := range progression.MindUpgrades {
		c.mindByStage[row.Stage] = row
	}
	sort.Slice(c.tasks, func(i, j int) bool {
		return lessTaskID(c.tasks[i].ID, c.tasks[j].ID)
	})
	return c, nil
}

func decodeAsset(name string, dst any) error {
	raw, err := assetsFS.ReadFile(name)
	if err != nil {
		return fmt.Errorf("fist: reading %s: %w", name, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("fist: decoding %s: %w", name, err)
	}
	return nil
}

func lessTaskID(a, b string) bool {
	ai, aErr := strconv.ParseInt(a, 10, 64)
	bi, bErr := strconv.ParseInt(b, 10, 64)
	if aErr == nil && bErr == nil {
		return ai < bi
	}
	return a < b
}

// task 按 id 查任务。
func (c *content) task(id string) (taskConfig, bool) {
	task, ok := c.taskByID[id]
	return task, ok
}

// technique 按 id 查技巧。
func (c *content) technique(id string) (techniqueConfig, bool) {
	tech, ok := c.techniques[id]
	return tech, ok
}

// maxLevel 返回技巧在表里的最高等级 (costs 的长度)。
func (t techniqueConfig) maxLevel() int64 { return int64(len(t.Costs)) }

// levelCost 返回升到 level 级需要的感悟点; 越界返回 0。
func (t techniqueConfig) levelCost(level int64) int64 {
	if level < 1 || level > int64(len(t.Costs)) {
		return 0
	}
	return t.Costs[level-1]
}

func (t techniqueConfig) validLevel(level int64) bool {
	return level >= 1 && level <= t.maxLevel()
}

// branchLevel 复刻 FistFootSystem:getBranchLv: exp >= 阈值 的最大等级。
func (c *content) branchLevel(branch string, exp int64) int64 {
	thresholds := c.branches[branch]
	level := int64(0)
	for i, need := range thresholds {
		if exp < need {
			break
		}
		level = int64(i + 1)
	}
	return level
}

// maxBranchExp 返回该分支最高等级的阈值。
func (c *content) maxBranchExp(branch string) int64 {
	thresholds := c.branches[branch]
	if len(thresholds) == 0 {
		return 0
	}
	return thresholds[len(thresholds)-1]
}

// characterValid 表示该特性在指定等级是否有定义。
// 快照里 220 个特性都定义了 1..10 级; 等级越界一律视为无效。
func (c *content) characterValid(id string, level int64) bool {
	if _, ok := c.characters[id]; !ok {
		return false
	}
	return level >= 1 && level <= 10
}

// pool 返回特性池条目; 未知池返回 nil。
func (c *content) pool(id string) []poolEntry { return c.pools[id] }

// resetCost 返回第 recall 次回溯的配置; 超出表范围时取最后一档。
func (c *content) resetCost(recall int64) (resetRow, bool) {
	if row, ok := c.resetByRecall[recall]; ok {
		return row, true
	}
	if len(c.resets) == 0 {
		return resetRow{}, false
	}
	best := c.resets[0]
	for _, row := range c.resets {
		if row.Recall > best.Recall {
			best = row
		}
	}
	return best, true
}

// mindStage 返回阶段的配置; 超出表范围时取最后一档。
func (c *content) mindStage(stage int64) (mindRow, bool) {
	if row, ok := c.mindByStage[stage]; ok {
		return row, true
	}
	if len(c.mind) == 0 {
		return mindRow{}, false
	}
	return c.mind[len(c.mind)-1], true
}

func (c *content) lastMindStage() int64 {
	if len(c.mind) == 0 {
		return 0
	}
	return c.mind[len(c.mind)-1].Stage
}

// xinShenMax 返回 xsLevel (已升级次数) 对应的心神上限。
func (c *content) xinShenMax(xsLevel int64) int64 {
	row, _ := c.mindStage(xsLevel + 1)
	return c.params.BaseXinShenMax + row.MaxMind
}

func (c *content) talentPages() int64 {
	pages := c.params.SkillPageUL
	if pages < defaultTalentPages {
		pages = defaultTalentPages
	}
	if pages > maxTalentPages {
		pages = maxTalentPages
	}
	return pages
}
