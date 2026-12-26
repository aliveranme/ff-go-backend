package meridian

import (
	"context"
	"fmt"

	"aliveranme.io/ff-go-backend/internal/modules/fist"
	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// Practice kinds. The client drives both through the same ServerActionSystem
// contract; only the state slot and the labels differ.
const (
	practiceXiuLian  = "xiuLian"
	practiceLianGong = "lianGong"
)

func practiceLabel(kind string) string {
	if kind == practiceLianGong {
		return "练功"
	}
	return "修炼"
}

// slotOf returns the practice slot for a kind.
func (s *hiddenState) slotOf(kind string) *actionSlot {
	if kind == practiceLianGong {
		return &s.LianGong
	}
	return &s.XiuLian
}

// PracticeState implements getXiuLianState / getLianGongState: 1 while a
// session with its original action data is running.
func (s *Service) PracticeState(ctx context.Context, accountID string, userID int64, kind string) (map[string]any, error) {
	_, state, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	slot := state.slotOf(kind)
	active := int64(0)
	if slot.Active && slot.Action != nil {
		active = 1
	}
	return map[string]any{"state": active}, nil
}

// PracticeData implements getXiuLianData / getLianGongData. startAction.data
// must be an object (or ""), never a JSON string: the client's initData reads
// its fields directly.
func (s *Service) PracticeData(ctx context.Context, accountID string, userID int64, kind string) (map[string]any, error) {
	_, state, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	slot := state.slotOf(kind)
	if slot.Active && slot.Action != nil {
		return map[string]any{
			"startAction": map[string]any{"data": slot.Action},
			"useXgsCount": slot.UseXGS,
		}, nil
	}
	return map[string]any{
		"startAction": map[string]any{"data": ""},
		"useXgsCount": int64(0),
	}, nil
}

// StartPractice implements xiuLianStart / lianGongStart.
func (s *Service) StartPractice(ctx context.Context, accountID string, userID int64, kind string, body map[string]any) (map[string]any, error) {
	action := objectParam(body, "actionData")
	if action == nil {
		return nil, fail("参数异常")
	}
	skillID := stringParam(action, "skillId")
	if skillID == "" {
		return nil, fail("武学参数异常")
	}
	duration, _, err := intParam(action, "duration")
	if err != nil {
		return nil, fail("参数异常")
	}
	if duration <= 0 {
		return nil, fail("修炼时长异常")
	}
	label := practiceLabel(kind)

	// 官方已在修炼/练功中时拒绝再次开始，避免重复扣心神/笃志。
	_, pending, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	if slot := pending.slotOf(kind); slot.Active {
		return nil, fail("已经在" + label + "中")
	}
	xinShenCost := intAt(action, "xinShenCost")
	if xinShenCost < 0 {
		return nil, fail("参数异常")
	}
	selectTiLi := intAt(action, "selectTiLi")
	if selectTiLi < 0 {
		return nil, fail("参数异常")
	}
	chargedXinShen := false
	chargedTiLi := false
	if s.practice != nil {
		if selectTiLi > 0 {
			if err := s.practice.UsePracticeTili(ctx, accountID, userID, selectTiLi); err != nil {
				return nil, practiceFail(err)
			}
			chargedTiLi = true
		}
		if xinShenCost > 0 {
			if err := s.practice.UsePracticeXinShen(ctx, accountID, userID, xinShenCost); err != nil {
				if chargedTiLi {
					s.refundPracticeTili(ctx, accountID, userID, selectTiLi)
				}
				return nil, practiceFail(err)
			}
			chargedXinShen = true
		}
	}

	var response map[string]any
	err = s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, state *hiddenState) error {
		now := s.nowUnix()
		record := actionSlot{
			Active:      true,
			Ver:         intAt(action, "ver"),
			SkillID:     skillID,
			SkillName:   s.content.SkillName(skillID),
			PrepareType: action["skillPrepareType"],
			XinShen:     intAt(action, "xinshen"),
			StartTime:   now,
			Duration:    duration,
			SelectJing:  intAt(action, "selectJing"),
			SelectLv:    intAt(action, "selectLv"),
			SelectTiLi:  intAt(action, "selectTiLi"),
			XinShenCost: intAt(action, "xinShenCost"),
			UseXGS:      intAt(action, "useXgsCount"),
			StartExp:    intAt(action, "startExp"),
			LvLimit:     intAt(action, "startLvLimit"),
			PlayerLv:    intAt(action, "playerLv"),
			CodeVer:     intAt(body, "codeVer"),
			RequestID:   stringParam(body, "requestId"),
			Action:      action,
		}
		if variates, ok := action["variates"].(map[string]any); ok {
			record.Variates = variates
		}
		if dummy, ok := action["dummy"].(map[string]any); ok {
			record.Dummy = dummy
		}
		*state.slotOf(kind) = record
		state.mark(s.now(), kind+"Start",
			fmt.Sprintf("%s《%s》started for %ds", label, record.SkillName, duration))
		response = map[string]any{
			"msg":       fmt.Sprintf("开始%s《%s》", label, record.SkillName),
			"startTime": now,
			"duration":  duration,
			"dataVer":   s.nextDataVer(),
		}
		return nil
	})
	if err != nil {
		if chargedXinShen {
			_, _, _ = s.practice.AddPracticeXinShen(ctx, accountID, userID, xinShenCost)
		}
		if chargedTiLi {
			s.refundPracticeTili(ctx, accountID, userID, selectTiLi)
		}
		return nil, err
	}
	return response, nil
}

