package worldmap

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/platform/dataver"
)

const (
	// openYinpiao is MapController::$open_yinpiao: the one-time 家园开启 gift.
	openYinpiao = 1250

	// landInfoWindow is getLandsInfo's 3*86400 seconds window.
	landInfoWindow = 3 * 86400

	// doorRoomType is Map::$doorType; Map::generateShift* uses it to place
	// the steward and shifted furniture.
	doorRoomType = "tsfangjian004"
)

// Service is the worldmap (MapController) domain entry point.
//
// The user map itself is not duplicated: it is rendered from the role's
// Homeland.fq and the homeland module's `_homeland` object, and upgrade mutates
// those same objects. Only the new state of this package (`_map`: the
// tbl_homeland_options row and the Redis map-list cache equivalent) lives in a
// separate role-document key. yinpiao stays a role currency; no new money is
// introduced.
type Service struct {
	roles    *roledata.Service
	content  *Content
	versions *dataver.Counter
	log      *slog.Logger
	now      func() time.Time
}

// NewService constructs the domain service.
func NewService(roles *roledata.Service, content *Content, counter *dataver.Counter, log *slog.Logger) (*Service, error) {
	if roles == nil {
		return nil, failf(3, "worldmap: roledata service is nil")
	}
	if content == nil {
		return nil, failf(3, "worldmap: content is nil")
	}
	if log == nil {
		log = slog.Default()
	}
	service := &Service{
		roles:    roles,
		content:  content,
		versions: counter,
		log:      log,
		now:      time.Now,
	}
	if counter == nil {
		service.versions = dataver.New(0)
	}
	return service, nil
}

// Content returns the embedded read-only content snapshot.
func (s *Service) Content() *Content { return s.content }

func (s *Service) nowUnix() int64 { return s.now().Unix() }

func (s *Service) nextDataVer() int64 { return s.versions.Next() }

// update runs fn under the per-role lock. `_map` is written back in the same
// role-document write as the currency changes fn makes; `_homeland` is mutated
// in place only by upgrade (official Map::disposeMap).
func (s *Service) update(
	ctx context.Context,
	accountID string,
	userID int64,
	fn func(*roledata.Role, *state, *homelandView) (any, error),
) (any, error) {
	var out any
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		homeland, err := loadHomeland(role)
		if err != nil {
			return err
		}
		repairLegacyHome(role, homeland)
		result, err := fn(role, st, homeland)
		if err != nil {
			return err
		}
		if err := saveState(role, st); err != nil {
			return err
		}
		out = result
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) load(ctx context.Context, accountID string, userID int64) (*roledata.Role, *homelandView, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, nil, err
	}
	homeland, err := loadHomeland(role)
	if err != nil {
		return nil, nil, err
	}
	repairLegacyHome(role, homeland)
	return role, homeland, nil
}

// ---------------------------------------------------------------- user map

// UserMap implements get_user_map. Official MapController::getUserMap returns
// owner/usermap/maproom/roomfurniture/roomperson/ver/affair_count; the data is
// rendered from the role's homeland state. Cross-account visits are not
// possible in this single-role build, so a foreign userid is rejected with the
// official "用户副本异常！" message.
func (s *Service) UserMap(ctx context.Context, accountID string, userID int64, uidArg, midArg, _ string) (map[string]any, error) {
	if uidArg == "" || !numericString(uidArg) || midArg == "" || !numericString(midArg) {
		return nil, failf(1, "参数错误")
	}
	uid, _ := intValue(uidArg)
	if uid != userID {
		return nil, failf(1, "用户副本异常！")
	}
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state, homeland *homelandView) (any, error) {
		built, buildErr := s.buildUserMap(role, st, homeland, midArg, userID)
		if buildErr != nil {
			// 地图是"永远必须有"的东西：生成失败也回一张最小合法图
			// （屋外+卧室，roomperson/roomfurniture 清空），避免客户端
			// UserMap:initUserMap 拿到空图后 nil 索引卡死（G2-155/G7-407）。
			s.log.Warn("家园地图生成异常（回退最小图）",
				"account", accountID, "user", userID, "mid", midArg, "err", buildErr)
			return s.minimalUserMap(role, midArg, userID, homeland), nil
		}
		return built, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(map[string]any), nil
}

