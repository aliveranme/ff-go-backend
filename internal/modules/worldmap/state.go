package worldmap

import (
	"bytes"
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey is the role-document key this package owns. The map view itself is
// rendered from `_homeland` + Homeland.fq; only the official
// tbl_homeland_options row and the Redis map-list cache need new storage.
const stateKey = "_map"

// homeSwitch mirrors one tbl_homeland_options row (switchs 1 开启 / 2 关闭).
type homeSwitch struct {
	Switchs    string `json:"switchs"`
	CreateTime int64  `json:"create_time"`
	UpdateTime int64  `json:"update_time,omitempty"`
}

// mapListRow is one cached get_common_fuben row. The official server keeps
// these in the trader_store Redis hash `fzjh:homeland:mapList:<fbId>` keyed by
// dpId (Map::addMapListCache / getMapList); the role document is the only
// durable store available here, so the cache keeps the same shape.
type mapListRow struct {
	Mid       string `json:"mid"`
	UID       int64  `json:"uid"`
	Name      string `json:"name"`
	Desc      string `json:"desc"`
	EntryRoom string `json:"entryRoom"`
	DPRoomID  string `json:"dpRoomId"`
	DPID      string `json:"dpId"`
}

// state is the `_map` role-document object.
type state struct {
	HomeSwitch *homeSwitch                       `json:"home_switch,omitempty"`
	Surplus    map[string]int64                  `json:"surplus,omitempty"`
	MapList    map[string]map[string]*mapListRow `json:"map_list,omitempty"`

	raw     map[string]any
	present bool
}

func newState() *state {
	return &state{
		Surplus: map[string]int64{},
		MapList: map[string]map[string]*mapListRow{},
	}
}

// loadState decodes `_map`, preserving unknown keys so a future field is not
// dropped by an older build.
func loadState(role *roledata.Role) (*state, error) {
	st := newState()
	raw, ok := role.Doc[stateKey].(map[string]any)
	if !ok || raw == nil {
		return st, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var decoded struct {
		HomeSwitch *homeSwitch                       `json:"home_switch"`
		Surplus    map[string]int64                  `json:"surplus"`
		MapList    map[string]map[string]*mapListRow `json:"map_list"`
	}
	if err := decoder.Decode(&decoded); err != nil {
		return nil, fmt.Errorf("worldmap: decoding %s: %w", stateKey, err)
	}
	st.HomeSwitch = decoded.HomeSwitch
	st.Surplus = decoded.Surplus
	st.MapList = decoded.MapList
	st.raw = raw
	st.present = true
	st.normalize()
	return st, nil
}

func (s *state) normalize() {
	if s.Surplus == nil {
		s.Surplus = map[string]int64{}
	}
	if s.MapList == nil {
		s.MapList = map[string]map[string]*mapListRow{}
	}
	if s.HomeSwitch != nil && s.HomeSwitch.Switchs == "" {
		s.HomeSwitch.Switchs = "1"
	}
}

// empty reports whether the typed state has nothing worth persisting.
func (s *state) empty() bool {
	return s.HomeSwitch == nil && len(s.Surplus) == 0 && len(s.MapList) == 0
}

// saveState writes the typed fields back over the raw object, keeping unknown
// keys at the `_map` level. An empty state that was absent stays absent.
func saveState(role *roledata.Role, st *state) error {
	if st == nil {
		return nil
	}
	if st.empty() && !st.present {
		return nil
	}
	encoded, err := json.Marshal(map[string]any{
		"home_switch": st.HomeSwitch,
		"surplus":     st.Surplus,
		"map_list":    st.MapList,
	})
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var typed map[string]any
	if err := decoder.Decode(&typed); err != nil {
		return err
	}
	merged := map[string]any{}
	for key, value := range st.raw {
		merged[key] = value
	}
	for key, value := range typed {
		if value == nil {
			delete(merged, key)
			continue
		}
		merged[key] = value
	}
	role.Doc[stateKey] = merged
	return nil
}

// cacheMapRow stores one get_common_fuben row under its fbId/dpId.
func (s *state) cacheMapRow(fbID string, row *mapListRow) {
	if s.MapList == nil {
		s.MapList = map[string]map[string]*mapListRow{}
	}
	list := s.MapList[fbID]
	if list == nil {
		list = map[string]*mapListRow{}
		s.MapList[fbID] = list
	}
	// 单角色只有一处当前房屋：搬家后移除同 UID/Mid 在旧城/旧地块的登记。
	for otherFB, rows := range s.MapList {
		for dpID, cached := range rows {
			if cached == nil {
				continue
			}
			if cached.UID == row.UID && cached.Mid == row.Mid && (otherFB != fbID || dpID != row.DPID) {
				delete(rows, dpID)
			}
		}
	}
	list[row.DPID] = row
}

// findMapRow returns a cached row for one plot.
func (s *state) findMapRow(fbID, dpID string) *mapListRow {
	list := s.MapList[fbID]
	if list == nil {
		return nil
	}
	return list[dpID]
}
