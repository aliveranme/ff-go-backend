package homeland

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"aliveranme.io/ff-go-backend/internal/modules/economy"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
	"aliveranme.io/ff-go-backend/internal/modules/wallet"
)

func nowText(now time.Time) string { return now.Format("2006-01-02 15:04:05") }

func (s *Service) furnitureRecord(f furniture, content *Content) map[string]any {
	item, _ := content.FurnitureByID(f.JJID)
	out := map[string]any{
		"fid":                 f.FID,
		"jjId":                f.JJID,
		"fjId":                f.FjID,
		"itype":               f.IType,
		"iType":               content.ITypeName(f.IType),
		"name":                item.Name,
		"dsc":                 item.DSC,
		"usedsc":              defaultString(item.UseDSC, "无"),
		"useName":             item.UseName,
		"shouqi":              item.Shouqi,
		"shouqitext":          item.ShouqiText,
		"fangzhitext":         item.FangzhiText,
		"usepossible":         item.UsePossible,
		"grade":               item.Grade,
		"value":               "",
		"special":             defaultString(item.Special, "N"),
		"takelimit":           item.TakeLimit,
		"price":               item.Price,
		"type":                "item",
		"subType":             "家具",
		"extra":               f.Extra,
		"conditionAndResults": map[string]any{},
		"paid":                f.Paid,
		"collectible":         !f.Builtin,
	}
	if out["extra"] == nil {
		out["extra"] = map[string]any{}
	}
	return out
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

// PutinFurniture implements putin_furniture. Official MapController requires
// mid/fjId/jjId/ver, checks map ownership, the room and the furniture table,
// and returns the client's version hash. The server does not touch the item
// bag; the client owns that accounting.
func (s *Service) PutinFurniture(ctx context.Context, accountID string, userID int64, mid, roomID, jjID string, extra map[string]any, ver string) (map[string]any, error) {
	if mid == "" || roomID == "" || jjID == "" || ver == "" {
		return nil, failf(1, "参数错误")
	}
	item, ok := s.content.FurnitureByID(jjID)
	if !ok {
		return nil, failf(1, "家具不存在")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "少侠，此副本异常")
		}
		home := st.home(mid)
		if s.effectiveRoomType(role, st, mid, roomID) == "" {
			return failf(1, "房间不存在")
		}
		if !checkVersion(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		extraCopy := map[string]any{}
		for key, value := range extra {
			extraCopy[key] = value
		}
		fid := home.nextFID()
		record := furniture{FID: fid, JJID: jjID, FjID: roomID, IType: item.IType, Extra: extraCopy}
		home.Furniture = append(home.Furniture, record)
		if home.FurnPaid == nil {
			home.FurnPaid = map[string]bool{}
		}
		// false is an explicit player-placed marker: the fixture came from the
		// bag, not from room initial furniture, even when its jjId matches one.
		home.FurnPaid[fid] = false
		stateVer := st.bumpVer()
		result = map[string]any{
			"furn_info": s.furnitureRecord(record, s.content),
			"ver":       stateVer,
		}
		return nil
	})
	if err != nil {
		// 版本不一致时保留 result.ver, 由 respond 转成 errcode -1 + data.ver。
		return result, err
	}
	return result, nil
}