// buildUserMap renders get_user_map from the role's Homeland.fq and the
// homeland module's _homeland object. A panic or malformed state is returned
// as an error so UserMap can fall back to the minimal valid map.
func (s *Service) buildUserMap(role *roledata.Role, st *state, homeland *homelandView, midArg string, userID int64) (result map[string]any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = fmt.Errorf("panic while building user map: %v", recovered)
		}
	}()
	fq := roleFQ(role, false)
	fqID := fqString(fq, "fqId")
	if fqID == "" || fqString(fq, "mid") != midArg {
		return nil, failf(1, "玩家副本不存在")
	}
	layout, ok := s.content.House(fqID)
	if !ok {
		return nil, failf(1, "玩家副本不存在")
	}
	deed, _ := s.content.Deed(fqID)
	home := homeland.home(midArg)
	dpID := currentLandDP(fq, homeland)
	land, bound := s.content.Land(dpID)
	mapRooms := s.mapRooms(midArg, layout, home)
	validRooms := roomIDSet(mapRooms)
	entry := entryRoom(layout, home)
	appearance, appearanceIndex, overviewEntry := rebuildOverview(mapRooms, entry)
	if overviewEntry != "" {
		entry = overviewEntry
	}

	usermap := map[string]any{
		"mid":                numericMid(midArg),
		"fbId":               "",
		"hxId":               layout.HxID,
		"location":           fqString(fq, "location"),
		"fqId":               fqID,
		"dpId":               dpID,
		"uid":                userID,
		"name":               firstNonEmpty(fqString(fq, "name"), deed.Name, "普通房屋"),
		"desc":               deed.TypeDSC,
		"entryRoom":          entry,
		"BGM":                firstNonEmpty(fqString(fq, "BGM"), "bgm001"),
		"mapAppearance":      appearance,
		"mapAppearanceIndex": appearanceIndex,
		"houseName":          firstNonEmpty(fqString(fq, "name"), deed.Name, "普通房屋"),
		"roomnum":            int64(len(mapRooms)),
		"extra":              mapExtra(home),
		"isChangeName":       firstNonEmpty(homeIsChangeName(home), "N"),
		"loc_mark":           markNumbers(fqString(fq, "loc_mark")),
		"loc_sort":           locSort(fq),
		"isbind":             isBind(fq, dpID),
		"dirMark":            int64(0),
		"payTime":            int64(0),
	}
	if bound {
		usermap["fbId"] = land.FBID
		usermap["dirMark"] = land.DirMark
		// Official addMapListCache: the first get_user_map of a bound home
		// fills the Redis hash used by get_common_fuben.
		if dpID != "" {
			st.cacheMapRow(land.FBID, s.mapListRow(role, fq, midArg, layout, deed, land, dpID, home))
		}
	}
	if homeland.onLand != nil && (homeland.onLand.DPID == dpID || homeland.onLand.Mid == midArg) {
		usermap["payTime"] = homeland.onLand.MovedAt
	}

	return map[string]any{
		"owner":         role.String("name"),
		"usermap":       usermap,
		"maproom":       mapRooms,
		"roomfurniture": s.mapFurniture(midArg, home, validRooms),
		"roomperson":    s.mapPersons(midArg, homeland.employees, validRooms),
		"ver":           homeland.ver,
		"affair_count":  affairCount(home, dpID),
	}, nil
}

// minimalUserMap is the complete, client-safe fallback shape (official
// build_user_map fallback): one 屋外 + one 卧室, no furniture/persons.
func (s *Service) minimalUserMap(role *roledata.Role, midArg string, userID int64, homeland *homelandView) map[string]any {
	layout := HouseLayout{
		HxID: "huxing001",
		Rooms: []HouseRoom{
			{FjID: "fb999_01", Name: "屋外", RoomType: "tsfangjian002", Links: map[string]string{"up": "fb999_02"}},
			{FjID: "fb999_02", Name: "卧室", RoomType: "tsfangjian011", Links: map[string]string{"down": "fb999_01"}},
		},
	}
	rooms := s.mapRooms(midArg, layout, nil)
	entry := "fb999_01"
	appearance, appearanceIndex, overviewEntry := rebuildOverview(rooms, entry)
	if overviewEntry != "" {
		entry = overviewEntry
	}
	ver := int64(1)
	if homeland != nil && homeland.ver > 0 {
		ver = homeland.ver
	}
	owner := ""
	if role != nil {
		owner = role.String("name")
	}
	if owner == "" {
		owner = strconv.FormatInt(userID, 10)
	}
	usermap := map[string]any{
		"mid":                numericMid(midArg),
		"fbId":               "",
		"hxId":               layout.HxID,
		"location":           "家园",
		"fqId":               "yangzhou001",
		"dpId":               "",
		"uid":                userID,
		"name":               "家园",
		"desc":               "这里是你的宅院。",
		"entryRoom":          entry,
		"BGM":                "bgm001",
		"mapAppearance":      appearance,
		"mapAppearanceIndex": appearanceIndex,
		"houseName":          "家园",
		"roomnum":            int64(len(rooms)),
		"extra":              map[string]any{},
		"isChangeName":       "N",
		"loc_mark":           []int64{},
		"loc_sort":           int64(0),
		"isbind":             "N",
		"dirMark":            int64(0),
		"payTime":            int64(0),
	}
	return map[string]any{
		"owner":         owner,
		"usermap":       usermap,
		"maproom":       rooms,
		"roomfurniture": []any{},
		"roomperson":    []any{},
		"ver":           ver,
		"affair_count":  int64(0),
	}
}

