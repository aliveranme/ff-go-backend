package homeland

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// stateKey is the single role-document key this package owns. Everything else
// in the role document (including other modules' keys) is left untouched.
const stateKey = "_homeland"

// furniture is one placed furniture instance persisted in the role document.
type furniture struct {
	FID     string         `json:"fid"`
	JJID    string         `json:"jjId"`
	FjID    string         `json:"fjId"`
	IType   int64          `json:"itype"`
	Extra   map[string]any `json:"extra"`
	Paid    bool           `json:"paid"`
	Builtin bool           `json:"builtin,omitempty"`
}

type roomState struct {
	RoomType       string            `json:"roomType,omitempty"`
	RoomID         string            `json:"roomid,omitempty"`
	RoomName       string            `json:"roomname,omitempty"`
	RoomDSC        string            `json:"roomdsc,omitempty"`
	Desc           string            `json:"desc,omitempty"`
	DSC            string            `json:"dsc,omitempty"`
	FurnitureLimit int64             `json:"furniturelimit,omitempty"`
	IsDeleted      string            `json:"isdeleted,omitempty"`
	Attrs          map[string]any    `json:"attrs,omitempty"`
	Ext            int64             `json:"ext,omitempty"`
	Link           map[string]string `json:"link,omitempty"`
}

// affair is one 房屋事务 row.
type affair struct {
	ID          int64          `json:"id"`
	AffairID    int64          `json:"affair_id"`
	BizType     int64          `json:"biz_type"`
	FromID      string         `json:"from_id"`
	AffairVal   map[string]any `json:"affair_val"`
	ObjID       string         `json:"objId"`
	UserID      string         `json:"userid,omitempty"`
	IsRead      int64          `json:"is_read"`
	IsHandle    int64          `json:"is_handle"`
	IsLocal     int64          `json:"is_local"`
	State       int64          `json:"state,omitempty"`
	CreateTime  string         `json:"create_time"`
	ExpiredTime string         `json:"expired_time,omitempty"`
	ProcessType int64          `json:"process_type,omitempty"`
}

// ask is a buy request (求购) tracked separately from the affair mirror.
type ask struct {
	DPID       string `json:"dpId"`
	Number     int64  `json:"number"`
	Unit       string `json:"unit"`
	Aid        int64  `json:"aid"`
	FromID     string `json:"from_id"`
	FromName   string `json:"from_name"`
	Location   string `json:"location"`
	Owner      string `json:"owner"`
	CreateTime int64  `json:"create_time"`
	Deadline   int64  `json:"deadline"`
	State      int64  `json:"state"`
	Settled    bool   `json:"settled"`
}

// bid is one land auction record keyed "<userid>|<dpId>".
type bid struct {
	DPID        string `json:"dpId"`
	UID         string `json:"uid"`
	TopUID      string `json:"top_uid"`
	NpcID       string `json:"npcId,omitempty"`
	Price       int64  `json:"price"`
	HighPrice   int64  `json:"high_price"`
	HighName    string `json:"high_name"`
	BidState    int64  `json:"bid_state"`
	Deadline    int64  `json:"deadline"`
	ReturnPoint int64  `json:"return_point"`
	SurplusTime int64  `json:"surplusTime,omitempty"`
	Claimed     bool   `json:"claimed"`
	ClaimTime   int64  `json:"claim_time,omitempty"`
	DSC         string `json:"dsc"`

	AuctionStart int64 `json:"auction_start,omitzero"`
}

type onLand struct {
	DPID     string `json:"dpId"`
	Location string `json:"location"`
	MovedAt  int64  `json:"moved_at"`
	Mid      string `json:"mid"`
}

type storageItem struct {
	WebID      string         `json:"web_id"`
	ItemID     string         `json:"itemId"`
	Total      int64          `json:"total"`
	UpdateTime int64          `json:"update_time"`
	Info       map[string]any `json:"info,omitempty"`
}

type taxState struct {
	LastPay  int64 `json:"last_pay"`
	Deadline int64 `json:"deadline,omitempty"`
}

type dailyUse struct {
	Chat float64 `json:"chat"`
	Give int64   `json:"give"`
	Bw   int64   `json:"bw"`
	Zhao int64   `json:"zhao"`
}

type candidateList struct {
	JobType string           `json:"jobType"`
	Mid     string           `json:"mid"`
	At      int64            `json:"at"`
	Day     string           `json:"day"`
	Paid    int64            `json:"paid"`
	Cands   []map[string]any `json:"cands"`
}