// RemoveFurniture implements remove_furniture. Official only requires
// mid/fid/ver, ownership, existence and the version hash; it does not return
// items or refuse fixed decorations (the client controls that).
func (s *Service) RemoveFurniture(ctx context.Context, accountID string, userID int64, mid, fid, ver string) (map[string]any, error) {
	if mid == "" || fid == "" || ver == "" {
		return nil, failf(1, "参数错误")
	}
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "少侠，此副本异常")
		}
		home := st.home(mid)
		record := home.findFurniture(fid)
		if record == nil {
			return failf(1, "这位少侠房间内暂无此家具")
		}
		// Legacy saves may have lost the builtin flag / furn_builtin entry. Do
		// not let those records fall through as ordinary collectible furniture:
		// a room's neizhiitem with no furn_paid proof is a builtin fixture.
		_, paidKnown := home.FurnPaid[fid]
		if !record.Builtin && !home.FurnBuiltin[fid] && !paidKnown {
			for _, room := range s.houseRooms(role, st, mid) {
				if room.FjID != record.FjID {
					continue
				}
				if containsString(s.builtinItems(room.RoomType), record.JJID) {
					record.Builtin = true
					if home.FurnBuiltin == nil {
						home.FurnBuiltin = map[string]bool{}
					}
					home.FurnBuiltin[fid] = true
				}
				break
			}
		}
		if !checkVersion(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		if record.Builtin || home.FurnBuiltin[fid] {
			if home.BuiltinRemoved == nil {
				home.BuiltinRemoved = map[string]int64{}
			}
			if home.BuiltinRemovedItems == nil {
				home.BuiltinRemovedItems = map[string]int64{}
			}
			now := s.nowUnix()
			home.BuiltinRemoved[fid] = now
			home.BuiltinRemovedItems[record.FjID+"|"+record.JJID] = now
		}
		home.removeFurniture(fid)
		stateVer := st.bumpVer()
		result = map[string]any{"ver": stateVer}
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// UploadFurnitureExtra implements upload_furniture_extra. Only the extra
// object is writable; jjId/fid/itype can never be overridden from the wire.
func (s *Service) UploadFurnitureExtra(ctx context.Context, accountID string, userID int64, mid string, attrs []map[string]any, ver string) (map[string]any, error) {
	mid = strings.TrimSpace(mid)
	if mid == "" {
		return nil, failf(1, "参数错误")
	}
	now := s.nowUnix()
	replay := requestReplayKey("upload_furniture_extra", mid, attrs, strings.TrimSpace(ver))
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "少侠，此副本异常")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		home := st.home(mid)
		updated := 0
		for _, row := range attrs {
			fid := valueString(row["fid"])
			target := home.findFurniture(fid)
			if target == nil {
				continue
			}
			if object, ok := row["attr"].(map[string]any); ok {
				if target.Extra == nil {
					target.Extra = map[string]any{}
				}
				for key, value := range object {
					target.Extra[key] = value
				}
				updated++
			}
		}
		stateVer := st.bumpVer()
		result = map[string]any{"ver": stateVer, "count": updated}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// RevampRoomAttr implements revamp_room_attr. Official verifies ownership,
// the room and accepts only the desc field, then returns an empty success.
// 可选 ver 乐观锁 + 30 秒同请求回放与其它家园写接口一致。
func (s *Service) RevampRoomAttr(ctx context.Context, accountID string, userID int64, mid, roomID string, attr map[string]any, ver string) (map[string]any, error) {
	if mid == "" || roomID == "" || len(attr) == 0 {
		return nil, failf(1, "参数错误")
	}
	desc := valueString(attr["desc"])
	if desc == "" {
		return nil, failf(1, "属性异常")
	}
	now := s.nowUnix()
	replay := requestReplayKey("revamp_room_attr", mid, roomID, attr, strings.TrimSpace(ver))
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "副本异常")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		if s.effectiveRoomType(role, st, mid, roomID) == "" {
			return failf(1, "当前副本不存在此房间")
		}
		room := st.home(mid).room(roomID)
		room.Desc = desc
		room.DSC = desc
		room.Attrs["desc"] = desc
		room.Attrs["dsc"] = desc
		stateVer := st.bumpVer()
		result = map[string]any{"ver": stateVer}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// TransformRoom implements transform_room. Official charges the client's
// point (required, > 0), keeps player furniture, replaces only the room's
// initial furniture and returns remove_point + specialFurn.
func (s *Service) TransformRoom(ctx context.Context, accountID string, userID int64, mid, roomID string, attr map[string]any, point int64, ver string) (map[string]any, error) {
	if mid == "" || roomID == "" || len(attr) == 0 || point <= 0 {
		return nil, failf(1, "参数错误")
	}
	newType := firstNonEmpty(valueString(attr["roomid"]), valueString(attr["roomType"]))
	tpl, ok := s.content.RoomByID(newType)
	if !ok {
		return nil, failf(1, "属性异常")
	}
	now := s.nowUnix()
	replay := requestReplayKey("transform_room", mid, roomID, attr, point, strings.TrimSpace(ver))
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "副本异常")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if s.effectiveRoomType(role, st, mid, roomID) == "" {
			return failf(1, "当前副本不存在此房间")
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		if role.Currency("yinpiao") < point {
			return failf(1, "少侠，请攒足银票再来吧！")
		}
		if err := spendRoleCurrency(role, "yinpiao", point); err != nil {
			return err
		}
		home := st.home(mid)
		room := home.room(roomID)
		room.RoomType = newType
		room.RoomID = newType
		room.RoomName = tpl.DisplayName()
		room.RoomDSC = defaultString(tpl.RoomDSC, tpl.Desc)
		room.Desc = room.RoomDSC
		room.DSC = room.RoomDSC
		room.FurnitureLimit = tpl.FurnitureLimit
		room.Attrs["roomType"] = newType
		room.Attrs["roomid"] = newType
		room.Attrs["roomname"] = room.RoomName
		room.Attrs["roomdsc"] = room.RoomDSC
		room.Attrs["desc"] = room.Desc
		room.Attrs["dsc"] = room.DSC
		room.Attrs["furniturelimit"] = tpl.FurnitureLimit
		// Official removes only isInit=1 furniture from the room.
		kept := make([]furniture, 0, len(home.Furniture))
		for _, record := range home.Furniture {
			if record.FjID == roomID && (record.Builtin || home.FurnBuiltin[record.FID]) {
				delete(home.FurnBuiltin, record.FID)
				delete(home.FurnPaid, record.FID)
				continue
			}
			kept = append(kept, record)
		}
		home.Furniture = kept
		special := make([]map[string]any, 0)
		limit := s.roomLimit(newType)
		for _, jjid := range s.builtinItems(newType) {
			if int64(len(special)) >= limit {
				break
			}
			item, ok := s.content.FurnitureByID(jjid)
			if !ok {
				continue
			}
			// 玩家收起过的内置件不再随房间改造重新铺回。
			if _, removed := home.BuiltinRemovedItems[roomID+"|"+jjid]; removed {
				continue
			}
			fid := home.nextFID()
			record := furniture{FID: fid, JJID: jjid, FjID: roomID, IType: item.IType, Extra: map[string]any{}, Builtin: true}
			home.Furniture = append(home.Furniture, record)
			home.FurnBuiltin[fid] = true
			special = append(special, map[string]any{"fid": fid, "jjId": jjid, "name": item.Name, "extra": map[string]any{}})
		}
		stateVer := st.bumpVer()
		result = map[string]any{"remove_point": point, "specialFurn": special, "ver": stateVer}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func removeFurnitureIn(rows []furniture, roomID string) []furniture {
	out := rows[:0]
	for _, row := range rows {
		if row.FjID != roomID {
			out = append(out, row)
		}
	}
	return out
}

// UpdateHomeAttr implements update_home_attr. Official checks ownership, that
// every fj_update room exists, and charges cost.value in yinpiao. 私服加固:
// 接受可选 ver 乐观锁; cost 按请求币种真扣 (元宝走钱包同事务); pr_update 的
// defaultZhongCheng 一并落库。
func (s *Service) UpdateHomeAttr(ctx context.Context, accountID string, userID int64, mid string, fjUpdate, prUpdate, jjUpdate, cost map[string]any, ver string) (map[string]any, error) {
	if mid == "" {
		return nil, failf(1, "参数错误")
	}
	now := s.nowUnix()
	replay := requestReplayKey("update_home_attr", mid, fjUpdate, prUpdate, jjUpdate, cost, strings.TrimSpace(ver))
	var result map[string]any
	err := s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "副本异常")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		for rid := range fjUpdate {
			if s.effectiveRoomType(role, st, mid, rid) == "" {
				return failf(1, "房间不存在")
			}
		}
		value := int64At(cost, "value", 0)
		if value < 0 {
			return failf(1, "参数有误")
		}
		unit := firstNonEmpty(stringParam(cost, "unit"), "yinpiao")
		if value > 0 {
			if unit == "yuanbao" {
				if err := s.walletDebitInTxKey(ctx, tx.SQL, accountID, userID, value,
					requestReplayKey("homeland-yuanbao", accountID, userID, mid, replay)); err != nil {
					if errors.Is(err, wallet.ErrInsufficientFunds) {
						return failf(1, "少侠，请攒足元宝再来吧！")
					}
					return err
				}
			} else if err := spendRoleCurrency(role, unit, value); err != nil {
				return err
			}
		}
		home := st.home(mid)
		for rid, raw := range fjUpdate {
			update, _ := raw.(map[string]any)
			if strings.EqualFold(valueString(update["isdeleted"]), "Y") {
				room := home.room(rid)
				room.IsDeleted = "Y"
				home.Furniture = removeFurnitureIn(home.Furniture, rid)
				continue
			}
			room := home.room(rid)
			for key, value := range update {
				if key == "isdeleted" {
					continue
				}
				room.Attrs[key] = value
				if key == "desc" {
					room.Desc = valueString(value)
					room.DSC = room.Desc
				}
			}
		}
		for fid, raw := range jjUpdate {
			update, _ := raw.(map[string]any)
			if !strings.EqualFold(valueString(update["isdeleted"]), "Y") {
				continue
			}
			home.removeFurniture(fid)
		}
		for rw, raw := range prUpdate {
			update, _ := raw.(map[string]any)
			fjid := valueString(update["fjId"])
			if fjid != "" {
				home.PrUpdate[rw] = fjid
			}
			employee := st.findEmployeeIn(mid, rw)
			if employee == nil {
				continue
			}
			if fjid != "" {
				employee["fjId"] = fjid
			}
			if rawZC, ok := update["defaultZhongCheng"]; ok {
				if zc, valid := toInt64(rawZC); valid {
					limit := st.loyaltyLimitFor(employee)
					if zc < 0 {
						zc = 0
					}
					if zc > limit {
						zc = limit
					}
					employee["defaultZhongCheng"] = zc
				}
			}
		}
		st.bumpVer()
		result = map[string]any{}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// PushAffair implements push_affair. affair_id 5 (求购) is escrowed and opened;
// every other id is stored as the client sent it.
func (s *Service) PushAffair(ctx context.Context, accountID string, userID int64, mid string, src map[string]any) (map[string]any, error) {
	payload := src
	if nested, ok := src["data"].(map[string]any); ok {
		payload = nested
	}
	affairID, _, _ := intParam(payload, "affair_id")
	if affairID == 0 {
		affairID = 1
	}
	if affairID == 5 {
		av := objectParam(payload, "affair_val")
		dpID := firstNonEmpty(stringParam(av, "dpId"), stringParam(payload, "objId"))
		number, _, _ := intParam(av, "number")
		unit := firstNonEmpty(stringParam(av, "currency"), "yinpiao")
		if unit != "yinpiao" && unit != "yuanbao" {
			unit = "yinpiao"
		}
		if dpID == "" {
			return nil, failf(1, "没有指定要购买的地皮。")
		}
		land, ok := s.content.LandByID(dpID)
		if !ok {
			return nil, failf(1, "没有这块地皮的信息。")
		}
		if number < land.StartPrice {
			return nil, failf(1, "出价不能低于地皮初始价%d银票", land.StartPrice)
		}
		if number > land.StartPrice*askMaxMultiple {
			return nil, failf(1, "出价不能高于底价的%d倍！", askMaxMultiple)
		}
		var result map[string]any
		s.landMu.Lock()
		defer s.landMu.Unlock()
		err := s.updateWithCost(ctx, accountID, userID, unit, number, func(role *roledata.Role, st *state) error {
			resolvedMid := resolveMid(role, mid)
			if !s.ownsHome(role, resolvedMid) {
				return failf(1, "少侠，此副本异常")
			}
			home := st.home(resolvedMid)
			if roleLandID(role, st) == dpID {
				return failf(1, "这块地就是您自己住的，无需求购。")
			}
			if containsString(st.Owned, dpID) {
				return failf(1, "您已经持有这块地的地契了。")
			}
			if home.Asks[dpID] != nil {
				return failf(1, "您已求购该地皮，请先处理求购结果。")
			}
			who := landRole{accountID: accountID, userID: userID}
			market, err := s.readLandMarket(ctx, who, role, st)
			if err != nil {
				return err
			}
			if !market.available(dpID) {
				return failf(1, "该地皮暂不可求购。")
			}
			for _, saved := range st.Bids {
				entry := market.bidResult(who, saved)
				if entry != nil && !entry.Claimed && (entry.BidState == 1 || entry.BidState == 2) {
					return failf(1, "您的竞价未结束，请等待结束重试")
				}
			}
			if unit != "yuanbao" {
				if err := spendRoleCurrency(role, unit, number); err != nil {
					return err
				}
			}
			buyer := strconv.FormatInt(userID, 10)
			now := s.now()
			aid := home.nextAffairID()
			av := map[string]any{
				"dpId":      dpID,
				"location":  stringParam(av, "location"),
				"number":    number,
				"currency":  unit,
				"from_name": stringParam(av, "from_name"),
				"name":      s.askOwnerName(dpID),
			}
			home.Affairs = append(home.Affairs, &affair{
				ID:          aid,
				AffairID:    5,
				BizType:     int64At(payload, "biz_type", 1),
				FromID:      buyer,
				AffairVal:   av,
				ObjID:       dpID,
				IsLocal:     0,
				State:       0,
				CreateTime:  nowText(now),
				ExpiredTime: nowText(now.Add(askWindow * time.Second)),
			})
			home.Asks[dpID] = &ask{
				DPID:       dpID,
				Number:     number,
				Unit:       unit,
				Aid:        aid,
				FromID:     buyer,
				FromName:   stringParam(av, "from_name"),
				Location:   stringParam(av, "location"),
				Owner:      s.askOwnerName(dpID),
				CreateTime: now.Unix(),
				Deadline:   now.Add(askWindow * time.Second).Unix(),
				State:      0,
			}
			ver := st.bumpVer()
			result = map[string]any{"ver": ver, "id": aid, "dpId": dpID}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return result, nil
	}

	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		home := st.home(resolveMid(role, mid))
		row := &affair{
			ID:         home.nextAffairID(),
			AffairID:   affairID,
			BizType:    int64At(payload, "biz_type", 1),
			FromID:     stringParam(payload, "from_id"),
			AffairVal:  objectParam(payload, "affair_val"),
			ObjID:      stringParam(payload, "objId"),
			UserID:     firstNonEmpty(stringParam(payload, "userid"), role.String("userid")),
			IsRead:     int64At(payload, "is_read", 0),
			IsHandle:   int64At(payload, "is_handle", 0),
			IsLocal:    int64At(payload, "is_local", 0),
			State:      int64At(payload, "state", 0),
			CreateTime: nowText(s.now()),
		}
		if expired := stringParam(payload, "expired_time"); expired != "" {
			row.ExpiredTime = expired
		}
		home.Affairs = append(home.Affairs, row)
		ver := st.bumpVer()
		result = map[string]any{"id": row.ID, "ver": ver}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func int64At(body map[string]any, key string, fallback int64) int64 {
	if n, ok := toInt64(body[key]); ok {
		return n
	}
	return fallback
}

func (s *Service) askOwnerName(dpID string) string {
	if land, ok := s.content.LandByID(dpID); ok && land.Place != "" {
		return land.Place + "乡绅"
	}
	return "本地乡绅"
}

// ProcessAffair implements process_affair.
func (s *Service) ProcessAffair(ctx context.Context, accountID string, userID int64, mid string, aid int64, dealType string, processType *int64) (map[string]any, error) {
	dealType = strings.TrimSpace(dealType)
	if dealType != "read" && dealType != "process" {
		return nil, failf(1, "wrong type")
	}
	s.landMu.Lock()
	defer s.landMu.Unlock()

	var result map[string]any
	var failure error
	var refundYinpiao int64
	var refundCurrency bool
	err := s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		resolvedMid := resolveMid(role, mid)
		home := st.home(resolvedMid)
		hit := home.findAffair(aid)
		if hit == nil {
			return failf(1, "没有这条事务")
		}
		if dealType == "read" {
			hit.IsRead = 1
			ver := st.bumpVer()
			result = map[string]any{"ver": ver, "id": aid}
			return nil
		}
		if hit.AffairID == 5 {
			dpID := stringParam(hit.AffairVal, "dpId")
			entry := home.Asks[dpID]
			me := strconv.FormatInt(userID, 10)
			if entry == nil || entry.Aid != aid || entry.FromID != me || hit.FromID != me {
				return failf(1, "没有这条求购事务")
			}
			pt := int64(-1)
			if processType != nil {
				pt = *processType
			}
			if pt == 1 {
				who := landRole{accountID: accountID, userID: userID}
				market, err := s.readLandMarket(ctx, who, role, st)
				if err != nil {
					return err
				}
				s.settleAsks(st, home, market)
				if hit.State != 1 {
					failure = failf(1, "求购尚未成功，暂时不能领取地契。")
					return nil
				}
				s.claimAsk(st, home, entry, hit)
				ver := st.bumpVer()
				result = map[string]any{"ver": ver, "id": aid, "dpId": dpID}
				return nil
			}
			if pt == 0 || pt == 2 {
				if hit.State == 1 || entry.State == 1 {
					return failf(1, "对方已经接受求购请求，无法终止交易！")
				}
				back, unit := entry.Number, entry.Unit
				if unit == "yuanbao" {
					// 角色档删除托管与钱包退款在同一个 SQLite 事务里,
					// 任何失败都会整体回滚, 重试仍能处理这条求购。
					if s.ledger == nil {
						return errors.New("homeland: wallet ledger is unavailable")
					}
					credit, err := s.ledger.CreditInTx(ctx, tx.SQL, wallet.Entry{
						IdempotencyKey: s.idempotencyKey(accountID, userID, "ask-refund"),
						AccountID:      accountID,
						RoleID:         roleBucket(userID),
						Currency:       "yuanbao",
						Amount:         back,
						Reference:      "homeland-ask-refund",
					})
					if err != nil {
						return err
					}
					// Ledger 会把超过 MaxValue 的入账截断为更小的 Delta;
					// 少退一分钱也必须回滚, 否则托管被删而退款缩水。
					if err := checkCreditDelta(credit, back); err != nil {
						return err
					}
				} else if _, err := role.AddCurrency(unit, back, 0); err != nil {
					return err
				}
				home.removeAffair(hit)
				delete(home.Asks, dpID)
				ver := st.bumpVer()
				refundCurrency = true
				refundYinpiao = role.Currency("yinpiao")
				result = map[string]any{
					"ver": ver, "id": aid, "number": back, "unit": unit,
				}
				return nil
			}
			hit.IsRead = 1
			ver := st.bumpVer()
			result = map[string]any{"ver": ver, "id": aid, "state": hit.State}
			return nil
		}
		if hit.AffairID == 2 {
			av := hit.AffairVal
			unit := "yinpiao" // 单机无元宝来源: 地税统一按银票 (官方 PHP 为 yuanbao, 单机适配扩展)
			days := dateDaysBetween(int64At(av, "pay_time", 0), s.nowUnix())
			cost := int64At(av, "pay_base", 0) * days
			if cost > 0 {
				if unit == "yuanbao" {
					if err := s.debitYuanbaoInTx(ctx, tx.SQL, accountID, userID, cost); err != nil {
						return err
					}
				} else if err := spendRoleCurrency(role, unit, cost); err != nil {
					return failf(1, "银票不足")
				}
			}
			if st.OnLand != nil {
				st.OnLand.MovedAt = s.nowUnix()
			}
			home.removeAffair(hit)
			ver := st.bumpVer()
			location := ""
			if st.OnLand != nil {
				location = st.OnLand.Location
			}
			result = map[string]any{"ver": ver, "data": location}
			return nil
		}
		if hit.AffairID == 3 || hit.AffairID == 4 {
			if _, err := s.paySalaries(ctx, tx, accountID, userID, resolvedMid, role, st, home, []int64{aid}, false); err != nil {
				return err
			}
			ver := st.bumpVer()
			result = map[string]any{"ver": ver, "id": aid}
			return nil
		}
		hit.IsRead = 1
		home.removeAffair(hit)
		ver := st.bumpVer()
		result = map[string]any{"ver": ver, "id": aid}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if refundCurrency && result != nil {
		yuanbao, _ := s.yuanbaoBalance(ctx, accountID, userID)
		result["currency"] = map[string]any{"yinpiao": refundYinpiao, "yuanbao": yuanbao}
	}
	return result, failure
}

func (h *homeState) findAffair(id int64) *affair {
	for _, row := range h.Affairs {
		if row != nil && row.ID == id {
			return row
		}
	}
	return nil
}

func (h *homeState) removeAffair(target *affair) {
	out := h.Affairs[:0]
	for _, row := range h.Affairs {
		if row != target {
			out = append(out, row)
		}
	}
	h.Affairs = out
}

// settleAsks resolves local purchase offers against current plot availability.
func (s *Service) settleAsks(st *state, home *homeState, market *landMarket) {
	settled := 0
	for dpID, entry := range home.Asks {
		if entry == nil || entry.Deadline > market.now {
			continue
		}
		land, exists := s.content.LandByID(dpID)
		accept := exists && entry.Number >= land.StartPrice && entry.Number <= land.StartPrice*askMaxMultiple && market.available(dpID)
		if entry.Settled && (entry.State == 2 || accept) {
			continue
		}
		entry.Settled = true
		entry.State = 2
		if accept {
			entry.State = 1
		}
		for _, row := range home.Affairs {
			if row != nil && row.ID == entry.Aid {
				row.State = entry.State
				row.IsRead = 0
				break
			}
		}
		settled++
	}
	if settled > 0 {
		st.bumpVer()
	}
}

func (s *Service) claimAsk(st *state, home *homeState, entry *ask, target *affair) {
	dpID := entry.DPID
	if dpID != "" && !containsString(st.Owned, dpID) {
		st.Owned = append(st.Owned, dpID)
	}
	home.Affairs = append(home.Affairs, &affair{
		ID:         home.nextAffairID(),
		AffairID:   11,
		BizType:    1,
		AffairVal:  map[string]any{"dpId": dpID, "number": entry.Number, "from_name": entry.FromName, "name": entry.Owner},
		ObjID:      dpID,
		CreateTime: nowText(s.now()),
	})
	if target != nil {
		home.removeAffair(target)
	}
	delete(home.Asks, dpID)
	st.Events = append(st.Events, map[string]any{
		"t": s.nowUnix(), "dpId": dpID, "by": "ask", "price": entry.Number, "uid": entry.FromID,
	})
	if len(st.Events) > 40 {
		st.Events = st.Events[len(st.Events)-40:]
	}
}

// checkCreditDelta rejects a credit that was capped or replayed instead of
// adding exactly the escrowed amount.
func checkCreditDelta(result wallet.Result, amount int64) error {
	if result.Replayed || result.Delta != amount {
		return errors.New("homeland: yuanbao refund was truncated by wallet limit")
	}
	return nil
}

// ProcessPayAffairs implements process_pay_affairs. Official charges both
// yinpiao and yuanbao, adds loyalty, clears naoshi and removes the affairs.
func (s *Service) ProcessPayAffairs(ctx context.Context, accountID string, userID int64, mid string, aids []int64) (map[string]any, error) {
	if len(aids) == 0 {
		return nil, failf(1, "参数异常")
	}
	var result map[string]any
	err := s.updateTx(ctx, accountID, userID, func(tx *roledata.Transaction, role *roledata.Role, st *state) error {
		resolvedMid := resolveMid(role, mid)
		home := st.home(resolvedMid)
		costs, err := s.paySalaries(ctx, tx, accountID, userID, resolvedMid, role, st, home, aids, true)
		if err != nil {
			return err
		}
		st.bumpVer()
		result = map[string]any{"cost_yinpiao": costs["yinpiao"], "cost_yuanbao": costs["yuanbao"]}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// paySalaries settles the given affair ids inside the current role transaction.
// capDays 对应官方两条路径的差异: processPayAffairs 把欠薪天数截到 30 天,
// 单条 process_affair 的 payCost 不截断。
func (s *Service) paySalaries(ctx context.Context, tx *roledata.Transaction, accountID string, userID int64, mid string, role *roledata.Role, st *state, home *homeState, aids []int64, capDays bool) (map[string]int64, error) {
	wanted := make(map[int64]struct{}, len(aids))
	for _, aid := range aids {
		wanted[aid] = struct{}{}
	}
	now := s.nowUnix()
	type settlement struct {
		employee map[string]any
		row      *affair
		wage     int64
		unit     string
	}
	pending := make([]settlement, 0)
	costs := map[string]int64{"yinpiao": 0, "yuanbao": 0}
	for _, row := range home.Affairs {
		if row == nil {
			continue
		}
		if _, ok := wanted[row.ID]; !ok || (row.AffairID != 3 && row.AffairID != 4) {
			continue
		}
		av := row.AffairVal
		rw := stringParam(av, "rwId")
		employee := st.findEmployeeIn(mid, rw)
		if employee == nil {
			return nil, failf(1, "仆人不存在")
		}
		// 官方 processPayAffairs 用人物当前 pay_base, 不用事务里的旧快照。
		unit := empString(employee, "price_unit")
		if unit != "yinpiao" && unit != "yuanbao" {
			unit = firstNonEmpty(stringParam(av, "pay_unit"), "yinpiao")
		}
		wage, baseUnit := s.dailyWage(employee)
		unit = baseUnit
		payTime, _ := toInt64(employee["pay_time"])
		if payTime <= 0 {
			payTime = int64At(av, "pay_time", 0)
		}
		days := dateDaysBetween(payTime, now)
		if capDays && days > 30 {
			days = 30
		}
		costs[unit] += days * wage
		pending = append(pending, settlement{employee: employee, row: row, wage: wage, unit: unit})
	}
	if costs["yuanbao"] > 0 {
		if s.ledger == nil {
			return nil, failf(1, "元宝不足，发薪失败")
		}
		balance, err := s.ledger.BalanceInTx(ctx, tx.SQL, accountID, roleBucket(userID), "yuanbao")
		if err != nil {
			return nil, err
		}
		if balance < costs["yuanbao"] {
			if costs["yinpiao"] > 0 && role.Currency("yinpiao") < costs["yinpiao"] {
				return nil, failf(1, "元宝和银票不足，发薪失败")
			}
			return nil, failf(1, "元宝不足，发薪失败")
		}
	}
	if costs["yinpiao"] > 0 && role.Currency("yinpiao") < costs["yinpiao"] {
		return nil, failf(1, "银票不足，发薪失败")
	}
	if costs["yinpiao"] > 0 {
		if err := spendRoleCurrency(role, "yinpiao", costs["yinpiao"]); err != nil {
			return nil, err
		}
	}
	if costs["yuanbao"] > 0 {
		if err := s.walletDebitInTx(ctx, tx.SQL, accountID, userID, costs["yuanbao"]); err != nil {
			if errors.Is(err, wallet.ErrInsufficientFunds) {
				return nil, failf(1, "元宝不足，发薪失败")
			}
			return nil, err
		}
	}
	for _, item := range pending {
		add := int64(fidelityLevel(float64(empInt(item.employee, "defaultZhongCheng")))+1)*10 + randomInt64(5, 15)
		target := math.Min(float64(st.loyaltyLimitFor(item.employee)), float64(empInt(item.employee, "defaultZhongCheng")+add))
		item.employee["defaultZhongCheng"] = int64(target)
		item.employee["pay_time"] = now
		extra, _ := item.employee["extra"].(map[string]any)
		if extra == nil {
			extra = map[string]any{}
			item.employee["extra"] = extra
		}
		extra["naoshi"] = int64(0)
		if empString(item.employee, "jobType") == "menke001" {
			extra["stay_room_time"] = now
		}
		home.removeAffair(item.row)
	}
	return costs, nil
}

// AffairList implements get_affair_list/{limit}. The data value is a JSON
// array because the client sorts and iterates it directly.
func (s *Service) AffairList(ctx context.Context, accountID string, userID int64, mid string, limit, bizType int64) ([]any, error) {
	s.landMu.Lock()
	defer s.landMu.Unlock()

	var rows []any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		resolvedMid := resolveMid(role, mid)
		home := st.home(resolvedMid)
		if len(home.Asks) > 0 {
			who := landRole{accountID: accountID, userID: userID}
			market, err := s.readLandMarket(ctx, who, role, st)
			if err != nil {
				return err
			}
			s.settleAsks(st, home, market)
		}
		s.pushDefaultAffairs(st, home, resolvedMid)
		if limit <= 0 {
			limit = 20
		}
		selected := selectAffairs(home.Affairs, bizType, limit, userID)
		rows = make([]any, 0, len(selected))
		for index, row := range selected {
			rows = append(rows, s.affairRow(row, index))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// selectAffairs 复刻官方 HomelandController::getAffairList →
// Affair::getAffairList: biz_type=3 只回信箱 (20 条, 时间倒序); 其它请求先取
// 功能类 (biz_type=1, 按 affair_id/create_time 升序), 余下名额依次补我发起的
// 求购 (affair_id=5, state 0/1/2, 时间倒序) 与显示类 (biz_type=2, 时间倒序)。
func selectAffairs(all []*affair, bizType, limit, userID int64) []*affair {
	if bizType == 3 {
		mailbox := make([]*affair, 0)
		for _, row := range all {
			if row != nil && row.BizType == 3 {
				mailbox = append(mailbox, row)
			}
		}
		sortByCreateTimeDesc(mailbox)
		if len(mailbox) > 20 {
			mailbox = mailbox[:20]
		}
		return mailbox
	}
	if limit <= 0 {
		limit = 20
	}
	// 私服修复: 功能类事务中未读/待办的全量返回, 只有已读的旧事务参与 limit
	// 裁剪, 避免发薪事务把求购、拜访、闯门、拜年等挤出列表。
	active := make([]*affair, 0, len(all))
	stale := make([]*affair, 0, len(all))
	for _, row := range all {
		if row == nil || row.BizType != 1 {
			continue
		}
		if row.IsRead == 0 || row.IsHandle == 0 {
			active = append(active, row)
		} else {
			stale = append(stale, row)
		}
	}
	sortAffairs(active)
	sortAffairs(stale)
	selected := make([]*affair, 0, len(all))
	selected = append(selected, active...)
	remaining := limit - int64(len(selected))
	if remaining > 0 && len(stale) > 0 {
		if int64(len(stale)) > remaining {
			stale = stale[:remaining]
		}
		selected = append(selected, stale...)
		remaining -= int64(len(stale))
	} else if remaining < 0 {
		remaining = 0
	}
	me := strconv.FormatInt(userID, 10)
	myBuy := make([]*affair, 0)
	for _, row := range all {
		if row != nil && row.AffairID == 5 && row.FromID == me &&
			(row.State == 0 || row.State == 1 || row.State == 2) {
			myBuy = append(myBuy, row)
		}
	}
	sortByCreateTimeDesc(myBuy)
	if remaining > 0 {
		if int64(len(myBuy)) > remaining {
			myBuy = myBuy[:remaining]
		}
		selected = append(selected, myBuy...)
		remaining -= int64(len(myBuy))
	}
	if remaining > 0 {
		display := make([]*affair, 0)
		for _, row := range all {
			if row != nil && row.BizType == 2 {
				display = append(display, row)
			}
		}
		sortByCreateTimeDesc(display)
		if int64(len(display)) > remaining {
			display = display[:remaining]
		}
		selected = append(selected, display...)
	}
	return selected
}

func sortByCreateTimeDesc(rows []*affair) {
	slices.SortStableFunc(rows, func(a, b *affair) int {
		return cmp.Compare(b.CreateTime, a.CreateTime)
	})
}

func sortAffairs(rows []*affair) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0; j-- {
			a, b := rows[j-1], rows[j]
			if a.AffairID < b.AffairID || (a.AffairID == b.AffairID && a.CreateTime <= b.CreateTime) {
				break
			}
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}

func (s *Service) affairRow(row *affair, index int) map[string]any {
	av := row.AffairVal
	if av == nil {
		av = map[string]any{}
	}
	out := map[string]any{
		"id":           row.ID,
		"affair_id":    row.AffairID,
		"biz_type":     row.BizType,
		"from_id":      row.FromID,
		"affair_val":   av,
		"is_read":      row.IsRead,
		"is_handle":    row.IsHandle,
		"is_local":     row.IsLocal,
		"create_time":  defaultString(row.CreateTime, nowText(s.now())),
		"expired_time": defaultString(row.ExpiredTime, nowText(s.now().Add(48*time.Hour))),
		"count":        "",
		"objId":        row.ObjID,
		"text":         s.affairText(row),
	}
	if row.AffairID == 5 {
		out["state"] = row.State
	}
	if row.AffairID == 3 || row.AffairID == 4 || row.AffairID == 14 {
		if _, ok := av["rwId"]; !ok {
			av["rwId"] = ""
		}
	}
	return out
}

func (s *Service) affairText(row *affair) string {
	av := row.AffairVal
	days := daysSince(av["pay_time"], s.nowUnix())
	unit := currencyName(firstNonEmpty(stringParam(av, "pay_unit"), "yinpiao"))
	switch row.AffairID {
	case 1:
		return "管家：#ch#，我们的房屋已经可以进行扩建了，不知您意下如何？"
	case 2:
		return fmt.Sprintf("管家：#ch#，咱这已是%d天未缴地税了，如今已是欠下了%d%s，若是连续15日未缴地税，这土地只怕要被收回了。",
			days, int64At(av, "pay_base", 0)*days, unit)
	case 3, 4:
		cost := int64At(av, "pay_base", 0) * minInt64(days, 30)
		return fmt.Sprintf("管家：#ch#，%s入住我们家已有%d日了，薪资尚未发放，是否现在就发薪？现在发的话，需要发薪%d%s（欠薪太多，会导致仆人闹事甚至离开）",
			defaultString(stringParam(av, "name"), "仆人"), days, cost, unit)
	case 5:
		return fmt.Sprintf("管家：#ch#，%s出%d银票想要购买咱这块土地，您看，要不要答应？",
			defaultString(stringParam(av, "from_name"), "有人"), int64At(av, "number", 0))
	case 6:
		return fmt.Sprintf("管家：#ch#，今日%s携邀请函来拜访了您。", defaultString(stringParam(av, "from_name"), "有人"))
	case 7:
		return fmt.Sprintf("管家：#ch#，您不在家的时候，%s来闯门了。", defaultString(stringParam(av, "from_name"), "有人"))
	case 8:
		return fmt.Sprintf("这是%s给你发的一份邀请函。", defaultString(stringParam(av, "from_name"), "有人"))
	case 9:
		return fmt.Sprintf("管家：#ch#，您的%s，因为您未及时发放薪水，已经离开了。", defaultString(stringParam(av, "name"), "仆人"))
	case 10:
		return fmt.Sprintf("管家：#ch#，由于您已15天未缴纳地税，您的土地已被官府收回了，我们搬至了%s。",
			defaultString(stringParam(av, "location"), "别处"))
	case 11:
		return fmt.Sprintf("管家：#ch#，您已经答应了%s的%d银票出价请求，如今这块土地已经转让给%s了。",
			defaultString(stringParam(av, "from_name"), "对方"), int64At(av, "number", 0),
			defaultString(stringParam(av, "from_name"), "对方"))
	case 12:
		n := int64At(av, "number", 0)
		if n == 0 {
			return fmt.Sprintf("管家：您的门客%s因不耐寂寞，已是独自一人云游四方去了。", defaultString(stringParam(av, "name"), "门客"))
		}
		return fmt.Sprintf("管家：您的门客%s因不耐寂寞，已是独自一人云游四方去了，临走之际将%d/%s的薪资退还给了您。",
			defaultString(stringParam(av, "name"), "门客"), n, unit)
	case 13:
		return fmt.Sprintf("管家：#ch#，%s特意前来登门拜年，并留下一份厚礼。", defaultString(stringParam(av, "from_name"), "有人"))
	case 14:
		nm := defaultString(stringParam(av, "name"), "门客")
		return fmt.Sprintf("管家：#ch#，%s入住宅府已有%d日，但近些时日%s似乎无事可做，此刻是否派遣%s去做一些事情？",
			nm, days, nm, nm)
	}
	return defaultString(stringParam(av, "text"), "管家：#ch#，府中有一件事需要您定夺。")
}

// pushDefaultAffairs fills the land-tax and salary panels from real state.
func (s *Service) pushDefaultAffairs(st *state, home *homeState, mid string) {
	now := s.nowUnix()
	var taxAffairs []*affair
	for _, row := range home.Affairs {
		if row != nil && row.AffairID == 2 {
			taxAffairs = append(taxAffairs, row)
		}
	}
	currentCost := int64(0)
	payTime := int64(0)
	if st.OnLand != nil {
		payTime = st.OnLand.MovedAt
		if land, ok := s.content.LandByID(st.OnLand.DPID); ok {
			currentCost = land.Cost
		}
	}
	for _, row := range taxAffairs {
		av := row.AffairVal
		if currentCost > 0 {
			av["pay_base"] = currentCost
		}
		av["pay_unit"] = "yinpiao"
		av["pay_time"] = payTime
	}
	// Official pushes the land-tax affair after five unpaid days.
	if len(taxAffairs) == 0 && payTime > 0 && dateDaysBetween(payTime, now) >= 5 {
		home.Affairs = append(home.Affairs, &affair{
			ID:       home.nextAffairID(),
			AffairID: 2,
			BizType:  1,
			AffairVal: map[string]any{
				"pay_base": currentCost, "pay_unit": "yinpiao",
				"pay_time": payTime, "expired_day": int64(15),
			},
			ObjID: mid,
		})
	}
	s.syncSalaryAffairs(st, home, mid)
}

func (s *Service) syncSalaryAffairs(st *state, home *homeState, mid string) {
	now := s.nowUnix()
	alive := map[string]struct{}{}
	for _, employee := range st.employeesForMid(mid) {
		wage, _ := s.dailyWage(employee)
		if wage > 0 {
			alive[empString(employee, "rwId")] = struct{}{}
		}
	}
	keep := make([]*affair, 0, len(home.Affairs))
	for _, row := range home.Affairs {
		if row == nil || (row.AffairID != 3 && row.AffairID != 4) {
			keep = append(keep, row)
			continue
		}
		if _, ok := alive[stringParam(row.AffairVal, "rwId")]; ok {
			keep = append(keep, row)
		}
	}
	home.Affairs = keep
	have := map[string]struct{}{}
	for _, row := range home.Affairs {
		if row != nil && (row.AffairID == 3 || row.AffairID == 4) {
			have[stringParam(row.AffairVal, "rwId")] = struct{}{}
		}
	}
	for _, employee := range st.employeesForMid(mid) {
		wage, unit := s.dailyWage(employee)
		if wage <= 0 {
			continue
		}
		rw := empString(employee, "rwId")
		if _, ok := have[rw]; ok {
			continue
		}
		last, _ := toInt64(employee["pay_time"])
		if last == 0 {
			last, _ = toInt64(home.Paid[rw])
		}
		if last == 0 {
			last = now
			employee["pay_time"] = now
		}
		// Official pushPersonPayAffair waits seven days after the last payment.
		if now-last < 7*86400 {
			continue
		}
		affairID := int64(3)
		if empString(employee, "jobType") == "menke001" {
			affairID = 4
		}
		home.Affairs = append(home.Affairs, &affair{
			ID:       home.nextAffairID(),
			AffairID: affairID,
			BizType:  1,
			AffairVal: map[string]any{
				"rwId": rw, "name": empString(employee, "name"),
				"pay_base": wage, "pay_unit": unit, "pay_time": last,
			},
			ObjID: mid,
		})
	}
}

// dailyWage 读门客当前 pay_base (官方 ShenshiReward::halfPayCost 只改这里,
// getHomelandCost / processPayAffairs 都从 pay_base 取值)。
func (s *Service) dailyWage(employee map[string]any) (int64, string) {
	if empString(employee, "jobType") == "guanjia001" {
		return 0, "yinpiao"
	}
	base := payBaseOf(employee)
	unit := valueString(base["unit"])
	if unit != "yinpiao" && unit != "yuanbao" {
		unit = "yinpiao"
	}
	wage, _ := toInt64(base["val"])
	if wage <= 0 {
		return 0, unit
	}
	return wage, unit
}

// RestoreUserMap implements restore_user_map (Map::getRestoreHomePoint = 10000).
func (s *Service) RestoreUserMap(ctx context.Context, accountID string, userID int64, mid, ver string) (map[string]any, error) {
	if mid == "" {
		return nil, failf(1, "参数错误")
	}
	const restorePoint = 10000
	now := s.nowUnix()
	replay := requestReplayKey("restore_user_map", mid, strings.TrimSpace(ver))
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "少侠，此副本异常")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		if role.Currency("yinpiao") < restorePoint {
			return failf(1, "少侠，请攒足银票再来吧！")
		}
		if err := spendRoleCurrency(role, "yinpiao", restorePoint); err != nil {
			return err
		}
		home := st.home(mid)
		// 官方 restoreMap → disposeMap: 重建房间与初始家具, 非初始家具保留
		// 并挪到大门, 人物按职业重新分配; 不触碰事务列表、求购托管和地皮。
		layout, ok := s.content.House(roleFQID(role))
		if !ok {
			layout, ok = s.content.House(defaultFqID)
		}
		door := layoutDoor(layout)
		if door == "" && len(layout.Rooms) > 0 {
			door = layout.Rooms[0].FjID
		}
		kept := make([]furniture, 0, len(home.Furniture))
		for _, record := range home.Furniture {
			if record.Builtin || home.FurnBuiltin[record.FID] {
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
		home.FurnBuiltin = map[string]bool{}
		home.BuiltinRemoved = map[string]int64{}
		home.BuiltinRemovedItems = map[string]int64{}
		home.MapExtra = map[string]any{}
		if ok {
			s.assignEmployees(st, layout, door)
			s.seedBuiltinFurniture(home, layout)
		}
		stateVer := st.bumpVer()
		result = map[string]any{"remove_point": restorePoint, "ver": stateVer}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// UploadMapExtra implements upload_map_extra. 私服加固: 按 home.json 的大门
// doorcost / 对联 cost 服务端算价并校验 id, 不再采信客户端上行 point; 接受
// 可选 ver 乐观锁与 30 秒重试幂等。
func (s *Service) UploadMapExtra(ctx context.Context, accountID string, userID int64, mid string, attr map[string]any, point int64, ver string) (map[string]any, error) {
	if mid == "" || len(attr) == 0 || point < 0 {
		return nil, failf(1, "参数错误")
	}
	// 先按表价结算并拒绝未知项。
	var cost int64
	hasPriced := false
	for key, value := range attr {
		switch key {
		case "doorId":
			hasPriced = true
			doorID := strings.TrimSpace(valueString(value))
			door, ok := s.content.DoorByID(doorID)
			if !ok || doorID == "" || door.Cost <= 0 {
				return nil, failf(1, "属性异常")
			}
			cost += door.Cost
		case "couplet":
			hasPriced = true
			coupletID := strings.TrimSpace(valueString(value))
			couplet, ok := s.content.CoupletByID(coupletID)
			if !ok || coupletID == "" || couplet.Cost <= 0 {
				return nil, failf(1, "属性异常")
			}
			cost += couplet.Cost
		case "collectScore":
			// 藏衣阁/悬兵洞收藏评分, 免费。
		default:
			return nil, failf(1, "属性异常")
		}
	}
	if hasPriced && cost <= 0 {
		return nil, failf(1, "属性异常")
	}
	now := s.nowUnix()
	replay := requestReplayKey("upload_map_extra", mid, attr, strings.TrimSpace(ver))
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		if !s.ownsHome(role, mid) {
			return failf(1, "少侠，此副本异常")
		}
		if cached := st.lookupReplay(replay, now); cached != nil {
			result = cached
			return nil
		}
		if !checkVersionParam(ver, st) {
			result = map[string]any{"ver": st.Ver}
			return failf(-1, "版本不一致")
		}
		if role.Currency("yinpiao") < cost {
			return failf(1, "少侠，请攒足银票再来吧！")
		}
		if err := spendRoleCurrency(role, "yinpiao", cost); err != nil {
			return err
		}
		home := st.home(mid)
		for key, value := range attr {
			home.MapExtra[key] = value
		}
		stateVer := st.bumpVer()
		result = map[string]any{"remove_point": cost, "ver": stateVer}
		st.rememberReplay(replay, now, result)
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

// ClientData implements get_client_data (悬兵洞 / 藏衣阁).
//
// 官方新版客户端把 xuanbingdong/cangyige 映射到仓库账; 本仓库的仓库唯一真源是
// economy 的 `_economy.warehouse` (beput_ckitems/outgoing_ckitems/del_ckitems
// 与 shop get_ckitems_list 同账)。其它客户端数据类型仍投影 _homeland.storage。
func (s *Service) ClientData(ctx context.Context, accountID string, userID int64, storageType string, offset int64) (map[string]any, error) {
	storageType = strings.TrimSpace(storageType)
	if storageType == "xuanbingdong" || storageType == "cangyige" {
		if s.economy != nil {
			items, ver, err := s.economy.WarehouseView(ctx, accountID, userID, storageType)
			if err != nil {
				return nil, err
			}
			return warehouseClientData(storageType, items, ver, offset), nil
		}
	}
	role, err := s.readRole(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	rows := st.Storage[storageType]
	items := map[string]any{}
	for index, row := range rows {
		if row.ItemID == "" {
			continue
		}
		key := row.WebID
		if key == "" {
			key = strconv.Itoa(index + 1)
		}
		items[key] = map[string]any{
			"itemId": row.ItemID,
			"info":   nullableObject(row.Info),
		}
	}
	return map[string]any{
		"flag": 1, "item": items, "type": storageType, "count": len(items), "offset": offset,
	}, nil
}

func warehouseClientData(storageType string, items []economy.WarehouseItem, ver, offset int64) map[string]any {
	rows := make([]any, 0, len(items))
	byKey := map[string]any{}
	for index, item := range items {
		updated := item.UpdateTime
		row := map[string]any{
			"itemId": item.ItemID, "total": item.Total, "update_time": updated,
		}
		rows = append(rows, row)
		byKey[strconv.Itoa(index+1)] = map[string]any{
			"itemId": item.ItemID, "info": nil,
		}
	}
	return map[string]any{
		"flag": 1, "item": byKey, "list": rows, "ver": ver,
		"type": storageType, "count": len(rows), "offset": offset,
	}
}

func nullableObject(value map[string]any) any {
	if len(value) == 0 {
		return nil
	}
	return value
}

// UploadClientData implements upload_client_data: register a stored weapon or
// collection item and return its web_id (the client reads data.id).
//
// 与 get_client_data / get_ckitems_list_by_uid / shop get_ckitems_list 共用
// economy 唯一仓库账 `_economy.warehouse`（不再写 legacy _homeland.storage）。
func (s *Service) UploadClientData(ctx context.Context, accountID string, userID int64, storageType string, data map[string]any) (map[string]any, error) {
	storageType = strings.TrimSpace(storageType)
	if storageType != "xuanbingdong" && storageType != "cangyige" {
		return nil, failf(1, "暂时无法存入这里。")
	}
	itemID := stringParam(data, "itemId")
	if itemID == "" {
		return nil, failf(1, "没有要存入的物品。")
	}
	info := objectParam(data, "info")
	infoJSON := ""
	if len(info) > 0 {
		if raw, err := json.Marshal(info); err == nil {
			infoJSON = string(raw)
		}
	}
	if s.economy != nil {
		imported, err := s.economy.ImportWarehouseItem(ctx, accountID, userID, storageType, itemID, infoJSON)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"id": imported.ID, "itemId": itemID, "ver": imported.Ver, "dataVer": imported.DataVer,
		}, nil
	}
	// economy 未注入时（独立单元测试）仍保留旧 storage 写入口，保证契约可用。
	var result map[string]any
	err := s.update(ctx, accountID, userID, func(role *roledata.Role, st *state) error {
		st.StorageSeq++
		webID := strconv.FormatInt(st.StorageSeq, 10)
		st.Storage[storageType] = append(st.Storage[storageType], storageItem{
			WebID: webID, ItemID: itemID, Total: 1, UpdateTime: s.nowUnix(), Info: info,
		})
		ver := st.bumpVer()
		result = map[string]any{"id": webID, "itemId": itemID, "ver": ver}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// CKItemsList implements get_ckitems_list_by_uid.
//
// 与 shop get_ckitems_list 共用 economy `_economy.warehouse` 单账; uid 为空或
// 等于自己时读本人仓库, 指向同账号其它角色时读取该角色角色档, 不存在则按官方
// 回空列表。
func (s *Service) CKItemsList(ctx context.Context, accountID string, userID int64, uid, ckname string) (map[string]any, error) {
	ckname = strings.TrimSpace(ckname)
	if ckname == "" {
		ckname = "shenbing"
	}
	targetAccount := accountID
	targetUID := userID
	if uid = strings.TrimSpace(uid); uid != "" {
		parsed, err := strconv.ParseInt(uid, 10, 64)
		if err == nil && parsed > 0 {
			targetUID = parsed
			if parsed != userID {
				if _, loadErr := s.roles.Load(ctx, accountID, parsed); loadErr != nil {
					return map[string]any{"list": []any{}, "uid": uid, "ckname": ckname}, nil
				}
			}
		}
	}
	if s.economy != nil {
		items, _, err := s.economy.WarehouseView(ctx, targetAccount, targetUID, ckname)
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			updated := item.UpdateTime
			if updated <= 0 {
				updated = s.nowUnix()
			}
			out = append(out, map[string]any{
				"itemId": item.ItemID, "total": item.Total, "update_time": updated, "uid": uid,
			})
		}
		return map[string]any{"list": out, "uid": uid, "ckname": ckname}, nil
	}
	role, err := s.roles.Load(ctx, targetAccount, targetUID)
	if err != nil {
		return map[string]any{"list": []any{}, "uid": uid, "ckname": ckname}, nil
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	rows := st.Storage[ckname]
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		if row.ItemID == "" {
			continue
		}
		total := row.Total
		if total <= 0 {
			total = 1
		}
		updateTime := row.UpdateTime
		if updateTime <= 0 {
			updateTime = s.nowUnix()
		}
		out = append(out, map[string]any{
			"itemId": row.ItemID, "total": total, "update_time": updateTime, "uid": uid,
		})
	}
	return map[string]any{"list": out, "uid": uid, "ckname": ckname}, nil
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

// daysSince mirrors Helper:getDaysBetweenTwoDate2 (seconds since a unix time).
func daysSince(value any, now int64) int64 {
	timestamp, ok := toInt64(value)
	if !ok || timestamp <= 0 {
		return 0
	}
	days := (now - timestamp) / 86400
	if days < 0 {
		return 0
	}
	return days
}