func homeIsChangeName(home *homeView) string {
	if home == nil {
		return ""
	}
	return home.isChangeName
}

func mapExtra(home *homeView) map[string]any {
	if home == nil || len(home.mapExtra) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(home.mapExtra))
	for key, value := range home.mapExtra {
		out[key] = value
	}
	return out
}

func isBind(fq map[string]any, dpID string) string {
	if value := strings.TrimSpace(fqString(fq, "isbind")); value != "" {
		return value
	}
	if strings.TrimSpace(dpID) != "" {
		return "Y"
	}
	return "N"
}

// locSort reads Homeland.fq.loc_sort (written by the official buy path) and
// falls back to the trailing "N号" of the stored address.
func locSort(fq map[string]any) int64 {
	if value := fqInt(fq, "loc_sort"); value > 0 {
		return value
	}
	location := strings.TrimSpace(fqString(fq, "location"))
	location = strings.TrimSuffix(location, "号")
	end := len(location)
	start := end
	for start > 0 && location[start-1] >= '0' && location[start-1] <= '9' {
		start--
	}
	if start == end {
		return 0
	}
	value, err := strconv.ParseInt(location[start:end], 10, 64)
	if err != nil {
		return 0
	}
	return value
}

// entryRoom is Map::$outsideType first, then the first room of the layout.
func entryRoom(layout HouseLayout, home *homeView) string {
	for _, room := range layout.Rooms {
		if homeDeleted(home, room.FjID) {
			continue
		}
		if effectiveType(home, room) == "tsfangjian002" {
			return room.FjID
		}
	}
	for _, room := range layout.Rooms {
		if homeDeleted(home, room.FjID) {
			continue
		}
		return room.FjID
	}
	return ""
}

func homeDeleted(home *homeView, fjID string) bool {
	if home == nil || home.rooms == nil {
		return false
	}
	room := home.rooms[fjID]
	return room != nil && strings.EqualFold(strings.TrimSpace(room.IsDeleted), "Y")
}

func effectiveType(home *homeView, room HouseRoom) string {
	if home != nil && home.rooms != nil {
		if stateRoom := home.rooms[room.FjID]; stateRoom != nil {
			if value := strings.TrimSpace(stateRoom.RoomType); value != "" {
				return value
			}
		}
	}
	return strings.TrimSpace(room.RoomType)
}

// mapRooms renders Room::getMapRoom rows. Rooms transformed/deleted through
// the homeland endpoints are reflected; link fields come from houses.json.
func (s *Service) mapRooms(mid string, layout HouseLayout, home *homeView) []any {
	rows := make([]any, 0, len(layout.Rooms))
	seen := map[string]struct{}{}
	for _, room := range layout.Rooms {
		if homeDeleted(home, room.FjID) {
			continue
		}
		roomType := effectiveType(home, room)
		if roomType == "" {
			continue
		}
		seen[room.FjID] = struct{}{}
		rows = append(rows, s.roomRow(mid, room, roomType, home))
	}
	if home != nil {
		extra := make([]string, 0, len(home.rooms))
		for fjID, stateRoom := range home.rooms {
			if stateRoom == nil || strings.TrimSpace(stateRoom.RoomType) == "" {
				continue
			}
			if _, ok := seen[fjID]; ok {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(stateRoom.IsDeleted), "Y") {
				continue
			}
			extra = append(extra, fjID)
		}
		sort.Strings(extra)
		for _, fjID := range extra {
			stateRoom := home.rooms[fjID]
			links := map[string]string{}
			for k, v := range stateRoom.Link {
				if strings.TrimSpace(v) != "" {
					links[k] = v
				}
			}
			room := HouseRoom{FjID: fjID, Name: stateRoom.RoomName, RoomType: stateRoom.RoomType, Links: links}
			rows = append(rows, s.roomRow(mid, room, stateRoom.RoomType, home))
		}
	}
	// Remove doorway fields that point to a deleted or missing room.
	valid := map[string]struct{}{}
	for _, raw := range rows {
		if row, ok := raw.(map[string]any); ok {
			valid[stringValue(row["fjId"])] = struct{}{}
		}
	}
	directions := []string{"up", "down", "left", "right", "leftUp", "rightUp", "leftDown", "rightDown"}
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, dir := range directions {
			target := strings.TrimSpace(stringValue(row[dir]))
			if target == "" {
				continue
			}
			if _, ok := valid[target]; !ok {
				row[dir] = ""
			}
		}
	}
	return rows
}

