package common

import (
	"context"
	"strconv"
	"strings"

	"aliveranme.io/ff-go-backend/internal/modules/roledata"
)

// ConfigFuben 实现 POST /api/v5/get_config_fuben。
func (s *Service) ConfigFuben(_ context.Context, _ string, _ int64, params map[string]any) (map[string]any, error) {
	fbID := textParam(params, "fbId", "fbid", "fb_id")
	if fbID == "" {
		return nil, fail(codeBusiness, "invalid param")
	}
	if len(fbID) > 64 {
		return nil, fail(codeBusiness, "invalid param")
	}
	return map[string]any{"status": s.content.fubenStatus(fbID)}, nil
}

// SpendInfo 实现 GET /api/v5/get_spend_info/{action}。
func (s *Service) SpendInfo(ctx context.Context, accountID string, userID int64, action string) (map[string]any, error) {
	action = strings.TrimSpace(action)
	if action == "" {
		return nil, fail(codeBusiness, "参数错误！")
	}
	if !s.content.spendAllowed(action) {
		return nil, fail(codeBusiness, "参数错误！")
	}
	role, err := s.roles.Load(ctx, accountID, userID)
	if err != nil {
		return nil, err
	}
	st, err := loadState(role)
	if err != nil {
		return nil, err
	}
	plan := st.Spend[action]
	spend := int64(0)
	if plan != nil {
		spend = plan.Spend
	}
	// totalPay1 面板读真实累充账本（local recharge/check_pay_sign 写入），
	// 不再只读 internal updatePlanUserData 的空账（G2-44）。
	if action == "totalPay1" && s.rechargeTotal != nil {
		if total, err := s.rechargeTotal(ctx, accountID, userID); err == nil && total > spend {
			spend = total
		}
	}
	out := map[string]any{
		"spend_yuanbao":      spend,
		"is_update_to_20000": int64(0),
	}
	for _, tier := range s.content.Spend.Tiers {
		key := strconv.FormatInt(tier, 10)
		state := int64(0)
		if plan != nil {
			state = plan.Claims[key]
		}
		if state == 0 && spend >= tier && action == "totalPay1" {
			state = 1
		}
		out[key] = state
	}
	return out, nil
}

// UpdatePlanUserData 实现 POST /api/process/updatePlanUserData (内部路由)。
// 官方体是明文 JSON: {userid,cid,spend_val,channel}; 本模块把额度记进
// _common.spend[action], 达到档位时把该档位标成 1 (可领), 不自动发奖。
func (s *Service) UpdatePlanUserData(ctx context.Context, accountID string, userID int64, params map[string]any) (map[string]any, error) {
	cid := textParam(params, "cid")
	spendValue, ok := numberParam(params, "spend_val", "spendVal", "spend")
	if cid == "" || !ok || spendValue < 0 {
		return nil, fail(codeBusiness, "invalid param")
	}
	action := textParam(params, "act_key", "action", "activity_id", "activityId")
	if action == "" {
		action = "totalPay1"
	}
	if !s.content.spendAllowed(action) {
		return nil, fail(codeBusiness, "invalid param")
	}
	transID := textParam(params, "trans_id", "transId", "order_id", "orderId")
	if len(transID) > 128 {
		transID = transID[:128]
	}
	result, err := s.update(ctx, accountID, userID, func(_ *roledata.Role, st *state) (map[string]any, error) {
		if transID != "" {
			if seenAction, ok := st.SpendSeen[transID]; ok && seenAction == action {
				plan := st.Spend[action]
				spend := int64(0)
				if plan != nil {
					spend = plan.Spend
				}
				return map[string]any{"action": action, "spend_yuanbao": spend, "replayed": true}, nil
			}
		}
		plan := st.plan(action)
		if spendValue > 0 {
			plan.Spend += spendValue
		}
		for _, tier := range s.content.Spend.Tiers {
			if plan.Spend < tier {
				continue
			}
			key := strconv.FormatInt(tier, 10)
			if plan.Claims[key] == 0 {
				plan.Claims[key] = 1
			}
		}
		if transID != "" {
			st.SpendSeen[transID] = action
		}
		return map[string]any{"action": action, "spend_yuanbao": plan.Spend}, nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
