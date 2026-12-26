package meridian

import (
	"encoding/json"
	"fmt"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// Document keys. The client owns "meridian" (talent attributes) and the
	// talent imprinting pages; hidden_* only holds state this module created.
	hiddenKey       = "_meridian"
	insightKey      = "_insight"
	clientMirrorKey = "hiddenMeridianData"

	// DefaultChartID is the chart a fresh character starts on. It matches the
	// client default (HiddenMeridianSystem:ctor).
	defaultChartID = "minditem1"

	// GuidancePerWeek / GuidanceSpeedUp mirror the Python server constants
	// (fz_api/meridian.py GUIDANCE_PER_WEEK / GUIDANCE_SPEEDUP): the client
	// tables do not configure them, the client default is 2.
	guidancePerWeek   = 2
	guidanceSpeedUp   = 3600
	xgsSeconds        = 3600
	speedUpSeconds    = 300
	residualItemID    = "ygpill"
	maxLogEntries     = 80
	maxFinishReplays  = 200
	insightReplayTTL  = 60 * time.Second
	fuseReplayTTL     = 10 * time.Second
	advanceReplayTTL  = 10 * time.Second
	startReplayTTL    = 60 * time.Second
	cancelReplayTTL   = 60 * time.Second
	defaultRealmLevel = 1
	maxRealmLevel     = 9
)

// slot is one timed event (冲穴 or 破境).
type slot struct {
	Active     bool   `json:"state"`
	ID         string `json:"id"`
	StartTime  int64  `json:"startTime"`
	FinishTime int64  `json:"finishTime"`
	Time       int64  `json:"time"`
}

// skillExp is the per-skill experience settled by practice.
type skillExp struct {
	Exp      int64 `json:"exp"`
	Last     int64 `json:"last"`
	LastTime int64 `json:"lastTime"`
}

// actionSlot is one practice session (修炼 or 练功).
type actionSlot struct {
	Active      bool           `json:"active"`
	Ver         int64          `json:"ver"`
	SkillID     string         `json:"skillId"`
	SkillName   string         `json:"skillName"`
	PrepareType any            `json:"skillPrepareType,omitempty"`
	XinShen     int64          `json:"xinshen"`
	StartTime   int64          `json:"startTime"`
	Duration    int64          `json:"duration"`
	SelectJing  int64          `json:"selectJing"`
	SelectLv    int64          `json:"selectLv"`
	SelectTiLi  int64          `json:"selectTiLi"`
	XinShenCost int64          `json:"xinShenCost"`
	UseXGS      int64          `json:"useXgsCount"`
	StartExp    int64          `json:"startExp"`
	LvLimit     int64          `json:"startLvLimit"`
	PlayerLv    int64          `json:"playerLv"`
	CodeVer     int64          `json:"codeVer"`
	RequestID   string         `json:"requestId"`
	Variates    map[string]any `json:"variates,omitempty"`
	Dummy       map[string]any `json:"dummy,omitempty"`
	Action      map[string]any `json:"action,omitempty"`
	Exp         int64          `json:"exp"`
}

// hiddenState is the persisted hidden-meridian domain state.
type hiddenState struct {
	Version       int64                     `json:"version"`
	ChartID       string                    `json:"chartId"`
	Activated     map[string][]string       `json:"activated"`
	Attached      map[string]string         `json:"attached"`
	Buffs         []string                  `json:"buffs"`
	BreakThrough  slot                      `json:"breakThrough"`
	Acupoint      slot                      `json:"acupoint"`
	YuQi          bool                      `json:"yuQi"`
	YuQiChart     string                    `json:"yuQiChart"`
	GuidanceCount int64                     `json:"guidanceCount"`
	GuidanceWeek  string                    `json:"guidanceWeek"`
	XGSUsed       int64                     `json:"xgsUsed"`
	Spent         map[string]int64          `json:"spent"`
	Skills        map[string]skillExp       `json:"skills"`
	Finished      map[string]map[string]any `json:"finishedRequests"`
	XiuLian       actionSlot                `json:"xiuLian"`
	LianGong      actionSlot                `json:"lianGong"`
	Log           []string                  `json:"log"`

	// ImprintMirror 是 m_meridianImprintings 的服务端镜像，放在 server-owned
	// 的 _meridian 字段里，客户端上传存档无法把镜像一起抹掉（G2-148）。
	ImprintMirror map[string]any `json:"imprintMirror,omitempty"`
	ImprintRev    int64          `json:"imprintRev,omitempty"`
}