func (s *Service) roomRow(mid string, room HouseRoom, roomType string, home *homeView) map[string]any {
	info, _ := s.content.Room(roomType)
	name := firstNonEmpty(room.Name, info.DisplayName(), roomType)
	desc := info.DSC()
	if home != nil && home.rooms != nil {
		if stateRoom := home.rooms[room.FjID]; stateRoom != nil {
			name = firstNonEmpty(stateRoom.RoomName, name)
			desc = firstNonEmpty(stateRoom.DSC, stateRoom.Desc, desc)
			if len(stateRoom.Link) > 0 && home != nil {
				if room.Links == nil {
					room.Links = map[string]string{}
				}
				for k, v := range stateRoom.Link {
					if strings.TrimSpace(v) != "" {
						room.Links[k] = v
					}
				}
			}
		}
	}
	return map[string]any{
		"rid":         int64(0),
		"mid":         numericMid(mid),
		"fjId":        room.FjID,
		"name":        name,
		"roomType":    roomType,
		"permission":  int64(1),
		"mapHide":     int64(0),
		"desc":        desc,
		"up":          room.Link("up"),
		"down":        room.Link("down"),
		"left":        room.Link("left"),
		"right":       room.Link("right"),
		"leftUp":      room.Link("leftUp"),
		"rightUp":     room.Link("rightUp"),
		"leftDown":    room.Link("leftDown"),
		"rightDown":   room.Link("rightDown"),
		"enterable":   int64(1),
		"visible":     int64(1),
		"BgmDown":     int64(1),
		"roomBgm":     "",
		"roomBgmRule": int64(1),
		"spaceTime":   int64(0),
		"stepMusic":   "",
		"extra":       map[string]any{},
		"isdeleted":   "N",
		"state":       int64(0),
		"itype":       RoomIType(roomType),
	}
}

