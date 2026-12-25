package dreamworld

import (
	"context"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// 这三个端点在官方都由 DreamController 处理:
//
//	GET  /api/v5/get_fond_dream_role       DreamController::getFondDreamRole
//	POST /api/v5/settle_overdue_dream      DreamController::settleOverdueDream
//	POST /api/v5/settle_overdue_fond_dream DreamController::settleOverdueFondDream
//
// 它们读写的是同一份 tbl_dream_role (本模块的 _dreamworld.dream/fond),
// 所以必须留在 dreamworld 内实现, 不能由只读其它状态键的模块代答。

// FondDreamRole 实现 get_fond_dream_role → DreamRole::getFondRoleAttr:
// status 4 且本周期内已通关回 errcode 3; status 0 回存档; 否则 errcode 2
// 让客户端本地生成新棋局。
func (s *Service) FondDreamRole(ctx context.Context, accountID string, userID int64) (map[string]any, error) {
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: reading fond dream role for %q/%d", accountID, userID), err)
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	if st.Fond.Status == 4 && st.Fond.CreatedAt >= weekStart(s.now()).Unix() {
		return nil, fail(codeFondDone, "你近日才观摩过一局棋，先回去消化一下吧。")
	}
	if st.Fond.Status == 0 && len(st.Fond.Attr) > 0 {
		return copyObject(st.Fond.Attr), nil
	}
	return nil, fail(codeNoDream, "")
}

// requireArrayBody 复刻官方两个过期结算端点的
// `if (is_array($body) && !empty($body))` 门禁。PHP 的 is_array 同时接受
// JSON 数组和关联对象, 空对象/空数组/空体回 errcode 1 "玩家存档不存在"。
func requireArrayBody(params map[string]any) error {
	if rows, ok := list(params[bodyArrayKey]); ok {
		if len(rows) == 0 {
			return fail(codeBusiness, "玩家存档不存在")
		}
		return nil
	}
	for key := range params {
		if key != "" {
			return nil
		}
	}
	return fail(codeBusiness, "玩家存档不存在")
}

// SettleOverdueDream 实现 settle_overdue_dream → DreamController::settleOverdueDream。
//
// 官方只结算 update_time 早于 3 天前的进行中梦境; 过期事件按 upEventInfo(id,3)
// 取消 (不扣梦境币), 发该层经验与天赋"天随人愿"的梦内呓语, 同步醒梦进度。
func (s *Service) SettleOverdueDream(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	if err := requireArrayBody(params); err != nil {
		return nil, err
	}
	var data map[string]any
	cheat := false
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		if !st.dreamOverdue(now) {
			return fail(codeNoDream, "没有未结算的过期梦境")
		}
		attr := st.Dream.Attr
		floor := settlementFloor(attr)
		if floor <= 0 || floor > dreamMaxFloor || st.Dream.FloorTimes < floor || st.Dream.MaxFloor < floor {
			// 官方 CheckFloorRole 判定作弊: 废弃本次梦境并回 errcode -2。
			st.expireDream()
			cheat = true
			return saveState(role, st)
		}
		payload := newRewardPayload()
		if exp := s.content.FloorExp(false, floor, 0); exp > 0 {
			payload.LocAttr["1"] = exp
		}
		bonus := s.content.TalentYiyuBonus(st.unlockedTalentIDs())
		if granted := s.grantCurrency(role, st, "dreamYiYu", bonus, now, true); granted > 0 {
			payload.NetAttr["10"] = granted
		}
		data = map[string]any{
			"eventsInfo": eventParams(nil),
			"reward":     payload.toMap(),
		}
		st.expireDream()
		if floor > st.WakingPoint {
			st.WakingPoint = floor
		}
		if floor > st.MaxFloor {
			st.MaxFloor = floor
		}
		// festival 的醒梦堂读取角色档同名字段 (见 festival/handlers_spend.go)。
		role.SetInt("wakingPoint", st.WakingPoint)
		role.SetInt("maxFloor", st.MaxFloor)
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: settling overdue dream for %q/%d", accountID, userID), err)
	}
	if cheat {
		return nil, fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	return data, nil
}

// SettleOverdueFondDream 实现 settle_overdue_fond_dream →
// DreamController::settleOverdueFondDream。
//
// 官方只结算 create_time 早于当前周周期开始的进行中棋局; 楼层校验用 eFloor,
// 发奖楼层优先 cFloor (异常中断只记录了上一层), 不更新醒梦进度。
func (s *Service) SettleOverdueFondDream(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	if err := requireArrayBody(params); err != nil {
		return nil, err
	}
	var data map[string]any
	cheat := false
	err := s.roles.Update(ctx, accountID, userID, func(role *roledata.Role) error {
		st, err := loadState(role)
		if err != nil {
			return err
		}
		now := s.now()
		if !st.fondOverdue(now) {
			return fail(codeNoDream, "没有未结算的过期梦境")
		}
		attr := st.Fond.Attr
		chessType := normalizeChessType(number(attr["chessType"]))
		maxFloor := s.content.MaxFloor(true, chessType)
		eFloor := settlementFloor(attr)
		floor := number(nested(attr, "dreamWorld")["cFloor"])
		if floor <= 0 {
			floor = eFloor
		}
		if eFloor <= 0 || floor <= 0 || floor > maxFloor ||
			st.Fond.FloorTimes < eFloor || st.Fond.MaxFloor < eFloor {
			// 官方 CheckFloorRole(type 2): status 置 3 并废弃棋局。
			st.Fond.Attr = nil
			st.Fond.FloorTimes = 0
			st.Fond.MaxFloor = 0
			st.Fond.Records = map[string]int64{}
			st.Fond.Replay = map[string]string{}
			st.Fond.Status = 3
			cheat = true
			return saveState(role, st)
		}
		payload := newRewardPayload()
		if exp := s.content.FloorExp(true, floor, chessType); exp > 0 {
			payload.LocAttr["1"] = exp
		}
		data = map[string]any{"reward": payload.toMap()}
		final := floor >= s.content.FinalFloor(chessType)
		st.Fond.Attr = nil
		st.Fond.FloorTimes = 0
		st.Fond.MaxFloor = 0
		st.Fond.Records = map[string]int64{}
		st.Fond.Replay = map[string]string{}
		if final {
			st.Fond.Status = 4
			st.Fond.FinalAt = now.Unix()
		} else {
			st.Fond.Status = 1
		}
		return saveState(role, st)
	})
	if err != nil {
		return nil, wrapf(fmt.Sprintf("dreamworld: settling overdue fond dream for %q/%d", accountID, userID), err)
	}
	if cheat {
		return nil, fail(codeCheat, "梦境角色数据异常，如有疑问，请联系客服。")
	}
	return data, nil
}
