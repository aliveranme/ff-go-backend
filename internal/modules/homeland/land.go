package homeland

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

var cityOfResidence = map[string]string{"fb301": "fb10", "fb302": "fb15", "fb303": "fb20", "fb304": "fb25"}
var cityName = map[string]string{"fb10": "扬州", "fb15": "苏州", "fb20": "襄阳", "fb25": "长安"}
var cityStart = map[string]int64{"fb10": 1, "fb15": 5, "fb20": 9, "fb25": 13}
var villageMapID = map[int64]string{
	1: "fb206", 5: "fb206", 9: "fb206", 13: "fb206", 17: "fb206", 22: "fb206", 25: "fb206",
	2: "fb207", 6: "fb207", 10: "fb207", 14: "fb207", 18: "fb207", 21: "fb207", 26: "fb207",
	3: "fb208", 7: "fb208", 11: "fb208", 15: "fb208", 19: "fb208", 23: "fb208",
	4: "fb209", 8: "fb209", 12: "fb209", 16: "fb209", 20: "fb209", 24: "fb209",
}

func normalizeFBID(raw string) string {
	raw = strings.TrimSpace(raw)
	if city, ok := cityOfResidence[raw]; ok {
		return city
	}
	switch raw {
	case "fb10", "fb15", "fb20", "fb25":
		return raw
	case "":
		return "fb10"
	}
	digits := strings.TrimPrefix(raw, "fb")
	if !strings.Contains(digits, "301") && !strings.Contains(digits, "302") &&
		!strings.Contains(digits, "303") && !strings.Contains(digits, "304") {
		for _, city := range []string{"fb10", "fb15", "fb20", "fb25"} {
			if strings.HasSuffix(digits, strings.TrimPrefix(city, "fb")) {
				return city
			}
		}
	}
	switch {
	case strings.Contains(digits, "301"):
		return "fb10"
	case strings.Contains(digits, "302"):
		return "fb15"
	case strings.Contains(digits, "303"):
		return "fb20"
	case strings.Contains(digits, "304"):
		return "fb25"
	}
	return "fb10"
}

func bidKey(userID int64, dpID string) string {
	return strconv.FormatInt(userID, 10) + "|" + dpID
}

// settleBids opens auctions whose deadline passed. The highest bid per plot
// wins; losers get their money queued for return.
func (s *Service) settleBids(st *state) int {
	now := s.nowUnix()
	due := make([]*bid, 0)
	for _, entry := range st.Bids {
		if entry == nil || entry.Claimed || entry.BidState != 1 || entry.Deadline > now {
			continue
		}
		due = append(due, entry)
	}
	if len(due) == 0 {
		return 0
	}
	groups := map[string][]*bid{}
	for _, entry := range due {
		groups[entry.DPID] = append(groups[entry.DPID], entry)
	}
	for dpID, items := range groups {
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].HighPrice != items[j].HighPrice {
				return items[i].HighPrice > items[j].HighPrice
			}
			if items[i].Deadline != items[j].Deadline {
				return items[i].Deadline < items[j].Deadline
			}
			return items[i].UID < items[j].UID
		})
		winner := items[0]
		winner.BidState = 2
		winner.DSC = "您已竞拍该土地成功，可领取对应地契。"
		winner.SurplusTime = now + claimWindow
		s.log.Debug("homeland: land auction settled", "dpId", dpID, "winner", winner.UID, "price", winner.HighPrice)
		for _, loser := range items[1:] {
			loser.BidState = 3
			loser.ReturnPoint = loser.Price
			loser.DSC = "已有人出价比您更高，现将您竞价花费的 " + strconv.FormatInt(loser.ReturnPoint, 10) + " 银票返还。"
			loser.SurplusTime = now + claimWindow
		}
	}
	st.bumpVer()
	return len(due)
}