type guaikeDaily struct {
	Day   int64 `json:"day"`
	Count int64 `json:"count"`
	Menke int64 `json:"menke"`
}

// houseStore is the per-day 房契商店 cache of HomeHouseStoreBase: the offers
// generated for each shop npc, the refresh generation, and the last yuanbao
// refresh cost (reset at local midnight like the official Redis expiry).
type houseStore struct {
	Day   string              `json:"day"`
	Gen   int64               `json:"gen"`
	Cost  int64               `json:"cost"`
	Lists map[string][]string `json:"lists"`
}

func newHouseStore() *houseStore {
	return &houseStore{Lists: map[string][]string{}}
}

func (h *houseStore) normalize() {
	if h.Lists == nil {
		h.Lists = map[string][]string{}
	}
}

// homeState is the per-home bookkeeping.
type homeState struct {
	FQID                string                `json:"fq_id,omitempty"`
	Furniture           []furniture           `json:"furniture"`
	Rooms               map[string]*roomState `json:"rooms"`
	Affairs             []*affair             `json:"affairs"`
	Special             []string              `json:"special"`
	IsChangeName        string                `json:"is_change_name,omitempty"`
	MapExtra            map[string]any        `json:"map_extra"`
	Asks                map[string]*ask       `json:"asks"`
	Paid                map[string]int64      `json:"paid"`
	FurnPaid            map[string]bool       `json:"furn_paid"`
	FurnBuiltin         map[string]bool       `json:"furn_builtin"`
	BuiltinRemoved      map[string]int64      `json:"builtin_removed"`
	BuiltinRemovedItems map[string]int64      `json:"builtin_removed_items,omitempty"`
	PrUpdate            map[string]string     `json:"pr_update"`
}

// state is all homestead state that lives in the role document.
type state struct {
	Ver          int64                           `json:"ver"`
	Homes        map[string]*homeState           `json:"homes"`
	Bids         map[string]*bid                 `json:"bids"`
	Events       []map[string]any                `json:"events"`
	OnLand       *onLand                         `json:"on_land"`
	Owned        []string                        `json:"owned"`
	Storage      map[string][]storageItem        `json:"storage"`
	StorageSeq   int64                           `json:"storage_seq"`
	Tax          map[string]*taxState            `json:"tax"`
	Lands        map[string]map[string]any       `json:"lands"`
	Items        map[string]int64                `json:"items"`
	Lists        map[string]*candidateList       `json:"lists"`
	Employees    []map[string]any                `json:"employees"`
	Daily        map[string]map[string]*dailyUse `json:"daily"`
	MenkeOpenDay string                          `json:"menke_open_day,omitempty"`
	GuanjiaLimit int64                           `json:"guanjia_limit,omitempty"`
	Guaike       *guaikeDaily                    `json:"guaikeDaily,omitempty"`
	Store        *houseStore                     `json:"store"`
	HomeNames    []string                        `json:"home_names"`
	Address      map[string]int64                `json:"address_next"`
	MidSeq       int64                           `json:"mid_seq"`
	ConsumedMids map[string]string               `json:"consumed_mids,omitempty"`
	MapList      map[string][]map[string]any     `json:"map_list"`
	Log          []string                        `json:"log"`
	Replays      map[string]replayEntry          `json:"replays,omitempty"`

	ClosedAuctions map[string]closedAuction `json:"closed_auctions,omitempty"`

	raw map[string]any
}

func newState() *state {
	return &state{
		Ver:          1,
		Homes:        map[string]*homeState{},
		Bids:         map[string]*bid{},
		Events:       []map[string]any{},
		Owned:        []string{},
		Storage:      map[string][]storageItem{},
		Tax:          map[string]*taxState{},
		Lands:        map[string]map[string]any{},
		Items:        map[string]int64{},
		Lists:        map[string]*candidateList{},
		Employees:    []map[string]any{},
		Daily:        map[string]map[string]*dailyUse{},
		Store:        newHouseStore(),
		HomeNames:    []string{},
		Address:      map[string]int64{},
		ConsumedMids: map[string]string{},
		MapList:      map[string][]map[string]any{},
		Log:          []string{},
		Replays:      map[string]replayEntry{},

		ClosedAuctions: map[string]closedAuction{},
	}
}

func newHome() *homeState {
	return &homeState{
		Furniture:           []furniture{},
		Rooms:               map[string]*roomState{},
		Affairs:             []*affair{},
		Special:             []string{},
		MapExtra:            map[string]any{},
		Asks:                map[string]*ask{},
		Paid:                map[string]int64{},
		FurnPaid:            map[string]bool{},
		FurnBuiltin:         map[string]bool{},
		BuiltinRemoved:      map[string]int64{},
		BuiltinRemovedItems: map[string]int64{},
		PrUpdate:            map[string]string{},
	}
}