// roomIDSet 返回本次下发房间集合；家具与仆人共用同一集合规则（G1-66/G7-407）：
// 不在集合里的 fjId 一律不下发，避免客户端 initFurniture/addRoomRole 对
// 不存在的房间 nil 索引。
func roomIDSet(rows []any) map[string]struct{} {
	out := make(map[string]struct{}, len(rows))
	for _, raw := range rows {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id := strings.TrimSpace(stringValue(row["fjId"])); id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

// mapFurniture renders Furniture::getMapFurniture rows (init furniture
// included, extra decoded). Rows pointing at rooms outside the emitted room
// set are skipped (read-only query must not write the role document).
func (s *Service) mapFurniture(mid string, home *homeView, validRooms map[string]struct{}) []any {
	if home == nil {
		return []any{}
	}
	rows := make([]any, 0, len(home.furniture))
	skipped := 0
	for _, row := range home.furniture {
		if _, ok := validRooms[strings.TrimSpace(row.FjID)]; !ok {
			skipped++
			continue
		}
		info, _ := s.content.Furniture(row.JJID)
		extra := row.Extra
		if extra == nil {
			extra = map[string]any{}
		}
		rows = append(rows, map[string]any{
			"fid":     row.FID,
			"jjId":    row.JJID,
			"fjId":    row.FjID,
			"mid":     mid,
			"itype":   row.IType,
			"name":    info.Name,
			"special": boolInt(info.Special),
			"extra":   extra,
			"isInit":  boolInt(row.Builtin),
		})
	}
	if skipped > 0 {
		s.log.Warn("家园家具房间不存在，已跳过下发", "mid", mid, "skipped", skipped)
	}
	return rows
}

// mapPersons renders Person::getMapPerson rows for one home. Employee timers
// (auto-leave, daily loyalty, trouble) stay with the homeland module.
// A roomperson whose room is not in the emitted set is dropped; when the room
// set itself is empty every person is dropped (fail-closed, G7-407).
func (s *Service) mapPersons(mid string, employees []map[string]any, validRooms map[string]struct{}) []any {
	rows := make([]any, 0)
	if len(validRooms) == 0 {
		if len(employees) > 0 {
			s.log.Warn("家园房间集合为空，跳过全部 roomperson", "mid", mid, "employees", len(employees))
		}
		return rows
	}
	skipped := 0
	for _, employee := range employees {
		if empString(employee, "mid") != mid {
			continue
		}
		fjID := strings.TrimSpace(empString(employee, "fjId"))
		if _, ok := validRooms[fjID]; !ok {
			skipped++
			continue
		}
		rows = append(rows, personRow(employee, int64(len(rows)+1)))
	}
	if skipped > 0 {
		s.log.Warn("家园仆人房间不存在，已跳过下发", "mid", mid, "skipped", skipped)
	}
	return rows
}

func personRow(employee map[string]any, fallbackPID int64) map[string]any {
	pid := empInt(employee, "pid")
	if pid <= 0 {
		pid = fallbackPID
	}
	job := empString(employee, "jobType", "job")
	payBase := empObject(employee, "pay_base")
	if len(payBase) == 0 {
		unit := empString(employee, "price_unit")
		if unit != "yuanbao" {
			unit = "yinpiao"
		}
		payBase = map[string]any{"unit": unit, "val": empInt(employee, "price") / 14}
	}
	skills := empObject(employee, "mobanSkill")
	return map[string]any{
		"pid":               pid,
		"rwId":              empString(employee, "rwId"),
		"fjId":              empString(employee, "fjId"),
		"mid":               empString(employee, "mid"),
		"job":               job,
		"name":              empString(employee, "name"),
		"sex":               empString(employee, "sex"),
		"age":               empInt(employee, "age"),
		"looks":             empInt(employee, "looks"),
		"defaultZhongCheng": empInt(employee, "defaultZhongCheng"),
		"speedZhongCheng":   empInt(employee, "speedZhongCheng"),
		"factor":            empString(employee, "factor"),
		"trait1":            empString(employee, "trait1"),
		"trait2":            empString(employee, "trait2"),
		"trait3":            empString(employee, "trait3"),
		"character":         empString(employee, "character"),
		"flag":              empInt(employee, "flag"),
		"modal":             empString(employee, "modal"),
		"last_add_date":     empString(employee, "last_add_date"),
		"leave_day":         empInt(employee, "leave_day"),
		"pay_base":          payBase,
		"pay_time":          empInt(employee, "pay_time"),
		"traitVal":          empInt(employee, "traitVal"),
		"create_time":       empInt(employee, "create_time"),
		"extra":             empObject(employee, "extra"),
		"shenShi":           empString(employee, "shenShi"),
		"mobanSkill":        skills,
	}
}

// affairCount is Affair::getBuyBusinessAffairPrice: the highest active 求购
// price of the plot, 0 when there is none.
func affairCount(home *homeView, dpID string) int64 {
	if home == nil {
		return 0
	}
	highest := int64(0)
	for _, ask := range home.asks {
		if ask == nil || ask.State != 0 {
			continue
		}
		if dpID != "" && ask.DPID != "" && ask.DPID != dpID {
			continue
		}
		if ask.Number > highest {
			highest = ask.Number
		}
	}
	return highest
}

// ---------------------------------------------------------------- house/land

// HouseInfo implements get_house_info (Map::getHouseUserMap).
func (s *Service) HouseInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, homeland, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	fq := roleFQ(role, false)
	fqID := fqString(fq, "fqId")
	mid := fqString(fq, "mid")
	if fqID == "" || mid == "" {
		return nil, failf(1, "您还没有房子")
	}
	deed, _ := s.content.Deed(fqID)
	dpID := fqString(fq, "dpId")
	land, _ := s.content.Land(dpID)
	person := false
	for _, employee := range homeland.employees {
		if empString(employee, "mid") == mid && empString(employee, "jobType", "job") == "guanjia001" {
			person = true
			break
		}
	}
	return map[string]any{
		"mid":      mid,
		"fbId":     land.FBID,
		"location": fqString(fq, "location"),
		"fqId":     fqID,
		"dpId":     dpID,
		"name":     firstNonEmpty(fqString(fq, "name"), deed.Name, "普通房屋"),
		"loc_mark": markNumbers(fqString(fq, "loc_mark")),
		"loc_sort": locSort(fq),
		"person":   person,
	}, nil
}

// LandInfo implements get_land_info (Map::getLandUserMap + the 3-day window of
// MapController::getLandsInfo). The plot's purchase time is the auction claim
// time recorded by the homeland module.
func (s *Service) LandInfo(ctx context.Context, accountID string, userID int64) ([]any, error) {
	_, homeland, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	now := s.nowUnix()
	cutoff := now - landInfoWindow
	plots := make([]string, 0, len(homeland.owned))
	for _, dpID := range homeland.owned {
		if strings.TrimSpace(dpID) != "" {
			plots = append(plots, dpID)
		}
	}
	sort.Strings(plots)
	rows := make([]any, 0, len(plots))
	for _, dpID := range plots {
		bought := int64(0)
		for _, bid := range homeland.bids {
			if bid != nil && bid.DPID == dpID {
				if bid.ClaimTime > bought {
					bought = bid.ClaimTime
				}
			}
		}
		if bought > cutoff {
			rows = append(rows, map[string]any{
				"dpId":        dpID,
				"create_time": bought,
				"now_time":    now,
			})
		}
	}
	return rows, nil
}

// AllRooms implements get_all_rooms (Room::getAllRoomsByType).
func (s *Service) AllRooms(ctx context.Context, accountID string, userID int64, mid, roomType string) ([]any, error) {
	mid = strings.TrimSpace(mid)
	roomType = strings.TrimSpace(roomType)
	if mid == "" || roomType == "" {
		return nil, failf(1, "invalid param")
	}
	role, homeland, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	fq := roleFQ(role, false)
	fqID := fqString(fq, "fqId")
	if fqID == "" || fqString(fq, "mid") != mid {
		return []any{}, nil
	}
	layout, ok := s.content.House(fqID)
	if !ok {
		return []any{}, nil
	}
	home := homeland.home(mid)
	rows := make([]any, 0)
	for _, room := range layout.Rooms {
		if homeDeleted(home, room.FjID) {
			continue
		}
		effective := effectiveType(home, room)
		if effective != roomType {
			continue
		}
		rows = append(rows, s.roomRow(mid, room, effective, home))
	}
	return rows, nil
}

// CommonFuben implements get_common_fuben (Map::getMapList). The official
// Redis hash is represented by `_map.map_list`; on a miss the bound home is
// read from the role document and cached.
func (s *Service) CommonFuben(ctx context.Context, accountID string, userID int64, fbID string) (map[string]any, error) {
	fbID = strings.TrimSpace(fbID)
	if fbID == "" {
		return nil, failf(1, "参数错误")
	}
	if !s.content.ValidFuben(fbID) {
		return nil, failf(1, "副本不存在")
	}
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state, homeland *homelandView) (any, error) {
		rows := make([]any, 0)
		fq := roleFQ(role, false)
		fqID := fqString(fq, "fqId")
		mid := fqString(fq, "mid")
		dpID := currentLandDP(fq, homeland)
		// 以真实房契 + on_land 为唯一来源重建当前宅院登记，清掉搬家前
		// 旧城/旧地块残留的 _map.map_list 缓存。
		if fqID == "" || mid == "" || dpID == "" {
			return map[string]any{"usermap": rows}, nil
		}
		layout, ok := s.content.House(fqID)
		if !ok {
			return map[string]any{"usermap": rows}, nil
		}
		land, ok := s.content.Land(dpID)
		if !ok || land.FBID != fbID {
			return map[string]any{"usermap": rows}, nil
		}
		deed, _ := s.content.Deed(fqID)
		row := s.mapListRow(role, fq, mid, layout, deed, land, dpID, homeland.home(mid))
		st.cacheMapRow(fbID, row)
		rows = append(rows, mapListFields(row))
		return map[string]any{"usermap": rows}, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(map[string]any), nil
}

func numericMid(raw string) any {
	if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
		return n
	}
	return raw
}

