package homeland

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"unicode/utf8"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

// House store calibration. Official HomeHouseStoreBase:
//
//	def_home        = ['fqId' => 'yangzhou001', 'cost' => 1500]
//	home_num        = 4            (default home + 3 offers)
//	first_yuanbao   = 50           (first refresh of the day)
//	tolerance       = 10           (each following refresh)
//	limit_yuanbao   = 150
//
// The offers and the refresh price expire at local midnight, like the
// official Redis keys (expireAt 23:59:59).
const (
	defaultFqID       = "yangzhou001"
	storeHomeCount    = 3
	storeFirstCost    = 50
	storeStepCost     = 10
	storeMaxCost      = 150
	storeSurplusFloor = 50
	// addressPerCity is (area 20) * (village 26) * (sub 20) marks for one
	// city segment of the address table.
	addressPerCity = 20 * 26 * 20
	// addressCityCount is the number of city letters per 地皮 itype.
	addressCityCount = 4
)

// houseStoreNpcItype mirrors HomeHouseStoreBase::$npc_itype: the 地皮 itype
// used for the address pool of each shop npc. Unknown npcs fall back to 1,
// exactly like the official `isset(...) ? ... : 1`.
var houseStoreNpcItype = map[string]int64{
	"yangzhou001":  1,
	"yangzhou002":  1,
	"suzhou001":    2,
	"suzhou002":    2,
	"xiangyang001": 3,
	"xiangyang002": 3,
	"changan001":   4,
	"changan002":   4,
	"yzmfnpc":      2,
}

// addressCity/Area/Village/Sub are HomelandBase::$location: the four letters
// of an address mark are translated segment by segment.
var addressCity = []string{
	"扬州城外", "扬州郊外", "扬州外城", "扬州城郊",
	"苏州城外", "苏州郊外", "苏州外城", "苏州城郊",
	"襄阳城外", "襄阳郊外", "襄阳外城", "襄阳城郊",
	"长安城外", "长安郊外", "长安外城", "长安城郊",
}

var addressArea = []string{
	"东郊", "西郊", "南郊", "北郊", "东面", "西面", "南面", "北面",
	"东南", "东北", "西南", "西北", "东部", "西部", "南部", "北部",
	"东南郊", "东北郊", "西南郊", "西北郊",
}

var addressVillage = []string{
	"白头村", "莲花村", "日暮村", "金刀村", "飞来村", "三水村", "海棠村", "石湖村",
	"白云村", "芦苇村", "东林村", "泗水村", "清水村", "渔歌村", "大兴村", "青山村",
	"十里村", "瑶歌村", "玉带村", "杏花村", "云梦村", "云来村", "长乐村", "丰乐村",
	"龙泉村", "莫愁村",
}

var addressSub = []string{
	"村头", "村尾", "东村头", "西村头", "南村头", "北村头", "东村尾", "西村尾",
	"南村尾", "北村尾", "东村", "西村", "南村", "北村", "东村口", "西村口",
	"南村口", "北村口", "东南村口", "东北村口",
}

func npcItype(npcID string) int64 {
	if itype, ok := houseStoreNpcItype[strings.TrimSpace(npcID)]; ok {
		return itype
	}
	return 1
}

// addressGroupStart is the first city letter of each itype: fb10..fb25 map to
// 1..4 and each city owns four consecutive letters.
func addressGroupStart(itype int64) int64 {
	switch itype {
	case 2:
		return 4
	case 3:
		return 8
	case 4:
		return 12
	default:
		return 0
	}
}

// addressMark builds the nth (0-based) four-letter address mark of one city
// segment: letters are allocated in ascending order like the official
// `ORDER BY id ASC` pool scan.
func addressMark(itype, index int64) string {
	if index < 0 {
		index = 0
	}
	group := addressGroupStart(itype) + index/addressPerCity
	if group >= addressCityCount*4 {
		group = addressCityCount*4 - 1
	}
	rest := index % addressPerCity
	area := rest / (26 * 20)
	rest %= 26 * 20
	village := rest / 20
	sub := rest % 20
	return string([]byte{
		byte('a' + group),
		byte('a' + area),
		byte('a' + village),
		byte('a' + sub),
	})
}

