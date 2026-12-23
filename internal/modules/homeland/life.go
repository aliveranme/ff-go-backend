package homeland

import (
	"context"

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
	datime, _, _ := intParam(body, "datime")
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
			if dpID != "" {
				tax := st.Tax[dpID]
				if tax == nil {
					tax = &taxState{}
					st.Tax[dpID] = tax
				}
				if datime > 0 {
					tax.LastPay = datime
				}
				st.bumpVer()
			}
			result = map[string]any{"type": kind, "dpId": dpID}
		case "8":
			if dpID != "" {
				land := st.Lands[dpID]
				if land == nil {
					land = map[string]any{}
					st.Lands[dpID] = land
				}
				land["deadline"] = datime
				st.bumpVer()
			}
			result = map[string]any{"type": kind, "dpId": dpID}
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

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 4)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