func (s *Service) mapListRow(role *roledata.Role, fq map[string]any, mid string, layout HouseLayout, deed Deed, land Land, dpID string, home *homeView) *mapListRow {
	return &mapListRow{
		Mid:       mid,
		UID:       role.Int("userid"),
		Name:      firstNonEmpty(fqString(fq, "name"), deed.Name, "普通房屋"),
		Desc:      deed.TypeDSC,
		EntryRoom: entryRoom(layout, home),
		DPRoomID:  land.DPRoomID,
		DPID:      dpID,
	}
}

// currentLandDP 返回当前真实绑定地皮：搬家权威落点 on_land 优先，
// 旧存档没有 on_land 时才回退房契 dpId。
func currentLandDP(fq map[string]any, homeland *homelandView) string {
	if homeland != nil && homeland.onLand != nil && strings.TrimSpace(homeland.onLand.DPID) != "" {
		return strings.TrimSpace(homeland.onLand.DPID)
	}
	return strings.TrimSpace(fqString(fq, "dpId"))
}

func mapListFields(row *mapListRow) map[string]any {
	if row == nil {
		return map[string]any{}
	}
	return map[string]any{
		"mid":       numericMid(row.Mid),
		"uid":       row.UID,
		"name":      row.Name,
		"desc":      row.Desc,
		"entryRoom": row.EntryRoom,
		"dpRoomId":  row.DPRoomID,
		"dpId":      row.DPID,
	}
}

// ---------------------------------------------------------------- home switch

// HomeSwitch implements get_home_switch: the first call creates the
// tbl_homeland_options row and grants the one-time 1250 yinpiao.
func (s *Service) HomeSwitch(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state, _ *homelandView) (any, error) {
		if st.HomeSwitch != nil {
			return nil, failf(1, "不允许重复开启家园")
		}
		st.HomeSwitch = &homeSwitch{Switchs: "1", CreateTime: s.nowUnix()}
		flags, _ := role.Doc["_inherit_flags"].(map[string]any)
		if flags == nil {
			flags = map[string]any{}
		}
		flags["家园引导"] = int64(2)
		role.Doc["_inherit_flags"] = flags
		if _, err := role.AddCurrency("yinpiao", openYinpiao, 0); err != nil {
			return nil, failf(2, "家园开启失败")
		}
		return map[string]any{"yinpiao": int64(openYinpiao)}, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(map[string]any), nil
}

