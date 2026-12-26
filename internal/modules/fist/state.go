package fist

import (
	"encoding/json"
	"fmt"
	"sort"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey 是拳脚/练功/心身状态在角色档里的字段名。
//
// 与 anniversary 的 _anniversaryLogin、mailbox 的 _mailboxClaims 同一取舍:
// 状态放角色档, 客户端上传存档会整体替换它。拳脚状态是服务端权威账
// (修行/回溯/心得页), 被旧存档覆盖时只能回到上传时的那份快照; doc.go 已记录。
const stateKey = "_fist"

type guajiState struct {
	TaskID      string `json:"taskId"`
	StartTime   int64  `json:"startTime"`
	SpeedUpTime int64  `json:"speedUpTime"`
}

type taskRecord struct {
	Finish   int64   `json:"finish"`
	Count    int64   `json:"count"`
	CDEnd    int64   `json:"cdEnd"`
	Finishes []int64 `json:"finishes,omitempty"`
}

// state 合并了 Python 的 fist_main_state 与 fist_liangong_state 两份账:
// 分支阅历/修行任务/标记来自前者, 技巧/特性/心得页/心身/笃志来自后者。
type state struct {
	Version int64 `json:"version"`

	Unlocked          bool                   `json:"unlocked"`
	StarterExpGranted bool                   `json:"starterExpGranted"`
	AccPoint          int64                  `json:"accpoint"`
	ReflectExp        int64                  `json:"reflectExp"`
	FeelPoint         int64                  `json:"feelPoint"`
	CharacterPoint    int64                  `json:"characterPoint"`
	BranchExp         map[string]int64       `json:"branchExp"`
	Guaji             *guajiState            `json:"guaji,omitempty"`
	Flags             []string               `json:"flags"`
	Tasks             map[string]*taskRecord `json:"tasks"`

	SlotMigrated bool                `json:"slotMigrated,omitempty"`
	TalentPage   int64               `json:"talentPage"`
	CurrPage     int64               `json:"currPageIndex"`
	TechLv       map[string]int64    `json:"techLv"`
	CharInUse    map[string][]string `json:"charInUse"`
	CharUnused   map[string][]string `json:"charUnused"`
	PageReset    map[string]int64    `json:"pageReset"`

	XsInit         bool  `json:"xsInit"`
	XsLevel        int64 `json:"xsLevel"`
	XsCurr         int64 `json:"xsCurr"`
	XsLast         int64 `json:"xsLast"`
	XsRecoverStart int64 `json:"xsRecoverStart"`

	TiliInit bool  `json:"tiliInit"`
	Tili     int64 `json:"tili"`
	TiliMax  int64 `json:"tiliMax"`

	JingInit  bool  `json:"jingInit"`
	JingSeen  int64 `json:"jingSeen"`
	JingSpent int64 `json:"jingSpent"`
}

func defaultState() state {
	return state{
		BranchExp:  make(map[string]int64, len(branchTypes)),
		Tasks:      map[string]*taskRecord{},
		TalentPage: defaultTalentPages,
		CurrPage:   1,
		TechLv:     map[string]int64{},
		CharInUse:  map[string][]string{},
		CharUnused: map[string][]string{},
		PageReset:  map[string]int64{},
		Flags:      []string{},
	}
}

// loadState 从角色档读出状态; 字段缺失时补默认值。
// JSON 损坏时报错而不是静默重置, 避免把权威账清空。
func loadState(role *roledata.Role) (state, error) {
	st := defaultState()
	raw := role.String(stateKey)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			return state{}, fmt.Errorf("fist: decoding role state: %w", err)
		}
	}
	st.normalize()
	return st, nil
}