// loadState decodes the homestead state from the role document, preserving
// unknown keys so a future field is not dropped by this package.
func loadState(role *roledata.Role) (*state, error) {
	st := newState()
	raw, _ := role.Doc[stateKey].(map[string]any)
	if raw == nil {
		return st, nil
	}
	st.raw = raw
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("homeland: encoding state: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	if err := decoder.Decode(st); err != nil {
		return nil, fmt.Errorf("homeland: decoding state: %w", err)
	}
	st.normalize()
	st.rebindBidOwner(role.UserID)
	return st, nil
}

func (s *state) normalize() {
	if s.Homes == nil {
		s.Homes = map[string]*homeState{}
	}
	if s.Bids == nil {
		s.Bids = map[string]*bid{}
	}
	if s.ClosedAuctions == nil {
		s.ClosedAuctions = map[string]closedAuction{}
	}
	if s.Events == nil {
		s.Events = []map[string]any{}
	}
	if s.Owned == nil {
		s.Owned = []string{}
	}
	if s.Storage == nil {
		s.Storage = map[string][]storageItem{}
	}
	if s.Tax == nil {
		s.Tax = map[string]*taxState{}
	}
	if s.Lands == nil {
		s.Lands = map[string]map[string]any{}
	}
	if s.Items == nil {
		s.Items = map[string]int64{}
	}
	if s.Lists == nil {
		s.Lists = map[string]*candidateList{}
	}
	if s.Daily == nil {
		s.Daily = map[string]map[string]*dailyUse{}
	}
	if s.Store == nil {
		s.Store = newHouseStore()
	}
	s.Store.normalize()
	if s.HomeNames == nil {
		s.HomeNames = []string{}
	}
	if s.Address == nil {
		s.Address = map[string]int64{}
	}
	if s.ConsumedMids == nil {
		s.ConsumedMids = map[string]string{}
	}
	if s.MapList == nil {
		s.MapList = map[string][]map[string]any{}
	}
	if s.Replays == nil {
		s.Replays = map[string]replayEntry{}
	}
	if s.Ver <= 0 {
		s.Ver = 1
	}
	for mid, home := range s.Homes {
		if home == nil {
			home = newHome()
			s.Homes[mid] = home
		}
		home.normalize()
	}
	for key, list := range s.Lists {
		if list == nil {
			delete(s.Lists, key)
			continue
		}
		if list.Cands == nil {
			list.Cands = []map[string]any{}
		}
	}
}

func (h *homeState) normalize() {
	if h.Furniture == nil {
		h.Furniture = []furniture{}
	}
	if h.Rooms == nil {
		h.Rooms = map[string]*roomState{}
	}
	if h.Affairs == nil {
		h.Affairs = []*affair{}
	}
	if h.Special == nil {
		h.Special = []string{}
	}
	if h.MapExtra == nil {
		h.MapExtra = map[string]any{}
	}
	if h.Asks == nil {
		h.Asks = map[string]*ask{}
	}
	if h.Paid == nil {
		h.Paid = map[string]int64{}
	}
	if h.FurnPaid == nil {
		h.FurnPaid = map[string]bool{}
	}
	if h.FurnBuiltin == nil {
		h.FurnBuiltin = map[string]bool{}
	}
	if h.BuiltinRemoved == nil {
		h.BuiltinRemoved = map[string]int64{}
	}
	if h.BuiltinRemovedItems == nil {
		h.BuiltinRemovedItems = map[string]int64{}
	}
	if h.PrUpdate == nil {
		h.PrUpdate = map[string]string{}
	}
	for rid, room := range h.Rooms {
		if room == nil {
			room = &roomState{}
			h.Rooms[rid] = room
		}
		if room.Attrs == nil {
			room.Attrs = map[string]any{}
		}
	}
}