// QueryHomeSwitch implements query_home_switch: istch 1 开启 / 2 关闭. The
// official controller stores the trimmed string without further validation.
func (s *Service) QueryHomeSwitch(ctx context.Context, accountID string, userID int64, istch string) (map[string]any, error) {
	_, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state, _ *homelandView) (any, error) {
		if st.HomeSwitch == nil {
			return nil, failf(1, "家园未开启，不允许家园开关操作")
		}
		st.HomeSwitch.Switchs = strings.TrimSpace(istch)
		st.HomeSwitch.UpdateTime = s.nowUnix()
		return map[string]any{}, nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

// ---------------------------------------------------------------- upgrade

// UpgradeUserMap implements upgrande_user_map (MapController::upgradeUserHome
// → Map::upgradeMap/disposeMap). It replaces the map rooms with the new deed's
// layout, deletes the old initial furniture, moves the player's furniture to
// the new door, re-seeds the new initial furniture, reassigns servants and
// charges yinpiao_num in yinpiao.
func (s *Service) UpgradeUserMap(ctx context.Context, accountID string, userID int64, mid, newFQID string, yinpiaoNum int64) (map[string]any, error) {
	mid = strings.TrimSpace(mid)
	newFQID = strings.TrimSpace(newFQID)
	if mid == "" || !numericString(mid) || newFQID == "" || yinpiaoNum <= 0 {
		return nil, failf(1, "参数错误")
	}
	result, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state, homeland *homelandView) (any, error) {
		fq := roleFQ(role, false)
		oldFQID := fqString(fq, "fqId")
		if oldFQID == "" || fqString(fq, "mid") != mid {
			return nil, failf(1, "少侠，此副本异常")
		}
		oldDeed, _ := s.content.Deed(oldFQID)
		if !strings.Contains(strings.ToLower(oldDeed.LevelID), strings.ToLower(newFQID)) || yinpiaoNum < oldDeed.LevelCost {
			return nil, failf(1, "房屋无法升级，请联系客服！")
		}
		newDeed, ok := s.content.Deed(newFQID)
		if !ok {
			return nil, failf(1, "房契不存在")
		}
		layout, ok := s.content.House(newFQID)
		if !ok || (newDeed.HxID != "" && layout.HxID != newDeed.HxID) {
			return nil, failf(1, "户型不存在")
		}
		if role.Currency("yinpiao") < yinpiaoNum {
			return nil, failf(1, "少侠，请攒足银票再来吧！")
		}
		if _, err := role.SpendCurrency("yinpiao", yinpiaoNum); err != nil {
			return nil, failf(1, "少侠，请攒足银票再来吧！")
		}

		homeland.attach(role)
		s.applyUpgrade(homeland, mid, layout)

		target := roleFQ(role, true)
		target["fqId"] = newFQID
		dpID := fqString(target, "dpId")
		homeland.bumpVer()

		// Keep the official map-list cache coherent with the new deed.
		if dpID != "" {
			land, bound := s.content.Land(dpID)
			if bound {
				row := s.mapListRow(role, target, mid, layout, newDeed, land, dpID, homeland.home(mid))
				for fbID, list := range st.MapList {
					if _, ok := list[dpID]; ok {
						list[dpID] = row
						st.MapList[fbID] = list
					}
				}
			}
		}
		return map[string]any{"remove_point": yinpiaoNum}, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(map[string]any), nil
}

// applyUpgrade mutates the live `_homeland` objects the same way
// Map::disposeMap does for itype=1: rooms are regenerated from the new layout
// (state room overrides are dropped), initial furniture is deleted and
// re-seeded, player furniture and servants move to the new door.
func (s *Service) applyUpgrade(homeland *homelandView, mid string, layout HouseLayout) {
	home := homeland.homeRaw(mid)
	door := firstRoomOfType(layout, doorRoomType)
	if door == "" && len(layout.Rooms) > 0 {
		door = layout.Rooms[0].FjID
	}

	furnPaid := rawStringBoolMap(home["furn_paid"])
	furnBuiltin := rawStringBoolMap(home["furn_builtin"])
	used := map[string]struct{}{}
	for fid := range furnPaid {
		used[fid] = struct{}{}
	}
	for fid := range furnBuiltin {
		used[fid] = struct{}{}
	}

	kept := make([]any, 0)
	if existing, ok := home["furniture"].([]any); ok {
		for _, raw := range existing {
			row, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			fid := stringValue(row["fid"])
			if fid != "" {
				used[fid] = struct{}{}
			}
			builtin := row["builtin"] == true || furnBuiltin[fid]
			if builtin {
				delete(furnBuiltin, fid)
				delete(furnPaid, fid)
				continue
			}
			if door != "" {
				row["fjId"] = door
			}
			kept = append(kept, row)
		}
	}

	home["furniture"] = kept
	home["rooms"] = map[string]any{}
	home["special"] = []any{}
	home["builtin_removed"] = map[string]any{}
	if fq, ok := homeland.doc["fq"].(map[string]any); ok {
		home["fq_id"] = stringValue(fq["fqId"])
	}

	// Re-seed the new layout's 内置家具 (Map::generateFurnitureInsertSql).
	for _, room := range layout.Rooms {
		roomType := strings.TrimSpace(room.RoomType)
		if roomType == "" {
			continue
		}
		limit := s.content.RoomLimit(roomType)
		var added int64
		for _, jjID := range s.content.BuiltinItems(roomType) {
			if added >= limit {
				break
			}
			item, ok := s.content.Furniture(jjID)
			if !ok {
				continue
			}
			fid := nextFID(used)
			used[fid] = struct{}{}
			kept = append(kept, map[string]any{
				"fid":     fid,
				"jjId":    jjID,
				"fjId":    room.FjID,
				"itype":   item.IType,
				"extra":   map[string]any{},
				"paid":    false,
				"builtin": true,
			})
			furnBuiltin[fid] = true
			added++
		}
	}
	home["furniture"] = kept
	home["furn_builtin"] = rawAnyMap(furnBuiltin)
	home["furn_paid"] = rawAnyMap(furnPaid)

	// Map::generateShiftMapUpdateSql: steward → door, other jobs → the first
	// room of their job room type, everyone else → door.
	usedRooms := map[string]struct{}{}
	if employees, ok := homeland.doc["employees"].([]any); ok {
		for _, raw := range employees {
			employee, ok := raw.(map[string]any)
			if !ok || empString(employee, "mid") != mid {
				continue
			}
			job := empString(employee, "jobType", "job")
			target := ""
			if job != "" && job != "guanjia001" {
				if roomType := s.content.JobRoom(job); roomType != "" {
					if fjID := firstFreeRoomOfType(layout, roomType, usedRooms); fjID != "" {
						target = fjID
						usedRooms[fjID] = struct{}{}
					}
				}
			}
			if target == "" {
				target = door
			}
			employee["fjId"] = target
		}
	}
}

func firstRoomOfType(layout HouseLayout, roomType string) string {
	for _, room := range layout.Rooms {
		if strings.TrimSpace(room.RoomType) == roomType {
			return room.FjID
		}
	}
	return ""
}

func firstFreeRoomOfType(layout HouseLayout, roomType string, used map[string]struct{}) string {
	for _, room := range layout.Rooms {
		if strings.TrimSpace(room.RoomType) != roomType {
			continue
		}
		if _, taken := used[room.FjID]; taken {
			continue
		}
		return room.FjID
	}
	return ""
}

// nextFID mirrors homeState::nextFID: the smallest numeric fid not in use.
func nextFID(used map[string]struct{}) string {
	for n := int64(1); ; n++ {
		fid := strconv.FormatInt(n, 10)
		if _, taken := used[fid]; !taken {
			return fid
		}
	}
}

func rawStringBoolMap(value any) map[string]bool {
	out := map[string]bool{}
	raw, ok := value.(map[string]any)
	if !ok {
		return out
	}
	for key, item := range raw {
		if flag, ok := item.(bool); ok && flag {
			out[key] = true
			continue
		}
		out[key] = stringValue(item) == "1" || stringValue(item) == "true"
	}
	return out
}

func rawAnyMap(source map[string]bool) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

// ---------------------------------------------------------------- test route

// TestRemoveJiaju implements test_remove_jiaju. The official controller only
// implements action=upSurplus (writes fzjh:homeland:surplus[dpId]=time and
// returns errcode 0); the `remove` branch is empty in PHP, so `$ret` is unset
// and the request fails with the default "something wrong". The route itself
// is behind the routes.php test gate (non-production or uuid contains
// "fzjhtest").
func (s *Service) TestRemoveJiaju(ctx context.Context, accountID string, userID int64, action, dpID, _ string) (map[string]any, error) {
	switch strings.TrimSpace(action) {
	case "upSurplus":
		dpID = strings.TrimSpace(dpID)
		if dpID == "" {
			return nil, failf(1, "something wrong")
		}
		if _, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state, _ *homelandView) (any, error) {
			st.Surplus[dpID] = s.nowUnix()
			return map[string]any{}, nil
		}); err != nil {
			return nil, err
		}
		return map[string]any{}, nil
	case "remove":
		return nil, failf(1, "something wrong")
	default:
		return nil, failf(1, "参数错误")
	}
}

// ---------------------------------------------------------------- helpers

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
