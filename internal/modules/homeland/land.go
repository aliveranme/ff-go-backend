package homeland

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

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
	slices.SortFunc(rows, func(a, b Land) int {
		return cmp.Or(cmp.Compare(a.StartPrice, b.StartPrice), cmp.Compare(a.DPID, b.DPID))
	})
	var result map[string]any
	err := s.viewLand(ctx, accountID, userID, func(role *roledata.Role, st *state, market *landMarket, who landRole) {
		out := make([]any, 0, len(rows))
		for _, land := range rows {
			out = append(out, market.storeRow(land))
		}
		hasLand := "N"
		if owner, ok := market.owners[roleLandID(role, st)]; ok && owner.role == who {
			hasLand = "Y"
		}
		result = map[string]any{
			"list": out, "hasLand": hasLand, "point": role.Currency("yinpiao"),
		}
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (m *landMarket) storeRow(land Land) map[string]any {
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
	auction := m.auctions[m.latest[land.DPID]]
	if owner, ok := m.owners[land.DPID]; ok {
		row["state"] = int64(3)
		row["high_name"] = owner.name
		row["high_price"] = defaultInt64(auction.highBid.HighPrice, land.StartPrice)
		row["surplusTime"] = int64(0)
	} else if auction.reserves(m.now) {
		row["state"] = int64(2)
		row["high_price"] = auction.highBid.HighPrice
		row["high_name"] = auction.highBid.HighName
		row["surplusTime"] = auction.highBid.Deadline
	}
	return row
}

func roleLandID(role *roledata.Role, st *state) string {
	if st.OnLand != nil && st.OnLand.DPID != "" {
		return st.OnLand.DPID
	}
	return roleHomelandString(role, "fq", "dpId")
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
	err := s.withLand(ctx, accountID, userID, func(role *roledata.Role, st *state, market *landMarket, who landRole) error {
		uid := strconv.FormatInt(who.userID, 10)
		if roleFQID(role) == "" || roleHomelandString(role, "fq", "mid") == "" {
			return failf(1, "您还未买房，请先购买房产")
		}
		home := st.home(resolveMid(role, ""))
		for _, row := range home.Affairs {
			if row != nil && row.AffairID == 5 && row.State == 0 && row.FromID == uid {
				return failf(1, "您正在求购土地，不允许进行竞拍土地")
			}
		}
		if _, occupied := market.owners[dpID]; occupied {
			return failf(1, "该地皮已有主人。")
		}
		key := bidKey(who.userID, dpID)
		entry := market.bidResult(who, st.Bids[key])
		if entry != nil && !entry.Claimed && entry.BidState != 1 {
			return failf(1, "请先处理该地皮的竞拍结果。")
		}
		for otherKey, other := range st.Bids {
			if other == nil || otherKey == key || other.Claimed {
				continue
			}
			settled := market.bidResult(who, other)
			if settled.BidState == 1 || settled.BidState == 2 {
				return failf(1, "您的竞价未结束，请等待结束重试")
			}
		}
		top, highName := land.StartPrice, "未知"
		latest := market.latest[dpID]
		started, deadline := max(market.now, latest.started+1), market.now+bidWindow
		auction := market.auctions[latest]
		if auction.reserves(market.now) {
			if market.now >= auction.highBid.Deadline {
				return failf(1, "竞价已经截止。")
			}
			top, highName = auction.highBid.HighPrice, auction.highBid.HighName
			started, deadline = auction.highBid.Started, auction.highBid.Deadline
		}
		if price <= top {
			code = 2
			failure = failf(2, "您的竞价低于当前最高价，竞价失败")
			result = map[string]any{"high_price": top, "high_name": highName, "surplusTime": deadline}
			return nil
		}
		var paid int64
		if entry != nil && !entry.Claimed {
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
		// Every bidder sees the same deadline, with at least an hour left after a late bid.
		deadline = max(deadline, market.now+3600)
		name := defaultString(role.String("name"), "侠客")
		st.Bids[key] = &bid{
			DPID: dpID, UID: uid, TopUID: uid,
			NpcID: npcID, Price: price, HighPrice: price, HighName: name,
			BidState: 1, AuctionStart: started, Deadline: deadline, DSC: "竞价人为：" + name,
		}
		st.Events = append(st.Events, map[string]any{
			"t": market.now, "dpId": dpID, "uid": uid, "price": price, "remove_point": need,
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
	err := s.viewLand(ctx, accountID, userID, func(role *roledata.Role, st *state, market *landMarket, who landRole) {
		rows := make([]map[string]any, 0, len(st.Bids))
		for key, saved := range st.Bids {
			if saved == nil || saved.Claimed || key != bidKey(who.userID, saved.DPID) {
				continue
			}
			entry := market.bidResult(who, saved)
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
				"surplusTime":  defaultInt64(entry.SurplusTime, market.now+bidWindow),
			})
		}
		slices.SortFunc(rows, func(a, b map[string]any) int {
			first, _ := toInt64(a["bid_state"])
			second, _ := toInt64(b["bid_state"])
			return cmp.Or(cmp.Compare(first, second), cmp.Compare(valueString(a["dpId"]), valueString(b["dpId"])))
		})
		result = map[string]any{"list": rows, "point": role.Currency("yinpiao")}
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetBiddingLand implements get_bidding_land.
func (s *Service) GetBiddingLand(ctx context.Context, accountID string, userID int64, dpID string) (map[string]any, error) {
	var result map[string]any
	err := s.withLand(ctx, accountID, userID, func(_ *roledata.Role, st *state, market *landMarket, who landRole) error {
		key := bidKey(who.userID, dpID)
		entry := market.bidResult(who, st.Bids[key])
		if entry != nil && entry.Claimed {
			return failf(1, "该地契已经领取过了。")
		}
		if entry == nil || entry.BidState != 2 {
			return failf(1, "还没有竞拍成功，暂时不能领取地契：%s", dpID)
		}
		market.closeAuction(st, entry)
		entry.Claimed = true
		entry.ClaimTime = market.now
		st.Bids[key] = entry
		st.Owned = append(st.Owned, dpID)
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
	err := s.withLand(ctx, accountID, userID, func(role *roledata.Role, st *state, market *landMarket, who landRole) error {
		key := bidKey(who.userID, dpID)
		entry := market.bidResult(who, st.Bids[key])
		if entry == nil || entry.Claimed || entry.ReturnPoint <= 0 {
			return failf(1, "无可返还记录")
		}
		back := entry.ReturnPoint
		auction := market.auctions[auctionKey{dpID: dpID, started: entry.AuctionStart}]
		if auction.leader == who {
			market.closeAuction(st, entry)
		}
		delete(st.Bids, key)
		if _, err := role.AddCurrency("yinpiao", back, 0); err != nil {
			return err
		}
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
	var taxPaid int64
	err := s.withLand(ctx, accountID, userID, func(role *roledata.Role, st *state, market *landMarket, who landRole) error {
		resolvedMid := resolveMid(role, mid)
		if !s.ownsHome(role, resolvedMid) {
			return failf(1, "少侠，此副本异常")
		}
		owner, owned := market.owners[dpID]
		if owned && owner.role != who {
			return failf(1, "该地皮已有主人。")
		}
		previous := roleLandID(role, st)
		if previous == dpID {
			result = map[string]any{"add_yinpiao": int64(0), "remove_yuanbao": int64(0)}
			return nil
		}
		deedItem := "dq_" + dpID
		deedCount := role.ItemCount(deedItem)
		if !owned && (deedCount == 0 || !market.available(dpID)) {
			return failf(1, "您还没有这块地的地契，无法搬入。")
		}
		var addYinpiao, removeYuanbao int64
		if oldLand, ok := s.content.LandByID(previous); ok {
			if previousOwner := market.owners[previous]; previousOwner.role == who {
				addYinpiao = oldLand.StartPrice / 2
				if st.OnLand != nil {
					removeYuanbao = oldLand.Cost * dateDaysBetween(st.OnLand.MovedAt, market.now)
				}
			}
			st.Owned = removeString(st.Owned, previous)
		}
		if deedCount > 0 {
			if _, err := role.SpendItem(deedItem, deedCount); err != nil {
				return err
			}
		}
		if addYinpiao > 0 {
			if _, err := role.AddCurrency("yinpiao", addYinpiao, 0); err != nil {
				return err
			}
		}
		location := land.Place + land.Name
		st.OnLand = &onLand{DPID: dpID, Location: location, MovedAt: market.now, Mid: resolvedMid}
		st.Owned = removeString(st.Owned, dpID)
		setHomeLand(role, dpID, location)
		s.assignRooms(role, st, resolvedMid)
		st.bumpVer()
		if removeYuanbao > 0 {
			if err := s.debitYuanbao(ctx, accountID, userID, removeYuanbao); err != nil {
				return err
			}
			taxPaid = removeYuanbao
		}
		result = map[string]any{"add_yinpiao": addYinpiao, "remove_yuanbao": removeYuanbao}
		return nil
	})
	if err != nil {
		if taxPaid > 0 {
			refundCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			refundErr := s.creditYuanbao(refundCtx, accountID, userID, taxPaid)
			return nil, errors.Join(err, refundErr)
		}
		return nil, err
	}
	return result, nil
}

func removeString(list []string, value string) []string {
	return slices.DeleteFunc(list, func(item string) bool { return item == value })
}

// RecycleLand implements recycle_land.
func (s *Service) RecycleLand(ctx context.Context, accountID string, userID int64, dpID string) (map[string]any, error) {
	var result map[string]any
	err := s.withLand(ctx, accountID, userID, func(role *roledata.Role, st *state, market *landMarket, who landRole) error {
		owner, owned := market.owners[dpID]
		if !owned || owner.role != who || !containsString(st.Owned, dpID) {
			return failf(1, "地皮不存在，回收失败")
		}
		st.Owned = removeString(st.Owned, dpID)
		key := bidKey(who.userID, dpID)
		if entry := st.Bids[key]; entry != nil && entry.Claimed {
			delete(st.Bids, key)
		}
		if roleLandID(role, st) == dpID {
			st.OnLand = nil
			setHomeLand(role, "", "")
			st.home(resolveMid(role, "")).Affairs = []*affair{}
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
	var result map[string]any
	err := s.viewLand(ctx, accountID, userID, func(_ *roledata.Role, st *state, market *landMarket, who landRole) {
		land, _ := s.content.LandByID(dpID)
		entry := market.bidResult(who, st.Bids[bidKey(who.userID, dpID)])
		bidState := int64(0)
		if entry != nil {
			bidState = entry.BidState
		}
		result = market.storeRow(land)
		result["dpId"] = dpID
		result["dsc"], result["roomdsc"] = land.DSC, land.RoomDSC
		result["startprice"], result["fbId"], result["dpRoomId"] = land.StartPrice, land.FBID, land.DPRoomID
		result["bid_state"], result["now_time"] = bidState, market.now
	})
	return result, err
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