// normalize 修正缺失的集合/越界页号, 保证后续代码不用到处判空。
func (st *state) normalize() {
	if st.BranchExp == nil {
		st.BranchExp = map[string]int64{}
	}
	for _, branch := range branchTypes {
		if _, ok := st.BranchExp[branch]; !ok {
			st.BranchExp[branch] = 0
		}
	}
	if st.Tasks == nil {
		st.Tasks = map[string]*taskRecord{}
	}
	if st.TechLv == nil {
		st.TechLv = map[string]int64{}
	}
	if st.CharInUse == nil {
		st.CharInUse = map[string][]string{}
	}
	if st.CharUnused == nil {
		st.CharUnused = map[string][]string{}
	}
	if st.PageReset == nil {
		st.PageReset = map[string]int64{}
	}
	if st.Flags == nil {
		st.Flags = []string{}
	}
	if st.TalentPage <= 0 {
		st.TalentPage = defaultTalentPages
	}
	if st.TalentPage > maxTalentPages {
		st.TalentPage = maxTalentPages
	}
	if st.CurrPage <= 0 {
		st.CurrPage = 1
	}
	if st.CurrPage > maxTalentPages {
		st.CurrPage = maxTalentPages
	}
	// 客户端每个技巧只有一个装备槽/一个未装备槽; 读档时归一, 兼容旧数据。
	for id, list := range st.CharInUse {
		if len(list) > 1 {
			st.CharInUse[id] = list[:1]
		}
	}
	for id, list := range st.CharUnused {
		if len(list) > 1 {
			list = list[len(list)-1:]
			st.CharUnused[id] = list
		}
	}
	// 一次性旧档迁移 (G3-45): 老存档里首次领悟的特性只写了未装备槽而装备槽为空，
	// 客户端会显示为未装备。迁移标记落盘后不再重复搬运（GM 写入的未装备槽
	// 不会被误搬）。
	if !st.SlotMigrated {
		for id, list := range st.CharUnused {
			if len(st.CharInUse[id]) == 0 && len(list) > 0 {
				st.CharInUse[id] = list[:1]
				delete(st.CharUnused, id)
			}
		}
		st.SlotMigrated = true
	}
	// 旧任务记录没有 finishes 时间戳时，用最后一次 finish 补齐（只用于 Fixed CD
	// 周期计数；Interval 仍以 cdEnd 为准）。
	for _, record := range st.Tasks {
		if record == nil {
			continue
		}
		if len(record.Finishes) == 0 && record.Finish > 0 {
			record.Finishes = []int64{record.Finish}
		}
		record.Finishes = trimFinishes(record.Finishes)
	}
}

func saveState(role *roledata.Role, st state) error {
	st.Version++
	raw, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("fist: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(raw))
	return nil
}

func (st *state) hasFlag(flag string) bool {
	for _, have := range st.Flags {
		if have == flag {
			return true
		}
	}
	return false
}

func (st *state) addFlags(flags []string) {
	for _, flag := range flags {
		if flag != "" && !st.hasFlag(flag) {
			st.Flags = append(st.Flags, flag)
		}
	}
}

func (st *state) deleteFlags(flags []string) {
	if len(flags) == 0 {
		return
	}
	remove := make(map[string]struct{}, len(flags))
	for _, flag := range flags {
		remove[flag] = struct{}{}
	}
	kept := st.Flags[:0]
	for _, flag := range st.Flags {
		if _, gone := remove[flag]; !gone {
			kept = append(kept, flag)
		}
	}
	st.Flags = kept
}

func (st *state) branchExp(branch string) int64 { return st.BranchExp[branch] }

// resetCount 是下一次回溯的全局序号 (1 起), 客户端拿它查 techniqueReset 价目。
func (st *state) resetCount() int64 {
	total := int64(0)
	for _, count := range st.PageReset {
		if count > 0 {
			total += count
		}
	}
	return 1 + total
}

// pageTechniques 返回某一页 (1 起) 实际拥有的技巧 id; 一页对应一个分支。
func pageTechniques(c *content, st *state, page int64) []string {
	if page <= 0 {
		return nil
	}
	branch := branchTypes[(page-1)%int64(len(branchTypes))]
	ids := make([]string, 0, len(st.TechLv))
	for id, lv := range st.TechLv {
		tech, ok := c.technique(id)
		if !ok || tech.Type != branch || lv <= 0 {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func clamp(value, low, high int64) int64 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