// saveState writes the typed state back over the raw object, merging known
// keys and keeping unknown ones at the state, home and room levels.
func saveState(role *roledata.Role, st *state) error {
	encoded, err := json.Marshal(st)
	if err != nil {
		return fmt.Errorf("homeland: encoding state: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var typed map[string]any
	if err := decoder.Decode(&typed); err != nil {
		return fmt.Errorf("homeland: decoding state: %w", err)
	}

	raw := st.raw
	if raw == nil {
		raw = map[string]any{}
	}
	for key, value := range typed {
		if key == "homes" {
			continue
		}
		raw[key] = value
	}

	typedHomes, _ := typed["homes"].(map[string]any)
	rawHomes, _ := raw["homes"].(map[string]any)
	// Rebuild homes from the typed map. Keys deleted by migration/consumption
	// must not survive in raw["homes"], otherwise the next load decodes the
	// branch again and resurrects deleted furniture/affairs.
	nextHomes := make(map[string]any, len(typedHomes))
	for mid, value := range typedHomes {
		homeMap, _ := value.(map[string]any)
		if homeMap == nil {
			continue
		}
		existing, _ := rawHomes[mid].(map[string]any)
		if existing == nil {
			existing = map[string]any{}
		}
		mergeHome(existing, homeMap)
		nextHomes[mid] = existing
	}
	raw["homes"] = nextHomes
	role.Doc[stateKey] = raw
	st.raw = raw
	return nil
}

func mergeHome(dst, src map[string]any) {
	srcRooms, hasRooms := src["rooms"].(map[string]any)
	for key, value := range src {
		if key == "rooms" {
			continue
		}
		dst[key] = value
	}
	if !hasRooms {
		return
	}
	rooms, _ := dst["rooms"].(map[string]any)
	if len(srcRooms) == 0 {
		rooms = map[string]any{}
	} else if rooms == nil {
		rooms = map[string]any{}
	}
	for rid, value := range srcRooms {
		srcRoom, _ := value.(map[string]any)
		if srcRoom == nil {
			continue
		}
		existing, _ := rooms[rid].(map[string]any)
		if existing == nil {
			existing = map[string]any{}
		}
		for key, field := range srcRoom {
			existing[key] = field
		}
		rooms[rid] = existing
	}
	dst["rooms"] = rooms
}

func (s *state) home(mid string) *homeState {
	if s.Homes == nil {
		s.Homes = map[string]*homeState{}
	}
	key := strings.TrimSpace(mid)
	if key == "" {
		key = "0"
	}
	home := s.Homes[key]
	if home == nil {
		home = newHome()
		s.Homes[key] = home
	}
	home.normalize()
	return home
}

func (s *state) bumpVer() int64 {
	s.Ver++
	if s.Ver <= 0 {
		s.Ver = 1
	}
	return s.Ver
}

func (h *homeState) nextAffairID() int64 {
	var maxID int64
	for _, row := range h.Affairs {
		if row != nil && row.ID > maxID {
			maxID = row.ID
		}
	}
	return maxID + 1
}

func (h *homeState) findFurniture(fid string) *furniture {
	for i := range h.Furniture {
		if h.Furniture[i].FID == fid {
			return &h.Furniture[i]
		}
	}
	return nil
}

func (h *homeState) removeFurniture(fid string) {
	out := h.Furniture[:0]
	for _, row := range h.Furniture {
		if row.FID != fid {
			out = append(out, row)
		}
	}
	h.Furniture = out
	delete(h.FurnPaid, fid)
	delete(h.FurnBuiltin, fid)
}

func (h *homeState) nextFID() string {
	used := map[string]struct{}{}
	for _, row := range h.Furniture {
		used[row.FID] = struct{}{}
	}
	for fid := range h.FurnPaid {
		used[fid] = struct{}{}
	}
	for fid := range h.FurnBuiltin {
		used[fid] = struct{}{}
	}
	for n := 1; ; n++ {
		fid := strconv.Itoa(n)
		if _, ok := used[fid]; !ok {
			return fid
		}
	}
}

func (h *homeState) room(roomID string) *roomState {
	if h.Rooms == nil {
		h.Rooms = map[string]*roomState{}
	}
	room := h.Rooms[roomID]
	if room == nil {
		room = &roomState{Attrs: map[string]any{}}
		h.Rooms[roomID] = room
	}
	if room.Attrs == nil {
		room.Attrs = map[string]any{}
	}
	return room
}

func (h *homeState) deleted(roomID string) bool {
	room := h.Rooms[roomID]
	return room != nil && strings.EqualFold(room.IsDeleted, "Y")
}

// findEmployeeIn mirrors Person::getPersonByObjId(rwId, mid): when mid is
// given, only an employee of that home may match. Legacy records without a
// stored mid remain reachable.
func (s *state) findEmployeeIn(mid, rw string) map[string]any {
	mid = strings.TrimSpace(mid)
	rw = strings.TrimSpace(rw)
	if rw == "" {
		return nil
	}
	for _, employee := range s.Employees {
		if mid != "" {
			if employeeMid := empString(employee, "mid"); employeeMid != "" && employeeMid != mid {
				continue
			}
		}
		if empString(employee, "rwId") == rw || empString(employee, "objId") == rw {
			return employee
		}
	}
	return nil
}

// findEmployee matches only the official identity columns rwId/objId.
func (s *state) findEmployee(rw string) map[string]any {
	rw = strings.TrimSpace(rw)
	if rw == "" {
		return nil
	}
	for _, emp := range s.Employees {
		if empString(emp, "rwId") == rw {
			return emp
		}
	}
	for _, emp := range s.Employees {
		if empString(emp, "objId") == rw {
			return emp
		}
	}
	return nil
}

func (s *state) nextEmployeeIndex() int64 {
	var maxIndex int64 = 1000
	for _, emp := range s.Employees {
		parts := strings.Split(empString(emp, "rwId"), "_")
		if len(parts) < 2 {
			continue
		}
		if n, err := strconv.ParseInt(parts[1], 10, 64); err == nil && n > maxIndex {
			maxIndex = n
		}
	}
	return maxIndex + 1
}

func (s *state) employeesForMid(mid string) []map[string]any {
	want := strings.TrimSpace(mid)
	out := make([]map[string]any, 0, len(s.Employees))
	// 官方按 mid 精确过滤；"0" 不再当通配符，避免跨副本读取/扣费。
	if want == "0" {
		return out
	}
	for _, emp := range s.Employees {
		em := empString(emp, "mid")
		if want != "" && em != "" && em != want {
			continue
		}
		out = append(out, emp)
	}
	return out
}

// loyaltyLimitFor 返回员工的忠诚度上限。官方 checkTotalLoyal 对管家读
// Options homeland_limit_<rwId>（雇佣/扩建时写 room_num*80），未设置时默认
// 4000；其它职业固定 4000。
func (st *state) loyaltyLimitFor(employee map[string]any) int64 {
	if empString(employee, "jobType") == "guanjia001" && st.GuanjiaLimit > 0 {
		return st.GuanjiaLimit
	}
	return zhongChengMax
}

func empString(emp map[string]any, keys ...string) string {
	for _, key := range keys {
		if text := valueString(emp[key]); text != "" {
			return text
		}
	}
	return ""
}

func empInt(emp map[string]any, key string) int64 {
	n, _ := toInt64(emp[key])
	return n
}

// valueString renders scalar values the way the client expects them.
func valueString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "1"
		}
		return "0"
	case json.Number:
		return typed.String()
	case float64:
		if typed == float64(int64(typed)) {
			return strconv.FormatInt(int64(typed), 10)
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	default:
		return fmt.Sprint(typed)
	}
}

func toInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case nil:
		return 0, false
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
	case int32:
		return int64(typed), true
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
	case bool:
		if typed {
			return 1, true
		}
		return 0, false
	}
	return 0, false
}

func toFloat64(value any) (float64, bool) {
	switch typed := value.(type) {
	case nil:
		return 0, false
	case json.Number:
		if f, err := typed.Float64(); err == nil {
			return f, true
		}
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(typed), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

// replayEntry 是一次写接口的幂等回执 (30 秒窗口, 覆盖客户端重试/连点)。
type replayEntry struct {
	TS     int64          `json:"ts"`
	Result map[string]any `json:"result,omitempty"`
}

// replayWindow 是重试去重窗口 (秒)。
const replayWindow int64 = 30

// lookupReplay 返回窗口内的同请求回执; 过期自动清理。
func (st *state) lookupReplay(key string, now int64) map[string]any {
	if st.Replays == nil {
		return nil
	}
	entry, ok := st.Replays[key]
	if !ok {
		return nil
	}
	if entry.TS <= 0 || now-entry.TS > replayWindow || now < entry.TS {
		delete(st.Replays, key)
		return nil
	}
	return cloneReplayResult(entry.Result)
}

// rememberReplay 记录本次写接口回执并清理过期项。
func (st *state) rememberReplay(key string, now int64, result map[string]any) {
	if st.Replays == nil {
		st.Replays = map[string]replayEntry{}
	}
	for existing, entry := range st.Replays {
		if entry.TS <= 0 || now-entry.TS > 2*replayWindow {
			delete(st.Replays, existing)
		}
	}
	st.Replays[key] = replayEntry{TS: now, Result: cloneReplayResult(result)}
}

func cloneReplayResult(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	encoded, err := json.Marshal(source)
	if err != nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var out map[string]any
	if err := decoder.Decode(&out); err != nil {
		return nil
	}
	return out
}