// insightState is the persisted insight domain state.
type insightState struct {
	RealmLevel int64            `json:"realmLevel"`
	FusedCount int64            `json:"fusedCount"`
	WeekKey    string           `json:"weekKey"`
	Energy     int64            `json:"energy"`
	Active     []map[string]any `json:"activeInsights"`
	LastDone   map[string]any   `json:"lastComplete,omitempty"`
	LastFuse   map[string]any   `json:"lastFuse,omitempty"`
	LastAdv    map[string]any   `json:"lastAdvance,omitempty"`
	LastStart  map[string]any   `json:"lastStart,omitempty"`
	LastCancel map[string]any   `json:"lastCancel,omitempty"`
	Log        []map[string]any `json:"log"`
}

func newSlot() slot { return slot{} }

func newHiddenState() *hiddenState {
	return &hiddenState{
		ChartID:       defaultChartID,
		Activated:     map[string][]string{},
		Attached:      map[string]string{},
		Spent:         map[string]int64{},
		Skills:        map[string]skillExp{},
		Finished:      map[string]map[string]any{},
		GuidanceCount: guidancePerWeek,
	}
}

func newInsightState() *insightState {
	return &insightState{
		RealmLevel: defaultRealmLevel,
		Active:     []map[string]any{},
		Log:        []map[string]any{},
	}
}

// loadHidden decodes the hidden-meridian state, applies defaults and the
// weekly guidance reset, and seeds from the client mirror when the server
// state has never been written.
func loadHidden(content *Content, role *roledata.Role, now time.Time) *hiddenState {
	state := newHiddenState()
	if raw := role.String(hiddenKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), state)
	} else {
		state.seedFromMirror(content, role)
	}
	if state.ChartID == "" {
		state.ChartID = defaultChartID
	}
	if state.Activated == nil {
		state.Activated = map[string][]string{}
	}
	if state.Attached == nil {
		state.Attached = map[string]string{}
	}
	if state.Spent == nil {
		state.Spent = map[string]int64{}
	}
	if state.Skills == nil {
		state.Skills = map[string]skillExp{}
	}
	if state.Finished == nil {
		state.Finished = map[string]map[string]any{}
	}
	if state.Buffs == nil {
		state.Buffs = []string{}
	}
	if week := weekKey(now); state.GuidanceWeek != week {
		state.GuidanceWeek = week
		state.GuidanceCount = guidancePerWeek
	}
	return state
}

// seedFromMirror reads progress the client persisted in hiddenMeridianData.
func (s *hiddenState) seedFromMirror(content *Content, role *roledata.Role) {
	mirror, ok := role.Doc[clientMirrorKey].(map[string]any)
	if !ok {
		return
	}
	if version, ok := intOf(mirror["version"]); ok {
		s.Version = version
	}
	if chartID, ok := mirror["currHiddenMeridianChartId"].(string); ok && chartID != "" {
		s.ChartID = chartID
	}
	if breakState, ok := boolOf(mirror["breakThroughState"]); ok && breakState {
		s.BreakThrough = slot{Active: true, ID: s.ChartID, StartTime: 0}
		if finish, ok := intOf(mirror["breakThroughFinishTime"]); ok {
			s.BreakThrough.FinishTime = finish
		}
	}
	if acupointState, ok := boolOf(mirror["acupointActivateState"]); ok && acupointState {
		s.Acupoint = slot{Active: true}
		if id, ok := mirror["currAcupointId"].(string); ok {
			s.Acupoint.ID = id
		}
		if finish, ok := intOf(mirror["acupointActivateFinishTime"]); ok {
			s.Acupoint.FinishTime = finish
		}
	}
	if yuQi, ok := boolOf(mirror["yuQiState"]); ok {
		s.YuQi = yuQi
	}
	if acupoints, ok := mirror["acupointMap"].(map[string]any); ok {
		for id, entry := range acupoints {
			object, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if active, ok := boolOf(object["isActivated"]); ok && active {
				chartID, _ := content.ChartOf(id)
				if chartID == "" {
					chartID = s.ChartID
				}
				s.Activated[chartID] = appendUnique(s.Activated[chartID], id)
			}
			if buffID, ok := object["buffId"].(string); ok && buffID != "" {
				s.Attached[id] = buffID
			}
		}
	}
	if buffs, ok := mirror["buffMap"].(map[string]any); ok {
		for id := range buffs {
			if !containsString(s.Buffs, id) {
				s.Buffs = append(s.Buffs, id)
			}
		}
	}
}

