package mapshop

import (
	"bytes"
	"encoding/json"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

const (
	// stateKey is the role-document field this package owns. Everything the
	// module needs to survive a restart lives here and is written by the same
	// roledata.Update that moves items/currencies, so one request is atomic.
	stateKey = "_mapshop"

	// socialKey is owned by the social module. get_seventh_reward reads the
	// prayer records from it because the official Wish service stores those in
	// tbl_wish_record; this package never writes that field.
	socialKey = "_social"
)

// landState is the 新春家园礼品 bookkeeping of Homeland\Affair::addGift.
type landState struct {
	GiftDay     string `json:"gift_day,omitempty"`
	GiftType    int64  `json:"gift_type,omitempty"`
	GiftTotal   int64  `json:"gift_total"`
	TreasureBw2 int64  `json:"treasure_bw2"` // hometreasure:homebw2
}

// boatState mirrors Discoupon equinox counters and DuanwuBoard play days.
type boatState struct {
	Day         string           `json:"day,omitempty"`
	Counts      map[string]int64 `json:"counts,omitempty"` // paid attempts per type
	PlayDays    int64            `json:"play_days"`
	LastPlayDay string           `json:"last_play_day,omitempty"`
}

// examRecord is one (type, week) row of tbl_exam_record. The official table is
// keyed by (userid, wid, type) and upserted on every upload.
type examRecord struct {
	Week       string `json:"week"`
	Point      int64  `json:"point"`
	RightCount int64  `json:"right_count"`
	Time       int64  `json:"time"`
	SkillExp   int64  `json:"skill_exp"`
	Cheat      int64  `json:"cheat"`
	Flag       *int64 `json:"flag"` // NULL until ExamReward writes a ranking row.
	Rank       *int64 `json:"rank"` // NULL until ExamReward writes a ranking row.
	// Guanzhi 是殿试授予的官职代码：1 翰林 / 2 庶吉士 / 3 知县（ExamReward::getGuanzhiNum）。
	Guanzhi int64 `json:"guanzhi,omitempty"`
}

// examState keeps the active record per exam level (0 乡试, 1 省试, 2 殿试).
type examState struct {
	Records map[string]*examRecord `json:"records,omitempty"`
}

// dreamState is the list returned by DreamShop::getDreamAllSkills.
type dreamState struct {
	Skills []string `json:"skills,omitempty"`
}

// seventhState mirrors the open_mark half of the official wish hash.
type seventhState struct {
	OpenMark string `json:"open_mark,omitempty"`
}

// configState holds Options/Redis counters used by setMeridianYbao.
//
// Counts is persistent for JingMaiChongZhu/YinYangHuHuang (Options::onDuplicateIncr)
// and daily for FishingGame/RiverLamp/LadderLantern/weekhztc (Redis expires at
// 23:59:59).
type configState struct {
	Day    string           `json:"day,omitempty"`
	Counts map[string]int64 `json:"counts,omitempty"`
}

// dailyState is DailyPointBoard's per-user daily counters.
type dailyState struct {
	Day           string `json:"day,omitempty"`
	FzMax         int64  `json:"fz_max"`
	QuestionTimes int64  `json:"question_times"`
	QuestionPoint int64  `json:"question_point"`
}

// fubenState is Group::$fuben_refresh_key (five resets per day, first free).
type fubenState struct {
	Day string `json:"day,omitempty"`
	N   int64  `json:"n"`
}

// roomRecord is one row inserted by MapController::extensionRoom. The official
// controller persists tbl_map_room/tbl_map_room links; this server keeps the
// payload in the role document because no map-room table exists in this build.
type roomRecord struct {
	FjID   string         `json:"fj_id"`
	Attr   map[string]any `json:"attr,omitempty"`
	Upload [][]string     `json:"upload,omitempty"`
	At     int64          `json:"at"`
}

type state struct {
	Land    landState               `json:"land"`
	Boat    boatState               `json:"boat"`
	Exam    examState               `json:"exam"`
	Dream   dreamState              `json:"dream"`
	Seventh seventhState            `json:"seventh"`
	Config  configState             `json:"config"`
	Daily   dailyState              `json:"daily"`
	Fuben   fubenState              `json:"fuben"`
	Rooms   map[string][]roomRecord `json:"rooms,omitempty"`
}

func newState() *state {
	return &state{
		Boat:   boatState{Counts: map[string]int64{}},
		Exam:   examState{Records: map[string]*examRecord{}},
		Config: configState{Counts: map[string]int64{}},
		Rooms:  map[string][]roomRecord{},
	}
}

// loadState decodes this package's role-document field. A missing field is an
// empty state. A corrupt field is reported instead of being overwritten.
func loadState(role *roledata.Role) (*state, error) {
	st := newState()
	raw := role.String(stateKey)
	if raw == "" {
		return st, nil
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(st); err != nil {
		return nil, fmt.Errorf("mapshop: decoding role state: %w", err)
	}
	st.normalize()
	return st, nil
}

func saveState(role *roledata.Role, st *state) error {
	st.normalize()
	encoded, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("mapshop: encoding role state: %w", err)
	}
	role.SetString(stateKey, string(encoded))
	return nil
}

func (s *state) normalize() {
	if s.Boat.Counts == nil {
		s.Boat.Counts = map[string]int64{}
	}
	if s.Exam.Records == nil {
		s.Exam.Records = map[string]*examRecord{}
	}
	if s.Config.Counts == nil {
		s.Config.Counts = map[string]int64{}
	}
	if s.Rooms == nil {
		s.Rooms = map[string][]roomRecord{}
	}
	if s.Dream.Skills == nil {
		s.Dream.Skills = []string{}
	}
}

func (s *state) boat(day string) *boatState {
	if s.Boat.Day != day {
		s.Boat.Day = day
		s.Boat.Counts = map[string]int64{}
	}
	return &s.Boat
}

func (s *state) config(day string) *configState {
	if s.Config.Day != day {
		s.Config.Day = day
		// Meridian/YinYang counters are lifetime; only the Redis-backed daily
		// actions reset. Keep a whitelist instead of clearing every counter.
		for key := range s.Config.Counts {
			switch key {
			case "FishingGame", "RiverLamp", "LadderLantern",
				"2020weekhztc1", "2020weekhztc2", "2020weekhztc3", "2020weekhztc4":
				delete(s.Config.Counts, key)
			}
		}
	}
	return &s.Config
}

func (s *state) daily(day string) *dailyState {
	if s.Daily.Day != day {
		s.Daily = dailyState{Day: day}
	}
	return &s.Daily
}

func (s *state) fuben(day string) *fubenState {
	if s.Fuben.Day != day {
		s.Fuben = fubenState{Day: day}
	}
	return &s.Fuben
}

// socialWish is the subset of social's wishRecord this package reads.
type socialWish struct {
	WishType  string `json:"wish_type"`
	Value     int64  `json:"value"`
	TotalWish int64  `json:"total_wish"`
}

// socialWishes reads _social.wishes from the role document. The field is owned
// by the social module; decoding mirrors its state shape.
func socialWishes(role *roledata.Role) []socialWish {
	raw, ok := role.Doc[socialKey]
	if !ok || raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var doc struct {
		Wishes []socialWish `json:"wishes"`
	}
	if err := json.Unmarshal(encoded, &doc); err != nil {
		return nil
	}
	return doc.Wishes
}
