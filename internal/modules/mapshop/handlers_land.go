package mapshop

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// landGiftCost is the official Affair::addGift zcd value per gift type.
var landGiftCost = map[int64]int64{
	1: 20,
	2: 50,
}

// landGiftTotalExpired mirrors the Redis expireAt on the official total-gift
// key. After 2022-02-11 23:59:59 that key no longer exists, so the seven-total
// check is gone while the separate daily key still limits one gift per day.
func landGiftTotalExpired(now time.Time) bool {
	end := time.Date(2022, 2, 11, 23, 59, 59, 0, now.Location())
	return !now.Before(end)
}

// handleAddLandGift implements HomelandController::addGift →
// Homeland\Affair::addGift (POST /api/v5/add_land_gift).
func (m *Module) handleAddLandGift(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	gift, present, err := paramInt(body, "gifTypt", "gift_type", "giftType")
	if err != nil || !present || gift == 0 {
		m.fail(w, r, failf(1, "invalid param"))
		return
	}
	objID := paramString(body, "objId")
	account, user := m.account(r)
	data, err := m.service.AddLandGift(r.Context(), account, user, gift, objID)
	m.respond(w, r, data, err)
}

// AddLandGift mirrors the official daily limit and the time-limited seven-total
// key. Type 2 costs 50 yuanbao; type 1 adds one 上等金器 (hometreasure:homebw2).
func (s *Service) AddLandGift(ctx context.Context, accountID string, userID, gift int64, objID string) (map[string]any, error) {
	if _, known := landGiftCost[gift]; !known {
		return nil, failf(1, "invalid param")
	}
	out, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (any, error) {
		now := s.now()
		day := now.Format("2006-01-02")
		totalExpired := landGiftTotalExpired(now)
		if totalExpired {
			st.Land.GiftTotal = 0
		}
		if !totalExpired && st.Land.GiftTotal >= 7 {
			return nil, failf(1, "添置礼品次数已达上限")
		}
		if st.Land.GiftDay == day {
			// Official returns the previously stored num=5 alongside errcode 1.
			return nil, failExtra(1, "今天您已添置了礼品", map[string]any{"num": 5})
		}
		zcd := landGiftCost[gift]
		if gift == 2 {
			key := fmt.Sprintf("mapshop:land:%s:%d:%s:%d", accountID, userID, day, gift)
			if err := s.debitYuanbao(ctx, accountID, userID, zcd, key, "land gift"); err != nil {
				return nil, err
			}
		}
		if gift == 1 {
			st.Land.TreasureBw2++
		}
		st.Land.GiftDay = day
		st.Land.GiftType = gift
		st.Land.GiftTotal++
		_ = objID // official keeps objId for employee loyalty; the feature is disabled there too.
		return map[string]any{
			"zcd":               zcd,
			"defaultZhongCheng": 0,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}