// practiceFail 把 fist 模块的业务错误映射为经脉域业务失败。
func practiceFail(err error) error {
	if message, ok := fist.BusinessMessage(err); ok {
		return fail(message)
	}
	return err
}

func (s *Service) refundPracticeTili(ctx context.Context, accountID string, userID, amount int64) {
	if amount <= 0 || s.practice == nil {
		return
	}
	if _, _, err := s.practice.AddPracticeTili(ctx, accountID, userID, amount); err != nil {
		s.log.Error("meridian: refunding practice tili", "account", accountID, "user", userID, "amount", amount, "err", err)
	}
}

// FinishPractice implements xiuLianFinish / lianGongFinish. Experience comes
// from the client actionData (official XiuLianSystem does the same); the server
// guards order (a session must be running) and requestId replay.
func (s *Service) FinishPractice(ctx context.Context, accountID string, userID int64, kind string, body map[string]any) (map[string]any, error) {
	label := practiceLabel(kind)
	action := objectParam(body, "actionData")
	requestID := stringParam(body, "requestId")
	dataVer := s.nextDataVer()

	// 先读一次状态：计算本次可返还的心神/笃志并避开 requestId 重放重复返还。
	_, pre, err := s.readHidden(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	replayHit := false
	if requestID != "" {
		_, replayHit = pre.Finished[requestID]
	}
	preSlot := pre.slotOf(kind)
	xinReturn := intAt(action, "xinShenReturn")
	if xinReturn < 0 {
		xinReturn = 0
	}
	if maxReturn := preSlot.XinShenCost; xinReturn > maxReturn {
		xinReturn = maxReturn
	}
	tiliReturn := intAt(action, "tiLiReture")
	if tiliReturn < 0 {
		tiliReturn = 0
	}
	if maxReturn := preSlot.SelectTiLi; tiliReturn > maxReturn {
		tiliReturn = maxReturn
	}
	addedXin, addedTili := int64(0), int64(0)
	if !replayHit && s.practice != nil && preSlot.Active {
		if xinReturn > 0 {
			if _, _, addErr := s.practice.AddPracticeXinShen(ctx, accountID, userID, xinReturn); addErr != nil {
				return nil, practiceFail(addErr)
			}
			addedXin = xinReturn
		}
		if tiliReturn > 0 {
			if _, _, addErr := s.practice.AddPracticeTili(ctx, accountID, userID, tiliReturn); addErr != nil {
				if addedXin > 0 {
					_ = s.practice.UsePracticeXinShen(ctx, accountID, userID, addedXin)
				}
				return nil, practiceFail(addErr)
			}
			addedTili = tiliReturn
		}
	}

	var response map[string]any
	err = s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, state *hiddenState) error {
		if requestID != "" {
			if replay, ok := state.Finished[requestID]; ok {
				response = copyResponse(replay)
				response["dataVer"] = dataVer
				return nil
			}
		}
		slot := state.slotOf(kind)
		if !slot.Active {
			return fail("没在" + label + "中，不能结束" + label)
		}
		now := s.nowUnix()
		elapsed := now - slot.StartTime
		if elapsed < 0 {
			elapsed = 0
		}
		effective := elapsed + slot.UseXGS*xgsSeconds
		if slot.Duration > 0 && effective > slot.Duration {
			effective = slot.Duration
		}
		skillID := stringParam(action, "skillId")
		if skillID == "" {
			skillID = slot.SkillID
		}
		name := s.content.SkillName(skillID)
		addExp := intAt(action, "addExp")
		csjExp := intAt(action, "csjAddExp")
		if record, ok := state.Skills[skillID]; ok {
			record.Exp += addExp
			record.Last = now
			record.LastTime = effective
			state.Skills[skillID] = record
		} else {
			state.Skills[skillID] = skillExp{Exp: addExp, Last: now, LastTime: effective}
		}
		totalExp := state.Skills[skillID].Exp
		if csjExp != 0 {
			csj := state.Skills["changshengjueyang"]
			csj.Exp += csjExp
			csj.Last = now
			state.Skills["changshengjueyang"] = csj
		}

		message := fmt.Sprintf("你结束了%s，本次%s不足一分钟，没有获得收益。", label, label)
		if addExp > 0 {
			message = fmt.Sprintf("本次%s《%s》获得武学经验%d点", label, name, addExp)
			if csjExp != 0 {
				message += fmt.Sprintf("，长生诀获得经验%d点", csjExp)
			}
			message += fmt.Sprintf("（累计%d点）", totalExp)
		}
		response = map[string]any{
			"msg":           message,
			"exp":           addExp,
			"totalExp":      totalExp,
			"finishTime":    now,
			"effectiveTime": effective,
			"dataVer":       dataVer,
		}
		*slot = actionSlot{
			SkillID:     skillID,
			SkillName:   name,
			StartTime:   now - elapsed,
			Duration:    slot.Duration,
			UseXGS:      slot.UseXGS,
			XinShen:     slot.XinShen,
			XinShenCost: slot.XinShenCost,
			SelectJing:  slot.SelectJing,
			SelectTiLi:  slot.SelectTiLi,
			StartExp:    slot.StartExp,
			LvLimit:     slot.LvLimit,
			PlayerLv:    slot.PlayerLv,
			Ver:         slot.Ver,
			CodeVer:     slot.CodeVer,
			RequestID:   requestID,
			Action:      nil,
			Exp:         addExp,
		}
		if requestID != "" {
			state.Finished[requestID] = copyResponse(response)
			for len(state.Finished) > maxFinishReplays {
				for key := range state.Finished {
					delete(state.Finished, key)
					break
				}
			}
		}
		state.mark(s.now(), kind+"Finish",
			fmt.Sprintf("%s《%s》settled %ds -> %d exp", label, name, effective, addExp))
		return nil
	})
	if err != nil {
		if addedXin > 0 && s.practice != nil {
			_ = s.practice.UsePracticeXinShen(ctx, accountID, userID, addedXin)
		}
		if addedTili > 0 {
			_ = s.practice.UsePracticeTili(ctx, accountID, userID, addedTili)
		}
		return nil, err
	}
	return response, nil
}

// UseXGS implements xiuLianUseXingGongSan / lianGongUseXingGongSan: each pill
// shortens the session by one hour.
func (s *Service) UseXGS(ctx context.Context, accountID string, userID int64, kind string) (map[string]any, error) {
	label := practiceLabel(kind)
	dataVer := s.nextDataVer()
	var response map[string]any
	err := s.updateHidden(ctx, accountID, userID, func(_ *roledata.Role, state *hiddenState) error {
		slot := state.slotOf(kind)
		if !slot.Active {
			return fail("没在" + label + "中，不能使用行功散")
		}
		slot.UseXGS++
		state.XGSUsed++
		state.mark(s.now(), kind+"UseXingGongSan",
			fmt.Sprintf("%s used xinggongsan #%d", label, slot.UseXGS))
		response = map[string]any{
			"useXgsCount": slot.UseXGS,
			"msg":         fmt.Sprintf("使用一颗行功散，%s时间减少1小时", label),
			"dataVer":     dataVer,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return response, nil
}

// intAt reads an integer field from a decoded body, defaulting to 0.
func intAt(body map[string]any, key string) int64 {
	value, _, err := intParam(body, key)
	if err != nil {
		return 0
	}
	return value
}

func copyResponse(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}