func addressName(table []string, letter byte) string {
	if letter < 'a' {
		return "未知"
	}
	index := int(letter - 'a')
	if index >= len(table) {
		return "未知"
	}
	return table[index]
}

// translateMark mirrors HomelandBase::translateLocation: one name per letter,
// "未知" for a letter outside the table.
func translateMark(mark string) string {
	var out strings.Builder
	for i := range min(4, len(mark)) {
		switch i {
		case 0:
			out.WriteString(addressName(addressCity, mark[i]))
		case 1:
			out.WriteString(addressName(addressArea, mark[i]))
		case 2:
			out.WriteString(addressName(addressVillage, mark[i]))
		default:
			out.WriteString(addressName(addressSub, mark[i]))
		}
	}
	return out.String()
}

// addressSort is HomelandBase::strtonum of the fourth letter (1..20).
func addressSort(mark string) int64 {
	if len(mark) < 4 {
		return 0
	}
	return int64(mark[3]-'a') + 1
}

// addressLocation mirrors `translateLocation(loc_mark) . loc_sort . '号'`.
func addressLocation(mark string) string {
	if len(mark) < 3 {
		return ""
	}
	return translateMark(mark[:3]) + strconv.FormatInt(addressSort(mark), 10) + "号"
}

// markNumbers mirrors HomelandBase::convertMark: the mark as numbers the
// client uses to place the house on its map.
func markNumbers(mark string) []int64 {
	out := make([]int64, 0, len(mark))
	for i := range mark {
		out = append(out, int64(mark[i]-'a')+1)
	}
	return out
}

func (s *state) addressKey(itype int64) string { return strconv.FormatInt(itype, 10) }

// surplusLocations is the number of unused address marks of one itype.
func (s *state) surplusLocations(itype int64) int64 {
	used := s.Address[s.addressKey(itype)]
	total := int64(addressCityCount * addressPerCity)
	if used < 0 {
		used = 0
	}
	return total - used
}

// storeNextCost is HomeHouseStoreBase::getNowReduceYuanbao: 50 for the first
// refresh of the day, +10 for each following one, capped at 150.
func (s *state) storeNextCost() int64 {
	if s.Store.Cost < storeFirstCost {
		return storeFirstCost
	}
	next := s.Store.Cost + storeStepCost
	if next > storeMaxCost {
		next = storeMaxCost
	}
	return next
}

// rollHouseStore expires the offers and the refresh price at local midnight.
func (s *Service) rollHouseStore(st *state) {
	if st.Store == nil {
		st.Store = newHouseStore()
	}
	st.Store.normalize()
	day := s.now().Format("2006-01-02")
	if st.Store.Day == day {
		return
	}
	st.Store.Day = day
	st.Store.Gen = 0
	st.Store.Cost = 0
	st.Store.Lists = map[string][]string{}
}

func fnv64(text string) uint64 {
	const (
		offset = uint64(14695981039346656037)
		prime  = uint64(1099511628211)
	)
	hash := offset
	for i := range text {
		hash ^= uint64(text[i])
		hash *= prime
	}
	return hash
}

