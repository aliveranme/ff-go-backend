package mapshop

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// dreamSkillLimit mirrors the official query: every tbl_dream_reward skill of
// the role. This build has no dream-reward writer, so the list is empty until a
// dream module records skills; the shape is always an array.
func (m *Module) handleDreamRewardSkill(w http.ResponseWriter, r *http.Request) {
	account, user := m.account(r)
	_, st, err := m.service.load(r.Context(), account, user)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	skills := st.Dream.Skills
	if skills == nil {
		skills = []string{}
	}
	m.ok(w, r, skills)
}

func (m *Module) handleSeventhReward(w http.ResponseWriter, r *http.Request) {
	action := int64(1)
	if raw := r.PathValue("action"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			m.fail(w, r, failf(1, "wrong type"))
			return
		}
		action = parsed
	}
	if action != 1 && action != 2 {
		m.fail(w, r, failf(1, "wrong type"))
		return
	}
	account, user := m.account(r)
	data, err := m.service.SeventhReward(r.Context(), account, user, action)
	m.respond(w, r, data, err)
}

// SeventhReward implements WishController::getSeventhWishReward. action=1
// previews Wish::getWishReward; action=2 claims and sets open_mark (which opens
// 应缘). Prayer records are read from the social module's role field because
// the official service keeps them in tbl_wish_record.
//
// Official deviations are documented in doc.go: the qixi activity window has no
// configuration in this build, and the official receiveReward only grants
// currency (items/attributes are returned for the client reward layer).
// Product decision (2026-12-22): keep successful, idempotent claims instead of
// reproducing the official false-flag failure that can credit currency repeatedly.
func (s *Service) SeventhReward(ctx context.Context, accountID string, userID, action int64) (map[string]any, error) {
	if action == 2 {
		out, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (any, error) {
			wishes, total := wishTotals(role)
			if total < 7 {
				return nil, failf(1, "你还没有祈福七次，没有奖励可以领取")
			}
			if st.Seventh.OpenMark == "Y" {
				return map[string]any{"first": false, "open_mark": "Y"}, nil
			}
			reward := s.content.WishReward(wishes)
			for currency, amount := range reward.Currency {
				if amount <= 0 {
					continue
				}
				if currency == "yuanbao" {
					key := fmt.Sprintf("mapshop:seventh:%s:%d:%d", accountID, userID, total)
					if err := s.creditYuanbao(ctx, accountID, userID, amount, key, "seventh wish"); err != nil {
						return nil, err
					}
					continue
				}
				if _, err := role.AddCurrency(currency, amount, 0); err != nil {
					return nil, err
				}
			}
			st.Seventh.OpenMark = "Y"
			return map[string]any{
				"first":     true,
				"shuxing":   nullable(reward.Shuxing),
				"daoju":     nullable(reward.Daoju),
				"currency":  nullable(reward.Currency),
				"open_mark": "Y",
			}, nil
		})
		if err != nil {
			return nil, err
		}
		return out.(map[string]any), nil
	}

	role, st, err := s.load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	wishes, total := wishTotals(role)
	if total < 7 {
		return nil, failf(1, "你还没有祈福七次，没有奖励可以领取")
	}
	if st.Seventh.OpenMark == "Y" {
		return map[string]any{"first": false, "open_mark": "Y"}, nil
	}
	reward := s.content.WishReward(wishes)
	return map[string]any{
		"shuxing":  nullable(reward.Shuxing),
		"daoju":    nullable(reward.Daoju),
		"currency": nullable(reward.Currency),
	}, nil
}

// wishTotals sums wish_val per wish_type and returns the official total_wish.
// social's TotalWish is one-based (first record = 1), matching the official
// Redis hash, so the larger of the record count and the last total is used.
func wishTotals(role *roledata.Role) (map[string]int64, int64) {
	wishes := socialWishes(role)
	sums := make(map[string]int64)
	var total int64
	for _, wish := range wishes {
		if wish.WishType != "" && wish.Value > 0 {
			sums[wish.WishType] += wish.Value
		}
		if wish.TotalWish > total {
			total = wish.TotalWish
		}
	}
	if int64(len(wishes)) > total {
		total = int64(len(wishes))
	}
	return sums, total
}

func nullable(values map[string]int64) any {
	if len(values) == 0 {
		return nil
	}
	return values
}

func (m *Module) handleExtensionRoom(w http.ResponseWriter, r *http.Request) {
	body, err := m.decodeBody(r)
	if err != nil {
		m.fail(w, r, err)
		return
	}
	mid := paramString(body, "mid")
	point, hasPoint, err := paramInt(body, "point")
	if err != nil || !hasPoint || point <= 0 || mid == "" {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	if _, err := strconv.ParseInt(mid, 10, 64); err != nil {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	attr, ok := objectRows(body["attr"])
	if !ok || len(attr) == 0 {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	upload, ok := stringRows(body["upload"])
	if !ok || len(upload) == 0 {
		m.fail(w, r, failf(1, "参数错误"))
		return
	}
	for _, row := range attr {
		if paramString(row, "fjId") == "" {
			m.fail(w, r, failf(1, "属性异常"))
			return
		}
	}
	account, user := m.account(r)
	data, err := m.service.ExtensionRoom(r.Context(), account, user, mid, point, attr, upload)
	m.respond(w, r, data, err)
}

// ExtensionRoom mirrors MapController::extensionRoom / Homeland\Room::extensionRoom:
// validate the client payload, charge yinpiao and persist the new rooms. The
// official controller trusts the client-supplied point; the same contract is
// kept here, with duplicate fjId rejection so a retried request cannot pay for
// and insert the same room twice.
func (s *Service) ExtensionRoom(
	ctx context.Context,
	accountID string,
	userID int64,
	mid string,
	point int64,
	attr []map[string]any,
	upload [][]string,
) (map[string]any, error) {
	out, err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) (any, error) {
		if point <= 0 {
			return nil, failf(1, "参数错误")
		}
		existing := map[string]struct{}{}
		for _, room := range st.Rooms[mid] {
			existing[room.FjID] = struct{}{}
		}
		for _, row := range attr {
			fjID := paramString(row, "fjId")
			if fjID == "" {
				return nil, failf(1, "属性异常")
			}
			if _, dup := existing[fjID]; dup {
				return nil, failf(1, "房间已存在")
			}
			existing[fjID] = struct{}{}
		}
		if _, err := role.SpendCurrency("yinpiao", point); err != nil {
			return nil, failf(1, "少侠，请攒足银票再来吧！")
		}
		now := s.now().Unix()
		for _, row := range attr {
			st.Rooms[mid] = append(st.Rooms[mid], roomRecord{
				FjID:   paramString(row, "fjId"),
				Attr:   row,
				Upload: upload,
				At:     now,
			})
		}
		return map[string]any{"remove_point": point}, nil
	})
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}
