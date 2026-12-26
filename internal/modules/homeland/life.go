package homeland

import (
	"context"
	"strconv"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// TestHomeland implements test_homeland/{type}. Types 1-5 are GM buttons used
// by the client's own test panel; 7/8 set the land payment/recycle markers.
func (s *Service) TestHomeland(ctx context.Context, accountID string, userID int64, kind string, body map[string]any) (any, error) {
	if kind == "4" {
		s.landMu.Lock()
		defer s.landMu.Unlock()
	}
	dpID := stringParam(body, "dpId")
	midParam := stringParam(body, "mid")
	datime, present, _ := intParam(body, "datime")
	if !present {
		datime = 180
	}
	var result any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		switch kind {
		case "1":
			count := int64(0)
			delta := int64(0)
			for _, employee := range st.Employees {
				old := empInt(employee, "defaultZhongCheng")
				target := int64(zhongChengMax)
				employee["defaultZhongCheng"] = target
				if target > old {
					delta += target - old
				}
				count++
			}
			st.bumpVer()
			result = map[string]any{"type": kind, "count": count, "delta": delta}
		case "2":
			count := int64(len(st.Employees))
			st.Employees = []map[string]any{}
			st.bumpVer()
			result = map[string]any{"type": kind, "count": count}
		case "3":
			count := int64(0)
			for _, employee := range st.Employees {
				added := false
				for _, id := range s.rollTraits(float64(empInt(employee, "traitVal")), empString(employee, "jobType")) {
					for slot := 1; slot <= 3; slot++ {
						key := "trait" + itoa(slot)
						if empString(employee, key) == "" {
							employee[key] = id
							added = true
							break
						}
					}
				}
				if added {
					count++
				}
			}
			st.bumpVer()
			result = map[string]any{"type": kind, "count": count}
		case "4":
			if len(st.Bids) > 0 {
				who := landRole{accountID: accountID, userID: userID}
				market, err := s.readLandMarket(ctx, who, role, st)
				if err != nil {
					return err
				}
				for _, entry := range st.Bids {
					if entry == nil || entry.Claimed {
						continue
					}
					key := auctionKey{dpID: entry.DPID, started: entry.AuctionStart}
					if market.auctions[key].leader == who {
						market.closeAuction(st, entry)
					}
				}
			}
			closedAuctions := st.ClosedAuctions
			*st = *newState()
			st.ClosedAuctions = closedAuctions
			setHomeLand(role, "", "")
			st.bumpVer()
			result = map[string]any{"type": kind}
		case "5":
			rows := make([]any, 0, len(st.Employees))
			for _, employee := range st.Employees {
				payload := s.personPayload(employee)
				rows = append(rows, map[string]any{
					"rwId": payload["rwId"], "objId": payload["objId"],
					"mid": empString(employee, "mid"), "name": payload["name"],
					"jobType": payload["jobType"], "trait1": payload["trait1"],
					"trait2": payload["trait2"], "trait3": payload["trait3"],
					"defaultZhongCheng": payload["defaultZhongCheng"],
				})
			}
			result = rows
		case "7":
			// 地皮缴费状态: datime 是相对"15 天/5 天边界"的秒偏移 (官方默认 180),
			// 支持只传 mid 时从 fq/on_land 解析 dpId。
			resolvedMid := resolveMid(role, midParam)
			targetDP := dpID
			if targetDP == "" && st.OnLand != nil {
				targetDP = st.OnLand.DPID
			}
			if targetDP == "" {
				targetDP = roleHomelandString(role, "fq", "dpId")
			}
			if targetDP == "" {
				return failf(1, "当前没有地皮")
			}
			home := st.home(resolvedMid)
			for _, row := range home.Affairs {
				if row != nil && row.AffairID == 2 {
					return failf(1, "房屋事务中已存缴费数据，请先删除原来数据")
				}
			}
			payTime := s.nowUnix() - 5*86400 + datime - 1
			if st.OnLand == nil {
				loc := roleHomelandString(role, "fq", "location")
				st.OnLand = &onLand{DPID: targetDP, Location: loc, Mid: resolvedMid}
			}
			st.OnLand.DPID = targetDP
			st.OnLand.MovedAt = payTime
			if st.OnLand.Mid == "" {
				st.OnLand.Mid = resolvedMid
			}
			st.bumpVer()
			result = map[string]any{"type": kind, "dpId": targetDP, "pay_time": payTime}
		case "8":
			// 地皮回收状态: 要求已有房屋事务, 并把缴费基准推到 15 天前边界。
			resolvedMid := resolveMid(role, midParam)
			targetDP := dpID
			if targetDP == "" && st.OnLand != nil {
				targetDP = st.OnLand.DPID
			}
			if targetDP == "" {
				targetDP = roleHomelandString(role, "fq", "dpId")
			}
			if targetDP == "" {
				return failf(1, "当前没有地皮")
			}
			home := st.home(resolvedMid)
			if len(home.Affairs) == 0 {
				return failf(1, "房屋事务没有数据，请先添加数据")
			}
			payTime := s.nowUnix() - 15*86400 + datime - 1
			if st.OnLand == nil {
				loc := roleHomelandString(role, "fq", "location")
				st.OnLand = &onLand{DPID: targetDP, Location: loc, Mid: resolvedMid}
			}
			st.OnLand.DPID = targetDP
			st.OnLand.MovedAt = payTime
			if st.OnLand.Mid == "" {
				st.OnLand.Mid = resolvedMid
			}
			for _, row := range home.Affairs {
				if row != nil {
					row.ExpiredTime = nowText(time.Unix(payTime, 0))
				}
			}
			st.bumpVer()
			result = map[string]any{"type": kind, "dpId": targetDP, "pay_time": payTime}
		default:
			result = map[string]any{"type": kind}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func itoa(value int) string { return strconv.Itoa(value) }