// pickHouseList mirrors getHouseList: three weighted 房契 draws (default home
// excluded, weight is 房契模板.randomweight). The official server draws from
// 50 random tbl_houses rows; this server draws from the whole embedded table
// with a seed derived from role/npc/generation/day, so the offers are stable
// for the day and change on refresh and at midnight.
func (s *Service) pickHouseList(role *roledata.Role, npcID string, gen int64, day string) []string {
	ids := sortedKeys(s.content.deeds)
	pool := make([]Deed, 0, len(ids))
	for _, id := range ids {
		deed := s.content.deeds[id]
		if deed.FQID == defaultFqID || deed.RandomWeight <= 0 {
			continue
		}
		pool = append(pool, deed)
	}
	seed := fnv64(fmt.Sprintf("%d|%s|%d|%s", userRoleID(role), npcID, gen, day))
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	picked := make([]string, 0, storeHomeCount)
	for len(picked) < storeHomeCount && len(pool) > 0 {
		var total int64
		for _, deed := range pool {
			total += deed.RandomWeight
		}
		if total <= 0 {
			break
		}
		roll := rng.Int64N(total)
		index := 0
		for i, deed := range pool {
			if roll < deed.RandomWeight {
				index = i
				break
			}
			roll -= deed.RandomWeight
		}
		picked = append(picked, pool[index].FQID)
		pool = append(pool[:index], pool[index+1:]...)
	}
	return picked
}

// ensureHouseList returns the cached offers for one npc, generating (and
// caching) them on the first visit of the day, like getHomeStoreList.
func (s *Service) ensureHouseList(role *roledata.Role, st *state, npcID string) []string {
	if list, ok := st.Store.Lists[npcID]; ok && len(list) > 0 {
		return list
	}
	list := s.pickHouseList(role, npcID, st.Store.Gen, st.Store.Day)
	st.Store.Lists[npcID] = list
	return list
}

// houseStorePayload is the getHouseStoreList response.
func (s *Service) houseStorePayload(role *roledata.Role, st *state, npcID string, charged int64) map[string]any {
	ids := append([]string{defaultFqID}, st.Store.Lists[npcID]...)
	rows := make([]any, 0, len(ids))
	for _, id := range ids {
		deed, ok := s.content.DeedByID(id)
		if !ok {
			continue
		}
		rows = append(rows, map[string]any{"fqId": deed.FQID, "cost": deed.Cost})
	}
	return map[string]any{
		"list":     rows,
		"isBuy":    roleFQID(role) != "",
		"point":    role.Currency("yinpiao"),
		"costYb":   st.storeNextCost(),
		"removeYb": charged,
	}
}