// LandStoreList implements get_land_store_list.
func (s *Service) LandStoreList(ctx context.Context, accountID string, userID int64, fbID, _ string) (map[string]any, error) {
	city := normalizeFBID(fbID)
	rows := make([]Land, 0)
	for _, land := range s.content.lands {
		if land.FBID == city {
			rows = append(rows, land)
		}
	}
	if len(rows) == 0 {
		place := cityName[city]
		for _, land := range s.content.lands {
			if place != "" && strings.HasPrefix(land.Place, place) {
				rows = append(rows, land)
			}
		}
	}
	if len(rows) == 0 {
		for _, land := range s.content.lands {
			rows = append(rows, land)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].StartPrice != rows[j].StartPrice {
			return rows[i].StartPrice < rows[j].StartPrice
		}
		return rows[i].DPID < rows[j].DPID
	})
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.settleBids(st)
		now := s.nowUnix()
		out := make([]any, 0, len(rows))
		for _, land := range rows {
			out = append(out, s.storeRow(role, st, land, now))
		}
		hasLand := "N"
		if s.hasLand(st) {
			hasLand = "Y"
		}
		result = map[string]any{
			"list": out, "hasLand": hasLand, "point": role.Currency("yinpiao"),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) storeRow(role *roledata.Role, st *state, land Land, now int64) map[string]any {
	row := map[string]any{
		"dpId":       land.DPID,
		"high_price": land.StartPrice,
		"state":      int64(1),
		"high_name":  "",
		"cost":       land.Cost,
		"place":      land.Place,
		"name":       land.Name,
		"color":      defaultString(land.Color, "HIW"),
	}
	entry := st.Bids[bidKey(userRoleID(role), land.DPID)]
	if entry == nil {
		return row
	}
	switch entry.BidState {
	case 1, 2:
		row["high_price"] = entry.HighPrice
		row["state"] = int64(2)
		row["high_name"] = entry.HighName
		row["surplusTime"] = entry.Deadline
	case 3:
		row["high_price"] = entry.HighPrice
		row["state"] = int64(3)
		row["high_name"] = entry.HighName
		row["surplusTime"] = defaultInt64(entry.SurplusTime, now+bidWindow)
	}
	return row
}

func defaultInt64(value, fallback int64) int64 {
	if value > 0 {
		return value
	}
	return fallback
}

func userRoleID(role *roledata.Role) int64 {
	if id, ok := toInt64(role.Doc["userid"]); ok {
		return id
	}
	return 0
}

// BiddingLand implements bidding_land with the official one-active-auction
// and pending-buy-request guards.
func (s *Service) BiddingLand(ctx context.Context, accountID string, userID int64, dpID, npcID string, price int64) (map[string]any, int, error) {
	if dpID == "" || npcID == "" || price <= 0 {
		return nil, 1, failf(1, "参数错误")
	}
	land, ok := s.content.LandByID(dpID)
	if !ok {
		return nil, 1, failf(1, "参数错误")
	}
	var result map[string]any
	code := 0
	var failure error
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.settleBids(st)
		uid := userRoleID(role)
		if roleFQID(role) == "" || roleHomelandString(role, "fq", "mid") == "" {
			return failf(1, "您还未买房，请先购买房产")
		}
		home := st.home(resolveMid(role, ""))
		for _, row := range home.Affairs {
			if row != nil && row.AffairID == 5 && row.State == 0 && row.FromID == strconv.FormatInt(uid, 10) {
				return failf(1, "您正在求购土地，不允许进行竞拍土地")
			}
		}
		key := bidKey(uid, dpID)
		entry := st.Bids[key]
		for otherKey, other := range st.Bids {
			if other == nil || otherKey == key || other.Claimed {
				continue
			}
			if other.BidState == 1 || other.BidState == 2 {
				return failf(1, "您的竞价未结束，请等待结束重试")
			}
		}
		top := land.StartPrice
		highName := "未知"
		deadline := s.nowUnix() + bidWindow
		if entry != nil {
			if entry.HighPrice > 0 {
				top = entry.HighPrice
			}
			if entry.HighName != "" {
				highName = entry.HighName
			}
			if entry.Deadline > 0 {
				deadline = entry.Deadline
			}
		}
		if price <= top {
			code = 2
			failure = failf(2, "您的竞价低于当前最高价，竞价失败")
			result = map[string]any{"high_price": top, "high_name": highName, "surplusTime": deadline}
			return nil
		}
		paid := int64(0)
		if entry != nil && entry.UID == strconv.FormatInt(uid, 10) {
			paid = entry.Price
		}
		need := price - paid
		if need > 0 {
			if role.Currency("yinpiao") < need {
				return failf(1, "少侠，请攒足银票再来吧！")
			}
			if err := spendRoleCurrency(role, "yinpiao", need); err != nil {
				return err
			}
		}
		now := s.nowUnix()
		// Official extends by one hour when the auction is in its last hour.
		if deadline-now < 3600 {
			deadline = now + 3600
		}
		name := defaultString(role.String("name"), "侠客")
		updated := &bid{
			DPID: dpID, UID: strconv.FormatInt(uid, 10), TopUID: strconv.FormatInt(uid, 10),
			NpcID: npcID, Price: price, HighPrice: price, HighName: name,
			BidState: 1, Deadline: deadline, DSC: "竞价人为：" + name,
		}
		st.Bids[key] = updated
		st.Events = append(st.Events, map[string]any{
			"t": now, "dpId": dpID, "uid": strconv.FormatInt(uid, 10), "price": price, "remove_point": need,
		})
		if len(st.Events) > 40 {
			st.Events = st.Events[len(st.Events)-40:]
		}
		st.bumpVer()
		result = map[string]any{"remove_point": need, "surplusTime": deadline}
		return nil
	})
	if err != nil {
		return nil, 1, err
	}
	if failure != nil {
		return result, code, failure
	}
	return result, code, nil
}