// saveHidden persists the state and refreshes the client-shaped mirror.
func saveHidden(role *roledata.Role, state *hiddenState) error {
	if len(state.Log) > maxLogEntries {
		state.Log = state.Log[len(state.Log)-maxLogEntries:]
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("meridian: encoding hidden state: %w", err)
	}
	role.SetString(hiddenKey, string(raw))
	writeMirror(role, state)
	return nil
}

// writeMirror writes the client's own hiddenMeridianData object so a relog
// restores the same chart/progress without an extra round trip.
func writeMirror(role *roledata.Role, state *hiddenState) {
	acupoints := map[string]any{}
	for _, ids := range state.Activated {
		for _, id := range ids {
			acupoints[id] = map[string]any{"isActivated": true}
		}
	}
	for id, buffID := range state.Attached {
		entry, ok := acupoints[id].(map[string]any)
		if !ok {
			entry = map[string]any{"isActivated": false}
			acupoints[id] = entry
		}
		entry["buffId"] = buffID
	}
	buffs := map[string]any{}
	for _, id := range state.Buffs {
		buffs[id] = map[string]any{}
	}
	mirror, _ := role.Doc[clientMirrorKey].(map[string]any)
	updated := make(map[string]any, len(mirror)+13)
	for key, value := range mirror {
		updated[key] = value
	}
	for key, value := range map[string]any{
		"version":                    state.Version,
		"currHiddenMeridianChartId":  state.ChartID,
		"breakThroughState":          state.BreakThrough.Active,
		"breakThroughFinishTime":     state.BreakThrough.FinishTime,
		"currAcupointId":             state.Acupoint.ID,
		"acupointActivateState":      state.Acupoint.Active,
		"acupointActivateFinishTime": state.Acupoint.FinishTime,
		"yuQiState":                  state.YuQi,
		"buffMap":                    buffs,
		"acupointMap":                acupoints,
	} {
		updated[key] = value
	}
	if _, ok := updated["yuQiBuffAttrs"]; !ok {
		updated["yuQiBuffAttrs"] = map[string]any{}
	}
	if _, ok := updated["yuQiBuffActiveEffects"]; !ok {
		updated["yuQiBuffActiveEffects"] = map[string]any{}
	}
	if _, ok := updated["yuQiBuffIds"]; !ok {
		updated["yuQiBuffIds"] = map[string]any{}
	}
	role.Doc[clientMirrorKey] = updated
}

// loadInsight decodes the insight state and applies the weekly fuse reset.
func loadInsight(role *roledata.Role, now time.Time) *insightState {
	state := newInsightState()
	if raw := role.String(insightKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), state)
	}
	if state.RealmLevel <= 0 {
		state.RealmLevel = defaultRealmLevel
	}
	if state.Active == nil {
		state.Active = []map[string]any{}
	}
	if state.Log == nil {
		state.Log = []map[string]any{}
	}
	if week := weekKey(now); state.WeekKey != week {
		state.WeekKey = week
		state.FusedCount = 0
	}
	return state
}

func saveInsight(role *roledata.Role, state *insightState) error {
	if len(state.Log) > maxFinishReplays {
		state.Log = state.Log[len(state.Log)-maxFinishReplays:]
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("meridian: encoding insight state: %w", err)
	}
	role.SetString(insightKey, string(raw))
	return nil
}

// weekKey is the game week used by weekly limits: local time, Monday 05:00
// boundary (fz_api/gametime.py game_week). ISO week numbering is used instead
// of strftime %W so the first days of January and last days of December do not
// collapse into neighbouring weeks.
func weekKey(now time.Time) string {
	shifted := now.In(time.Local).Add(-5 * time.Hour)
	year, week := shifted.ISOWeek()
	return fmt.Sprintf("%04d%02d", year, week)
}

func bumpVersion(state *hiddenState) int64 {
	state.Version++
	return state.Version
}

func (s *hiddenState) mark(now time.Time, who, detail string) {
	s.Log = append(s.Log, fmt.Sprintf("%d %s %s", now.Unix(), who, detail))
}

func intOf(value any) (int64, bool) { return numberToInt64(value) }

func boolOf(value any) (bool, bool) {
	flag, ok := value.(bool)
	return flag, ok
}

func appendUnique(list []string, value string) []string {
	if containsString(list, value) {
		return list
	}
	return append(list, value)
}

func containsString(list []string, value string) bool {
	for _, entry := range list {
		if entry == value {
			return true
		}
	}
	return false
}