// HouseStoreList implements get_house_store_list. is_refresh "Y" charges the
// official refresh price in yuanbao and regenerates the offers; "N" (default)
// returns the cached ones. The 房屋打折活动 table is not part of the shipped
// content, so no discount field is ever returned.
func (s *Service) HouseStoreList(ctx context.Context, accountID string, userID int64, npcID, isRefresh, ver string) (map[string]any, error) {
	npcID = strings.TrimSpace(npcID)
	refresh := strings.TrimSpace(isRefresh)
	if npcID == "" {
		return nil, failf(1, "参数错误")
	}
	if refresh == "" {
		refresh = "N"
	}
	if refresh != "N" && refresh != "Y" {
		return nil, failf(1, "参数错误")
	}
	var result map[string]any
	err := s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		s.rollHouseStore(st)
		if refresh == "N" {
			s.ensureHouseList(role, st, npcID)
			result = s.houseStorePayload(role, st, npcID, 0)
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		if st.surplusLocations(npcItype(npcID)) <= storeSurplusFloor {
			return failf(1, "此地屋舍已尽数购空，侠士可至其他城镇进行购买")
		}
		cost := st.storeNextCost()
		if err := s.walletDebitInTxKey(ctx, tx.SQL, accountID, userID, cost,
			fmt.Sprintf("homeland:house-store-refresh:%s:%d:%s:%s:%d", accountID, userID, npcID, st.Store.Day, st.Store.Gen)); err != nil {
			if errors.Is(err, wallet.ErrInsufficientFunds) {
				return failf(1, "少侠，你的元宝不够，无法刷新")
			}
			return err
		}
		st.Store.Gen++
		st.Store.Cost = cost
		st.Store.Lists[npcID] = s.pickHouseList(role, npcID, st.Store.Gen, st.Store.Day)
		s.log.Debug("homeland: house store refreshed", "npcId", npcID, "cost", cost)
		result = s.houseStorePayload(role, st, npcID, cost)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// BuyHomeland implements buy_homeland. A role that already owns a home keeps
// that mid and the official rebuy semantics apply: the layout is replaced,
// initial furniture is regenerated, the player's furniture moves to the new
// door and the servants are reassigned by job room type. Expansion affairs
// (affair_id 1) are deleted on every successful purchase.
func (s *Service) BuyHomeland(ctx context.Context, accountID string, userID int64, fqID, npcID, ver string) (map[string]any, error) {
	fqID = strings.TrimSpace(fqID)
	npcID = strings.TrimSpace(npcID)
	if fqID == "" || npcID == "" {
		return nil, failf(1, "参数错误")
	}
	deed, ok := s.content.DeedByID(fqID)
	if !ok {
		return nil, failf(1, "房契不存在")
	}
	if deed.Cost < 0 {
		deed.Cost = 0
	}
	now := s.nowUnix()
	replay := requestReplayKey("buy_homeland", fqID, npcID, strings.TrimSpace(ver))
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		s.rollHouseStore(st)
		list := s.ensureHouseList(role, st, npcID)
		if fqID != defaultFqID && !containsString(list, fqID) {
			return failf(1, "此房屋暂不出售")
		}
		if flag := strings.TrimSpace(role.String("isChangeName")); flag == "N" {
			return failf(1, "少侠，先给自己取个响当当的名称再来吧！")
		} else if flag == "D" {
			return failf(1, "少侠，名号已被打回无名，先往排行榜重登一个响当当的名号，再来置宅安家吧！")
		} else if flag == "" && strings.TrimSpace(role.String("name")) == "" {
			return failf(1, "少侠，先给自己取个响当当的名称再来吧！")
		}
		layout, ok := s.content.House(deed.FQID)
		if !ok {
			return failf(1, "户型不存在")
		}
		if role.Currency("yinpiao") < deed.Cost {
			return failf(1, "少侠，请攒足银票再来吧！")
		}

		oldFQID := roleFQID(role)
		oldMid := roleHomelandString(role, "fq", "mid")
		name := roleHomelandString(role, "fq", "name")
		if name == "" {
			name = "普通房屋"
		}
		dpID := roleHomelandString(role, "fq", "dpId")
		location := roleHomelandString(role, "fq", "location")
		locMark := roleHomelandString(role, "fq", "loc_mark")
		bound := strings.EqualFold(roleHomelandString(role, "fq", "isbind"), "Y") || dpID != ""
		mark := ""
		if !bound {
			itype := npcItype(npcID)
			if st.surplusLocations(itype) <= storeSurplusFloor {
				return failf(1, "此地屋舍已尽数购空，侠士可至其他城镇进行购买")
			}
			key := st.addressKey(itype)
			index := st.Address[key]
			mark = addressMark(itype, index)
			st.Address[key] = index + 1
			locMark = mark[:3]
			location = addressLocation(mark)
			dpID = ""
		}
		mid := oldMid
		if mid == "" {
			mid = st.nextHomeID(role)
		}
		isChange := "N"
		if oldFQID != "" && oldMid != "" {
			isChange = st.home(mid).IsChangeName
		}
		if err := spendRoleCurrency(role, "yinpiao", deed.Cost); err != nil {
			return err
		}
		home := st.home(mid)
		home.FQID = deed.FQID
		s.applyHomePurchase(home, st, layout, oldFQID != "")
		home.IsChangeName = isChange
		isbind := "N"
		if bound {
			isbind = "Y"
		}
		setHomeFields(role, map[string]string{
			"fqId":     deed.FQID,
			"name":     name,
			"mid":      mid,
			"dpId":     dpID,
			"loc_mark": locMark,
			"location": location,
			"isbind":   isbind,
		})
		// A bought home is immediately reachable via the deed's "回家" entry,
		// including village houses without a bound plot.
		setFQNumber(role, "status", 1)
		st.HomeNames = registerHomeName(st.HomeNames, name, "")
		st.bumpVer()
		result = map[string]any{
			"location":     location,
			"mid":          mid,
			"remove_point": deed.Cost,
			"mark":         markNumbers(mark),
			"ver":          st.Ver,
		}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// applyHomePurchase resets the home to the bought layout. On a rebuy the
// official server keeps the mid/name, deletes the old rooms and the initial
// furniture, moves the remaining furniture to the new door and shifts the
// servants into a matching room (jobLimit is approximated by one occupant per
// room, see doc.go). It then regenerates the layout's initial furniture.
func (s *Service) applyHomePurchase(home *homeState, st *state, layout HouseLayout, rebuy bool) {
	door := layoutDoor(layout)
	if rebuy {
		kept := make([]furniture, 0, len(home.Furniture))
		for _, record := range home.Furniture {
			if record.Builtin || home.FurnBuiltin[record.FID] {
				delete(home.FurnBuiltin, record.FID)
				continue
			}
			if door != "" {
				record.FjID = door
			}
			kept = append(kept, record)
		}
		home.Furniture = kept
		home.Rooms = map[string]*roomState{}
		home.Special = []string{}
		home.BuiltinRemoved = map[string]int64{}
		home.BuiltinRemovedItems = map[string]int64{}
		home.Affairs = dropAffairs(home.Affairs, 1)
		s.assignEmployees(st, layout, door)
	} else {
		home.Furniture = []furniture{}
		home.Rooms = map[string]*roomState{}
		home.Special = []string{}
		home.BuiltinRemoved = map[string]int64{}
		home.BuiltinRemovedItems = map[string]int64{}
		home.Affairs = []*affair{}
	}
	s.seedBuiltinFurniture(home, layout)
}

// seedBuiltinFurniture inserts the 内置家具 of every room of the layout, the
// equivalent of Map::generateFurnitureInsertSql on a fresh home.
func (s *Service) seedBuiltinFurniture(home *homeState, layout HouseLayout) {
	for _, room := range layout.Rooms {
		roomType := strings.TrimSpace(room.RoomType)
		if roomType == "" {
			continue
		}
		limit := s.roomLimit(roomType)
		var added int64
		for _, jjID := range s.builtinItems(roomType) {
			if added >= limit {
				break
			}
			item, ok := s.content.FurnitureByID(jjID)
			if !ok {
				continue
			}
			fid := home.nextFID()
			home.Furniture = append(home.Furniture, furniture{
				FID: fid, JJID: jjID, FjID: room.FjID,
				IType: item.IType, Extra: map[string]any{}, Builtin: true,
			})
			home.FurnBuiltin[fid] = true
			added++
		}
	}
}

// assignEmployees mirrors Map::generateShiftMapUpdateSql: a steward always
// moves to the door, other servants move to the first room of their job's
// room type (one occupant per room), and everyone else goes to the door.
func (s *Service) assignEmployees(st *state, layout HouseLayout, door string) {
	if door == "" && len(layout.Rooms) > 0 {
		door = layout.Rooms[0].FjID
	}
	used := map[string]bool{}
	for _, employee := range st.Employees {
		job := empString(employee, "jobType")
		target := door
		if job != "" && job != "guanjia001" {
			if jobRow, ok := s.content.Job(job); ok {
				want := strings.TrimSpace(jobRow.RoomType)
				if want != "" {
					for _, room := range layout.Rooms {
						if strings.TrimSpace(room.RoomType) != want || used[room.FjID] {
							continue
						}
						target = room.FjID
						used[room.FjID] = true
						break
					}
				}
			}
		}
		employee["fjId"] = target
	}
}

func layoutDoor(layout HouseLayout) string {
	for _, room := range layout.Rooms {
		if room.RoomType == doorRoomType {
			return room.FjID
		}
	}
	return ""
}

func dropAffairs(rows []*affair, affairID int64) []*affair {
	out := make([]*affair, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.AffairID == affairID {
			continue
		}
		out = append(out, row)
	}
	return out
}

// registerHomeName maintains the per-role home-name registry used by
// rename_home. Official keeps the names in tbl_map_user plus a global Redis
// set; this server can only see its own role document (see doc.go).
func registerHomeName(names []string, name, previous string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return names
	}
	if previous = strings.TrimSpace(previous); previous != "" && previous != name {
		for i := range names {
			if names[i] == previous {
				names[i] = name
				return names
			}
		}
	}
	for _, used := range names {
		if used == name {
			return names
		}
	}
	return append(names, name)
}

func (s *state) nextHomeID(role *roledata.Role) string {
	s.MidSeq++
	uid := userRoleID(role)
	if uid <= 0 {
		uid = 1
	}
	return strconv.FormatInt(uid*1000+s.MidSeq, 10)
}

// setHomeFields writes keys into Homeland.fq, preserving every other field.
func setFQNumber(role *roledata.Role, key string, value int64) {
	doc, _ := role.Doc["Homeland"].(map[string]any)
	if doc == nil {
		doc = map[string]any{}
	}
	fq, _ := doc["fq"].(map[string]any)
	if fq == nil {
		fq = map[string]any{}
	}
	fq[key] = value
	doc["fq"] = fq
	role.Doc["Homeland"] = doc
}

func setHomeFields(role *roledata.Role, fields map[string]string) {
	doc, _ := role.Doc["Homeland"].(map[string]any)
	if doc == nil {
		doc = map[string]any{}
	}
	fq, _ := doc["fq"].(map[string]any)
	if fq == nil {
		fq = map[string]any{}
	}
	for key, value := range fields {
		if key == "mid" {
			if n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil && n >= 0 {
				fq[key] = n
				continue
			}
		}
		fq[key] = value
	}
	doc["fq"] = fq
	role.Doc["Homeland"] = doc
}

// RenameHome implements rename_home. The first rename of a home is free
// (isChangeName "N"); later renames charge the client-supplied `point` in
// yuanbao (isChangeName "Y"). The official and Redis name uniqueness checks
// are approximated by a per-role registry.
func (s *Service) RenameHome(ctx context.Context, accountID string, userID int64, newName, mid string, point int64, ver string) (map[string]any, error) {
	newName = strings.TrimSpace(newName)
	mid = strings.TrimSpace(mid)
	if newName == "" || mid == "" || point < 0 {
		return nil, failf(1, "参数错误")
	}
	if _, err := strconv.ParseInt(mid, 10, 64); err != nil {
		return nil, failf(1, "参数错误")
	}
	if utf8.RuneCountInString(newName) > 5 {
		return nil, failf(1, "名字不合法，请重新取名")
	}
	var result map[string]any
	err := s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "房屋异常，修改失败")
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		for _, used := range st.HomeNames {
			if used == newName {
				return failf(1, "%s名字已被使用", newName)
			}
		}
		home := st.home(mid)
		flag := strings.TrimSpace(home.IsChangeName)
		if flag != "" && flag != "N" && flag != "Y" {
			return failf(1, "未知错误，请联系客服。")
		}
		var cost int64
		if flag == "Y" {
			cost = point
		}
		if cost > 0 {
			if err := s.walletDebitInTxKey(ctx, tx.SQL, accountID, userID, cost, fmt.Sprintf("homeland:rename:%s:%d:%s:%s:%d", accountID, userID, mid, newName, cost)); err != nil {
				if errors.Is(err, wallet.ErrInsufficientFunds) {
					return failf(1, "少侠，请攒足元宝再来吧！")
				}
				return err
			}
		}
		previous := roleHomelandString(role, "fq", "name")
		setHomeFields(role, map[string]string{"name": newName})
		home.IsChangeName = "Y"
		st.HomeNames = registerHomeName(st.HomeNames, newName, previous)
		result = map[string]any{}
		if cost > 0 {
			result["remove_point"] = cost
		}
		st.bumpVer()
		result["ver"] = st.Ver
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}