// QueryBiddingInfo implements query_bidding_info.
func (s *Service) QueryBiddingInfo(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.settleBids(st)
		rows := make([]map[string]any, 0)
		for _, entry := range st.Bids {
			if entry == nil || entry.Claimed || entry.DPID == "" {
				continue
			}
			land, ok := s.content.LandByID(entry.DPID)
			if !ok {
				continue
			}
			rows = append(rows, map[string]any{
				"dpId":         defaultString(land.DPID, entry.DPID),
				"bid_state":    defaultInt64(entry.BidState, 1),
				"high_price":   entry.HighPrice,
				"high_name":    entry.HighName,
				"return_point": entry.ReturnPoint,
				"dsc":          entry.DSC,
				"surplusTime":  defaultInt64(entry.SurplusTime, s.nowUnix()+bidWindow),
			})
		}
		sort.Slice(rows, func(i, j int) bool {
			ai, _ := toInt64(rows[i]["bid_state"])
			aj, _ := toInt64(rows[j]["bid_state"])
			if ai != aj {
				return ai < aj
			}
			return valueString(rows[i]["dpId"]) < valueString(rows[j]["dpId"])
		})
		result = map[string]any{"list": rows, "point": role.Currency("yinpiao")}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetBiddingLand implements get_bidding_land.
func (s *Service) GetBiddingLand(ctx context.Context, accountID string, userID int64, dpID string) (map[string]any, error) {
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.settleBids(st)
		key := bidKey(userRoleID(role), dpID)
		entry := st.Bids[key]
		if entry == nil || entry.BidState != 2 {
			return failf(1, "还没有竞拍成功，暂时不能领取地契：%s", dpID)
		}
		if entry.Deadline > s.nowUnix() {
			return failf(1, "竞价尚未截止，暂时不能领取地契。")
		}
		if entry.Claimed {
			return failf(1, "该地契已经领取过了。")
		}
		entry.Claimed = true
		entry.ClaimTime = s.nowUnix()
		if !containsString(st.Owned, dpID) {
			st.Owned = append(st.Owned, dpID)
		}
		st.bumpVer()
		result = map[string]any{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetBiddingReturnPoint implements get_bidding_return_point.
func (s *Service) GetBiddingReturnPoint(ctx context.Context, accountID string, userID int64, dpID string) (map[string]any, error) {
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		s.settleBids(st)
		key := bidKey(userRoleID(role), dpID)
		entry := st.Bids[key]
		if entry == nil || entry.ReturnPoint <= 0 {
			return failf(1, "无可返还记录")
		}
		back := entry.ReturnPoint
		entry.ReturnPoint = 0
		entry.BidState = 3
		if !entry.Claimed {
			delete(st.Bids, key)
		}
		addRoleCurrency(role, "yinpiao", back)
		st.bumpVer()
		result = map[string]any{"return_point": back}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// MoveHomeLand implements move_home_land.
func (s *Service) MoveHomeLand(ctx context.Context, accountID string, userID int64, dpID, mid string) (map[string]any, error) {
	land, ok := s.content.LandByID(dpID)
	if !ok {
		return nil, failf(1, "没有这块地皮的信息：%s", defaultString(dpID, "?"))
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		key := bidKey(userRoleID(role), dpID)
		entry := st.Bids[key]
		have := containsString(st.Owned, dpID) ||
			(entry != nil && entry.Claimed) ||
			(st.OnLand != nil && st.OnLand.DPID == dpID)
		deedItem := "dq_" + dpID
		if !have && role.ItemCount(deedItem) > 0 {
			have = true
		}
		if !have {
			return failf(1, "您还没有这块地的地契，无法搬入。")
		}
		resolvedMid := resolveMid(role, mid)
		location := land.Place + land.Name
		st.OnLand = &onLand{DPID: dpID, Location: location, MovedAt: s.nowUnix(), Mid: resolvedMid}
		st.Owned = removeString(st.Owned, dpID)
		if n := role.ItemCount(deedItem); n > 0 {
			_, _ = role.SpendItem(deedItem, n)
		}
		addYinpiao := int64(0)
		removeYuanbao := int64(0)
		if st.OnLand != nil && st.OnLand.DPID != "" {
			oldID := st.OnLand.DPID
			if oldLand, ok := s.content.LandByID(oldID); ok {
				removeYuanbao = oldLand.Cost * dateDaysBetween(st.OnLand.MovedAt, s.nowUnix())
				addYinpiao = oldLand.StartPrice / 2
			}
		}
		if removeYuanbao > 0 {
			balance, err := s.yuanbaoBalance(ctx, accountID, userID)
			if err != nil {
				return err
			}
			if balance < removeYuanbao {
				return failf(1, "元宝不足")
			}
			if err := s.debitYuanbao(ctx, accountID, userID, removeYuanbao); err != nil {
				return failf(1, "元宝不足")
			}
		}
		addRoleCurrency(role, "yinpiao", addYinpiao)
		setHomeLand(role, dpID, location)
		s.assignRooms(role, st, resolvedMid)
		st.bumpVer()
		result = map[string]any{"add_yinpiao": addYinpiao, "remove_yuanbao": removeYuanbao}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func removeString(list []string, value string) []string {
	out := list[:0]
	for _, item := range list {
		if item != value {
			out = append(out, item)
		}
	}
	return out
}

// RecycleLand implements recycle_land.
func (s *Service) RecycleLand(ctx context.Context, accountID string, userID int64, dpID string) (map[string]any, error) {
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !containsString(st.Owned, dpID) {
			return failf(1, "地皮不存在，回收失败")
		}
		st.Owned = removeString(st.Owned, dpID)
		delete(st.Bids, bidKey(userRoleID(role), dpID))
		home := st.home(resolveMid(role, ""))
		if st.OnLand != nil && st.OnLand.DPID == dpID {
			st.OnLand = nil
			setHomeLand(role, "", "")
			home.Affairs = []*affair{}
		}
		st.bumpVer()
		result = map[string]any{"dpId": dpID}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ManagePayment implements get_manage_payment/{dpId} (Map::getGroundPayment).
func (s *Service) ManagePayment(ctx context.Context, accountID string, userID int64, dpID, _ string) (map[string]any, error) {
	if dpID == "" {
		return nil, failf(1, "参数错误")
	}
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	day := int64(0)
	if st.OnLand != nil && st.OnLand.DPID != "" {
		day = dateDaysBetween(st.OnLand.MovedAt, s.nowUnix())
	}
	land, _ := s.content.LandByID(dpID)
	return map[string]any{"day": day, "total_pay": day * land.Cost}, nil
}

// HomelandCost implements get_homeland_cost/{mid}.
func (s *Service) HomelandCost(ctx context.Context, accountID string, userID int64, mid string) (map[string]any, error) {
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	resolvedMid := resolveMid(role, mid)
	servants := map[string]int64{"yinpiao": 0, "yuanbao": 0}
	for _, employee := range st.employeesForMid(resolvedMid) {
		if empString(employee, "jobType") == "guanjia001" {
			continue
		}
		wage, unit := s.dailyWage(employee)
		servants[unit] += maxInt64(0, wage)
	}
	daily := int64(0)
	total := int64(0)
	if st.OnLand != nil && st.OnLand.DPID != "" {
		if land, ok := s.content.LandByID(st.OnLand.DPID); ok {
			daily = land.Cost
			total = daily * dateDaysBetween(st.OnLand.MovedAt, s.nowUnix())
		}
	}
	return map[string]any{
		"servants_pay": servants,
		"land_pay":     map[string]any{"daily": daily, "total": total},
	}, nil
}

// LandInfoByDP is an extension used to fill the deed panel.
func (s *Service) LandInfoByDP(ctx context.Context, accountID string, userID int64, dpID string) (map[string]any, error) {
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	land, _ := s.content.LandByID(dpID)
	entry := st.Bids[bidKey(userRoleID(role), dpID)]
	bidState := int64(0)
	if entry != nil {
		bidState = entry.BidState
	}
	return map[string]any{
		"dpId": dpID, "name": land.Name, "place": land.Place,
		"dsc": land.DSC, "roomdsc": land.RoomDSC,
		"startprice": land.StartPrice, "cost": land.Cost,
		"color": defaultString(land.Color, "HIW"), "fbId": land.FBID,
		"dpRoomId": land.DPRoomID, "bid_state": bidState, "now_time": s.nowUnix(),
	}, nil
}

// LocationMax implements get_location_max/{itype}. The official table stores
// four-segment address marks; without tbl_homeland_location we embed the
// maximum mark per segment from the shipped SQL data.
func (s *Service) LocationMax(_ context.Context, _ string, _ int64, index int64) (map[string]any, error) {
	max := map[int64][]int64{
		1: {4, 20, 20, 14},
		2: {8, 20, 20, 14},
		3: {12, 20, 20, 14},
		4: {16, 20, 20, 14},
	}[index]
	if max == nil {
		return nil, failf(1, "参数错误")
	}
	return map[string]any{"max": max}, nil
}

// LocationMap implements get_location_map. Official returns unbound user maps
// at the requested address mark (tbl_map_user), not mapRoom resources. This
// server does not model a public address pool, so the official-shaped answer is
// an empty list.
func (s *Service) LocationMap(_ context.Context, _ string, _ int64, _ []int64) (map[string]any, error) {
	return map[string]any{"list": []any{}}, nil
}

// ShenshiReward implements get_shenshi_reward with the official
// ShenshiReward::processShenshiReward shapes.
func (s *Service) ShenshiReward(ctx context.Context, accountID string, userID int64, rewardType int64, objID string, upData any) (map[string]any, error) {
	if upData == nil {
		return nil, failf(1, "invalid param")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		employee := st.findEmployee(objID)
		if employee == nil {
			return failf(1, "仆人信息不存在")
		}
		extra, _ := employee["extra"].(map[string]any)
		if extra == nil {
			extra = map[string]any{}
			employee["extra"] = extra
		}
		if n, ok := toInt64(extra["shenshi_status"]); ok && n == 3 {
			return failf(1, "当前身世任务已完成")
		}
		switch rewardType {
		case 0:
			extra["shenshi_status"] = int64(3)
			result = map[string]any{"extra": extra}
		case 1:
			base := payBaseOf(employee)
			unit := firstNonEmpty(valueString(base["unit"]), "yinpiao")
			value, _ := toInt64(base["val"])
			halved := map[string]any{"unit": unit, "val": value / 2}
			employee["pay_base"] = halved
			extra["shenshi_status"] = int64(3)
			result = map[string]any{"pay_base": halved, "extra": extra}
		case 2:
			days, _ := toInt64(upData)
			payTime, _ := toInt64(employee["pay_time"])
			payTime += days * 86400
			employee["pay_time"] = payTime
			extra["shenshi_status"] = int64(3)
			extra["naoshi"] = int64(0)
			home := st.home(resolveMid(role, ""))
			kept := make([]*affair, 0, len(home.Affairs))
			rw := empString(employee, "rwId")
			for _, row := range home.Affairs {
				if row != nil && (row.AffairID == 3 || row.AffairID == 4) && stringParam(row.AffairVal, "rwId") == rw {
					continue
				}
				kept = append(kept, row)
			}
			home.Affairs = kept
			result = map[string]any{"pay_time": payTime, "extra": extra}
		case 3:
			skills, _ := employee["mobanSkill"].(map[string]any)
			if skills == nil {
				skills = map[string]any{}
				employee["mobanSkill"] = skills
			}
			if add, ok := upData.(map[string]any); ok {
				for key, value := range add {
					if n, ok := toInt64(value); ok {
						skills[key] = n
					} else {
						skills[key] = value
					}
				}
			}
			extra["shenshi_status"] = int64(3)
			result = map[string]any{"mobanSkill": skills, "extra": extra}
		default:
			return failf(1, "领取身世任务失败")
		}
		st.bumpVer()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SettleOverdueDream implements settle_overdue_dream. No overdue dream state
// means errcode 2, which lets the client start a new dream.
func (s *Service) SettleOverdueDream(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) error {
		if len(st.Dream) == 0 {
			return failf(2, "没有需要结算的过期梦境")
		}
		st.Dream = map[string]any{}
		st.bumpVer()
		result = map[string]any{"eventsInfo": []any{}, "reward": []any{}}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
